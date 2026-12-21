package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/hashicorp/go-multierror"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"
)

func TestManifestVersionOpenAPI_OmitZero(t *testing.T) {
	for _, tc := range []struct {
		name string
		doc  VersionOpenAPI
		want string
	}{
		{name: "zero", want: `{}`},
		{
			name: "empty maps",
			doc: VersionOpenAPI{
				Paths: map[string]spec3.PathProps{},
				Components: ManifestVersionOpenAPIComponents{
					Schemas: map[string]spec.Schema{}, Responses: map[string]*spec3.Response{},
				},
			},
			want: `{}`,
		},
		{
			name: "paths only",
			doc: VersionOpenAPI{
				Paths: map[string]spec3.PathProps{
					"/test": {}}},
			want: `{"openapi":{"paths":{"/test":{}}}}`,
		},
		{
			name: "schemas only",
			doc: VersionOpenAPI{Components: ManifestVersionOpenAPIComponents{
				Schemas: map[string]spec.Schema{"Test": {}},
			}},
			want: `{"openapi":{"components":{"schemas":{"Test":{}}}}}`,
		},
		{
			name: "responses only",
			doc: VersionOpenAPI{Components: ManifestVersionOpenAPIComponents{
				Responses: map[string]*spec3.Response{"OK": {ResponseProps: spec3.ResponseProps{Description: "success"}}},
			}},
			want: `{"openapi":{"components":{"responses":{"OK":{"description":"success"}}}}}`,
		},
		{
			name: "response reference",
			doc: VersionOpenAPI{Components: ManifestVersionOpenAPIComponents{
				Responses: map[string]*spec3.Response{"OK": {Refable: spec.Refable{Ref: spec.MustCreateRef("#/components/responses/Success")}}},
			}},
			want: `{"openapi":{"components":{"responses":{"OK":{"$ref":"#/components/responses/Success"}}}}}`,
		},
		{
			name: "examples only",
			doc: VersionOpenAPI{Components: ManifestVersionOpenAPIComponents{
				Examples: map[string]*spec3.Example{"Example": {ExampleProps: spec3.ExampleProps{Value: "sample"}}},
			}},
			want: `{"openapi":{"components":{"examples":{"Example":{"value":"sample"}}}}}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value := struct {
				OpenAPI VersionOpenAPI `json:"openapi,omitzero"`
			}{OpenAPI: tc.doc}
			data, err := json.Marshal(value)
			require.NoError(t, err)
			assert.JSONEq(t, tc.want, string(data))
		})
	}
}

func TestManifestData_Validate(t *testing.T) {
	tests := []struct {
		name        string
		data        GroupDefinition
		expectedErr error
	}{{
		name: "valid (empty manifest)",
		data: GroupDefinition{},
	}, {
		name: "valid without preferred version",
		data: GroupDefinition{Versions: []VersionDefinition{{Name: "v1"}}},
	}, {
		name: "valid preferred version",
		data: GroupDefinition{
			Versions:         []VersionDefinition{{Name: "v1"}, {Name: "v2"}},
			PreferredVersion: "v2",
		},
	}, {
		name: "unknown preferred version",
		data: GroupDefinition{
			Versions:         []VersionDefinition{{Name: "v1"}},
			PreferredVersion: "v2",
		},
		expectedErr: multierror.Append(nil, errors.New(`unknown preferred version: "v2"`)),
	}, {
		name:        "preferred version without versions",
		data:        GroupDefinition{PreferredVersion: "v1"},
		expectedErr: multierror.Append(nil, errors.New(`unknown preferred version: "v1"`)),
	}, {
		name: "preferred version must match exactly",
		data: GroupDefinition{
			Versions:         []VersionDefinition{{Name: "v1"}},
			PreferredVersion: "V1",
		},
		expectedErr: multierror.Append(nil, errors.New(`unknown preferred version: "V1"`)),
	}, {
		name: "missing plural and resource",
		data: GroupDefinition{Kinds: map[string]KindDefinition{"Foo": {Versions: map[string]VersionedKindDefinition{"v1": {}}}},
			Versions: []VersionDefinition{{
				Name: "v1",
			}},
		},
		expectedErr: multierror.Append(nil,
			errors.New("kind 'Foo' in version 'v1' has no plural"),
			errors.New("kind 'Foo' in version 'v1' has no resource")),
	}, {
		name: "invalid resource name",
		data: GroupDefinition{Kinds: map[string]KindDefinition{"Foo": {Versions: map[string]VersionedKindDefinition{"v1": {}}, Plural: "Foos", Resource: "Foos"}},
			Versions: []VersionDefinition{{
				Name: "v1",
			}},
		},
		expectedErr: multierror.Append(nil,
			errors.New("kind 'Foo' in version 'v1' has an invalid resource 'Foos': a lowercase RFC 1123 label must consist of lower case alphanumeric characters or '-', and must start and end with an alphanumeric character (e.g. 'my-name',  or '123-abc', regex used for validation is '[a-z0-9]([-a-z0-9]*[a-z0-9])?')")),
	}, {
		name: "conflicting routes and kinds",
		data: GroupDefinition{Kinds: map[string]KindDefinition{"Foo": {Versions: map[string]VersionedKindDefinition{"v1": {}}, Plural: "foos", Resource: "foos"}, "Bar": {Versions: map[string]VersionedKindDefinition{"v1": {}}, Plural: "bars", Resource: "bars", ClusterScoped: &ClusterScopedKind{}}, "Foobar": {Versions: map[string]VersionedKindDefinition{"v1": {}}, Plural: "foobars", Resource: "foobars", ClusterScoped: &ClusterScopedKind{}}},
			Versions: []VersionDefinition{{
				Name: "v1",
				OpenAPI: VersionOpenAPI{
					Paths: map[string]spec3.PathProps{
						"/namespaces/{namespace}/foos": {},
						"/namespaces/{namespace}/bars": {},
						"/foobars":                     {}},
				},
			}},
		},
		expectedErr: multierror.Append(nil,
			errors.New("namespaced custom route '/foos' conflicts with already-registered kind 'foos'"),
			errors.New("cluster-scoped custom route '/foobars' conflicts with already-registered kind 'foobars'")),
	}, {
		name: "search and trash routes remain reserved after opt-out",
		data: GroupDefinition{Kinds: map[string]KindDefinition{"Foo": {Capabilities: KindCapabilities{Search: &ManifestVersionKindSearch{
			Endpoint: new(false),
		}}, Versions: map[string]VersionedKindDefinition{"v1": {}}, Plural: "foos", Resource: "foos"}, "Bar": {Capabilities: KindCapabilities{Search: &ManifestVersionKindSearch{
			Trash: new(false),
		}}, Versions: map[string]VersionedKindDefinition{"v1": {}}, Plural: "bars", Resource: "bars", ClusterScoped: &ClusterScopedKind{}}},
			Versions: []VersionDefinition{{
				Name: "v1",
				OpenAPI: VersionOpenAPI{
					Paths: map[string]spec3.PathProps{
						"/namespaces/{namespace}/foos/search": {},
						"/namespaces/{namespace}/bars/search": {},
						"/BARS/TRASH/":                        {},
						"/foos/trash":                         {}},
				},
			}},
		},
		expectedErr: multierror.Append(nil,
			errors.New("namespaced custom route '/foos/search' conflicts with reserved 'search' route for kind 'foos'"),
			errors.New("cluster-scoped custom route '/BARS/TRASH/' conflicts with reserved 'trash' route for kind 'bars'")),
	}, {
		name: "declared authz resource and subresource cannot contain a slash",
		data: GroupDefinition{Kinds: map[string]KindDefinition{"Foo": {Versions: map[string]VersionedKindDefinition{"v1": {Routes: map[string]spec3.PathProps{
			"/render": {Get: &spec3.Operation{Extensions: spec.Extensions{
				OpenAPIExtensionAuthzResource: "foos/render",
			}}},
		}}}, Plural: "Foos", Resource: "foos"}},
			Versions: []VersionDefinition{{
				Name: "v1",
				OpenAPI: VersionOpenAPI{
					Paths: map[string]spec3.PathProps{

						"/namespaces/{namespace}/foos/{name}/preview": {Get: &spec3.Operation{Extensions: spec.Extensions{
							OpenAPIExtensionAuthzResource:    "foos",
							OpenAPIExtensionAuthzSubresource: "preview/large",
						}}},
					}},
			}},
		},
		expectedErr: multierror.Append(nil,
			errors.New(`kind "Foo" version "v1" route "/render": x-grafana-declared-authz-resource must be a resource name, not "foos/render"; declare the subresource in x-grafana-declared-authz-subresource`),
			errors.New(`version "v1" route "/namespaces/{namespace}/foos/{name}/preview": x-grafana-declared-authz-subresource must be a single path segment, not "preview/large"`)),
	}, {
		name: "kind routes conflicting with built-in subresources",
		data: GroupDefinition{Kinds: map[string]KindDefinition{"Foo": {Versions: map[string]VersionedKindDefinition{"v1": {Routes: map[string]spec3.PathProps{
			"/status":       {},
			"status":        {},
			"/status/foo":   {},
			"/SCALE":        {},
			"/statusreport": {},
		}}}, Plural: "Foos", Resource: "foos"}},
			Versions: []VersionDefinition{{
				Name: "v1",
			}},
		},
		expectedErr: multierror.Append(nil,
			errors.New(`kind "Foo" version "v1": custom route "/SCALE" conflicts with the built-in "scale" subresource`),
			errors.New(`kind "Foo" version "v1": custom route "/status" conflicts with the built-in "status" subresource`),
			errors.New(`kind "Foo" version "v1": custom route "/status/foo" conflicts with the built-in "status" subresource`),
			errors.New(`kind "Foo" version "v1": custom route "status" conflicts with the built-in "status" subresource`)),
	}, {
		name: "status and scale version routes are reserved",
		data: GroupDefinition{Kinds: map[string]KindDefinition{"Foo": {Versions: map[string]VersionedKindDefinition{"v1": {}}, Plural: "foos", Resource: "foos"}, "Bar": {Versions: map[string]VersionedKindDefinition{"v1": {}}, Plural: "bars", Resource: "bars", ClusterScoped: &ClusterScopedKind{}}},
			Versions: []VersionDefinition{{
				Name: "v1",
				OpenAPI: VersionOpenAPI{
					Paths: map[string]spec3.PathProps{
						"/namespaces/{namespace}/foos/status": {},

						"bars/scale": {}},
				},
			}},
		},
		expectedErr: multierror.Append(nil,
			errors.New("namespaced custom route '/foos/status' conflicts with reserved 'status' route for kind 'foos'"),
			errors.New("cluster-scoped custom route 'bars/scale' conflicts with reserved 'scale' route for kind 'bars'")),
	}}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.expectedErr, test.data.Validate())
		})
	}
}

func TestManifestData_ValidateHybridRoutes(t *testing.T) {
	for _, tt := range []struct {
		name   string
		search *ManifestVersionKindSearch
	}{
		{name: "unset"},
		{name: "disabled", search: &ManifestVersionKindSearch{Hybrid: new(false)}},
		{name: "enabled", search: &ManifestVersionKindSearch{Hybrid: new(true)}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			manifest := GroupDefinition{Kinds: map[string]KindDefinition{"Foo": {Capabilities: KindCapabilities{Search: tt.search}, Versions: map[string]VersionedKindDefinition{"v1": {}}, Plural: "Foos", Resource: "foos"}, "Bar": {Capabilities: KindCapabilities{Search: tt.search}, Versions: map[string]VersionedKindDefinition{"v1": {}}, Plural: "Bars", Resource: "bars", ClusterScoped: &ClusterScopedKind{}}},
				Versions: []VersionDefinition{{
					Name: "v1",
					OpenAPI: VersionOpenAPI{
						Paths: map[string]spec3.PathProps{
							"/namespaces/{namespace}/foos/search/hybrid":       {},
							"/namespaces/{namespace}/bars/search/hybrid":       {},
							"/namespaces/{namespace}/foos/search/hybrid/stats": {},
							"/BARS/SEARCH/HYBRID/":                             {},
							"/foos/search/hybrid":                              {},
							"/other/search/hybrid":                             {},
							"/bars/search/hybrid/stats":                        {}},
					},
				}},
			}
			expectedErr := multierror.Append(nil,
				errors.New("namespaced custom route '/foos/search/hybrid' conflicts with reserved 'search/hybrid' route for kind 'foos'"),
				errors.New("cluster-scoped custom route '/BARS/SEARCH/HYBRID/' conflicts with reserved 'search/hybrid' route for kind 'bars'"))
			assert.Equal(t, expectedErr, manifest.Validate())
		})
	}
}

func TestManifestData_ValidateEmbed(t *testing.T) {
	for _, tt := range []struct {
		name         string
		embed        *ManifestResourceEmbed
		kindVersions []VersionedKindDefinition
		wantErr      string
	}{
		{
			name:         "custom builder omits embedding declarations",
			kindVersions: []VersionedKindDefinition{{}},
		},
		{
			name:  "positive revision with versioned fields",
			embed: &ManifestResourceEmbed{ReembedVersion: 1},
			kindVersions: []VersionedKindDefinition{{
				Embed: &ManifestVersionKindEmbed{
					Fields: []ManifestVersionKindEmbedField{{Name: "title", Path: "spec.title"}},
				},
			}},
		},
		{
			name:  "declared field requires a path",
			embed: &ManifestResourceEmbed{ReembedVersion: 1},
			kindVersions: []VersionedKindDefinition{{
				Embed: &ManifestVersionKindEmbed{
					Fields: []ManifestVersionKindEmbedField{{Name: "title"}},
				},
			}},
			wantErr: "embed field \"title\" requires a path",
		},
		{
			name:         "resource revision without versioned fields",
			embed:        &ManifestResourceEmbed{ReembedVersion: 2},
			kindVersions: []VersionedKindDefinition{{}},
		},
		{
			name:         "zero revision",
			embed:        &ManifestResourceEmbed{ReembedVersion: 0},
			kindVersions: []VersionedKindDefinition{{}},
			wantErr:      "reembedVersion",
		},
		{
			name:         "negative revision",
			embed:        &ManifestResourceEmbed{ReembedVersion: -1},
			kindVersions: []VersionedKindDefinition{{}},
			wantErr:      "reembedVersion",
		},
		{
			name: "versioned fields require a resource revision",
			kindVersions: []VersionedKindDefinition{{
				Embed: &ManifestVersionKindEmbed{
					Fields: []ManifestVersionKindEmbedField{{Name: "title", Path: "spec.title"}},
				},
			}},
			wantErr: "foos",
		},
		{
			name:         "empty versioned embed still requires a resource revision",
			kindVersions: []VersionedKindDefinition{{Embed: &ManifestVersionKindEmbed{}}},
			wantErr:      "foos",
		},
		{
			name:  "only some API versions declare fields",
			embed: &ManifestResourceEmbed{ReembedVersion: 1},
			kindVersions: []VersionedKindDefinition{
				{},
				{
					Embed: &ManifestVersionKindEmbed{
						Fields: []ManifestVersionKindEmbedField{{Name: "title", Path: "spec.title"}},
					},
				},
			},
		},
		{
			name:  "versioned fields can differ with one resource revision",
			embed: &ManifestResourceEmbed{ReembedVersion: 3},
			kindVersions: []VersionedKindDefinition{
				{
					Embed: &ManifestVersionKindEmbed{
						Fields: []ManifestVersionKindEmbedField{{Name: "title", Path: "spec.title"}},
					},
				},
				{
					Embed: &ManifestVersionKindEmbed{
						Fields: []ManifestVersionKindEmbedField{{Name: "title", Path: "spec.displayName"}},
					},
				},
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			manifest := GroupDefinition{Kinds: map[string]KindDefinition{}}
			name := "Foo"
			def := KindDefinition{Plural: "Foos", Resource: "foos", Capabilities: KindCapabilities{Embed: tt.embed}}
			def.Versions = map[string]VersionedKindDefinition{}
			manifest.Kinds[name] = def
			for i, kind := range tt.kindVersions {
				version := fmt.Sprintf("v%d", i+1)
				manifest.Versions = append(manifest.Versions, VersionDefinition{Name: version})
				def.Versions[version] = kind
			}
			err := manifest.Validate()
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestManifestVersionKind_Subresources(t *testing.T) {
	sch1, _ := VersionSchemaFromMap(jsonToMap([]byte(`{"Foo":{"type":"object","properties":{"spec":{"properties":{"foo":{"type":"string"}}},"metadata":{}}}}`)), "Foo")
	sch2, _ := VersionSchemaFromMap(jsonToMap([]byte(`{"Foo":{"type":"object","properties":{"spec":{"properties":{"foo":{"type":"string"}}},"metadata":{},"status":{}}}}`)), "Foo")

	tests := []struct {
		name     string
		kind     ResolvedKind
		expected []string
	}{{
		name:     "empty kind",
		expected: []string{},
	}, {
		name: "empty schema",
		kind: ResolvedKind{
			Kind: "Foo",
			VersionedKindDefinition: VersionedKindDefinition{Schema: &VersionSchema{
				raw: map[string]any{},
			},
			}},
		expected: []string{},
	}, {
		name: "invalid schema",
		kind: ResolvedKind{
			Kind: "Foo",
			VersionedKindDefinition: VersionedKindDefinition{Schema: &VersionSchema{
				raw: jsonToMap([]byte(`{"spec":{"properties":{"foo":{"type":"string"}}}}`)),
			},
			}},
		expected: []string{},
	}, {
		name: "no subresources",
		kind: ResolvedKind{
			Kind:                    "Foo",
			VersionedKindDefinition: VersionedKindDefinition{Schema: sch1}},
		expected: []string{},
	}, {
		name: "status subresource",
		kind: ResolvedKind{
			Kind:                    "Foo",
			VersionedKindDefinition: VersionedKindDefinition{Schema: sch2}},
		expected: []string{"status"},
	}}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.expected, test.kind.Subresources())
		})
	}
}

func TestVersionSchemaFromMap(t *testing.T) {
	tests := []struct {
		name        string
		schema      map[string]any
		kind        string
		expectedMap map[string]any
		expectedErr error
	}{{
		name:        "valid (empty map)",
		schema:      map[string]any{},
		kind:        "Foo",
		expectedMap: map[string]any{},
		expectedErr: nil,
	}, {
		// A kind's fields are not a kind schema: the schemas must contain the kind itself.
		name:        "fields without kind",
		schema:      jsonToMap([]byte(`{"spec":{"properties":{"foo":"string"},"type":"object"}}`)),
		kind:        "Bar",
		expectedErr: errors.New("kind \"Bar\" not found in map openAPI components"),
	}, {
		name:        "OpenAPI without kind",
		schema:      jsonToMap([]byte(`{"components":{"schemas":{"Foo":{"type":"object","properties":{"spec":{"type":"object","properties":{"bar":{"type":"string"}}}}}}}}`)),
		kind:        "Bar",
		expectedErr: errors.New("kind \"Bar\" not found in map openAPI components"),
	}, {
		name:        "OpenAPI without references",
		schema:      jsonToMap([]byte(`{"components":{"schemas":{"Foo":{"type":"object","properties":{"spec":{"type":"object","properties":{"bar":{"type":"string"}}}}}}}}`)),
		kind:        "Foo",
		expectedMap: jsonToMap([]byte(`{"Foo":{"type":"object","properties":{"spec":{"type":"object","properties":{"bar":{"type":"string"}}}}}}`)),
	}, {
		name:        "OpenAPI with references",
		schema:      jsonToMap([]byte(`{"components":{"schemas":{"Bar":{"type":"object","properties":{"foo":{"type":"string"}}},"Foo":{"type":"object","properties":{"spec":{"type":"object","properties":{"bar":{"type":"string"},"ref":{"$ref":"#/components/schemas/Bar"}}}}}}}}`)),
		kind:        "Foo",
		expectedMap: jsonToMap([]byte(`{"Bar":{"type":"object","properties":{"foo":{"type":"string"}}},"Foo":{"type":"object","properties":{"spec":{"type":"object","properties":{"bar":{"type":"string"},"ref":{"$ref":"#/components/schemas/Bar"}}}}}}`)),
	}}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sch, err := VersionSchemaFromMap(test.schema, test.kind)
			if test.expectedErr == nil {
				require.NoError(t, err)
				assert.Equal(t, test.expectedMap, sch.AsOpenAPI3SchemasMap())
			} else {
				assert.Equal(t, test.expectedErr, err)
			}
		})
	}
}

func jsonToMap(data []byte) map[string]any {
	m := make(map[string]any)
	_ = json.Unmarshal(data, &m)
	return m
}

func TestSecureValuesOpenAPISchema_IndependentValues(t *testing.T) {
	schema := SecureValuesOpenAPISchema([]ManifestVersionKindSecureValue{
		{Key: "apiKey"}, {Key: "token"}, {Key: "*"},
	})
	apiKey := schema.Properties["apiKey"]
	delete(apiKey.Properties, "create")
	apiKey.OneOf[0].Required[0] = "changed"
	for _, other := range []spec.Schema{schema.Properties["token"], *schema.AdditionalProperties.Schema} {
		assert.Contains(t, other.Properties, "create")
		assert.Equal(t, []string{"create"}, other.OneOf[0].Required)
	}
}

func TestKindCapabilities_SearchEndpoints(t *testing.T) {
	for _, tc := range []struct {
		name           string
		search         *ManifestVersionKindSearch
		expectedSearch bool
		expectedTrash  bool
		expectedHybrid bool
		expectedGlobal bool
	}{
		// search and trash are served unless the kind opts out. hybrid and global
		// are the reverse: off unless the kind opts in.
		{name: "unset", search: nil, expectedSearch: true, expectedTrash: true, expectedHybrid: false},
		{name: "empty block", search: &ManifestVersionKindSearch{}, expectedSearch: true, expectedTrash: true, expectedHybrid: false},
		{name: "search opt-out", search: &ManifestVersionKindSearch{Endpoint: new(false)}, expectedSearch: false, expectedTrash: true, expectedHybrid: false},
		{name: "trash opt-out", search: &ManifestVersionKindSearch{Trash: new(false)}, expectedSearch: true, expectedTrash: false, expectedHybrid: false},
		{name: "both opt-out", search: &ManifestVersionKindSearch{Endpoint: new(false), Trash: new(false)}, expectedSearch: false, expectedTrash: false, expectedHybrid: false},
		{name: "hybrid opt-in", search: &ManifestVersionKindSearch{Hybrid: new(true)}, expectedSearch: true, expectedTrash: true, expectedHybrid: true},
		{name: "hybrid explicit false", search: &ManifestVersionKindSearch{Hybrid: new(false)}, expectedSearch: true, expectedTrash: true, expectedHybrid: false},
		{name: "hybrid opt-in with search opt-out", search: &ManifestVersionKindSearch{Endpoint: new(false), Hybrid: new(true)}, expectedSearch: false, expectedTrash: true, expectedHybrid: true},
		{name: "global opt-in", search: &ManifestVersionKindSearch{Global: new(true)}, expectedSearch: true, expectedTrash: true, expectedGlobal: true},
		{name: "global explicit false", search: &ManifestVersionKindSearch{Global: new(false)}, expectedSearch: true, expectedTrash: true, expectedGlobal: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kind := KindCapabilities{Search: tc.search}
			assert.Equal(t, tc.expectedSearch, kind.HasSearchEndpoint())
			assert.Equal(t, tc.expectedTrash, kind.HasTrashEndpoint())
			assert.Equal(t, tc.expectedHybrid, kind.HasHybridEndpoint())
			assert.Equal(t, tc.expectedGlobal, kind.InGlobalSearchIndex())
		})
	}
}

func TestKindCapabilities_IsProvisionable(t *testing.T) {
	for _, tc := range []struct {
		name       string
		extensions KindCapabilities
		want       bool
	}{
		{name: "omitted", want: true},
		{name: "no provisioning", extensions: KindCapabilities{}, want: true},
		{name: "empty block", extensions: KindCapabilities{Provisioning: &ManifestVersionKindProvisioning{}}, want: true},
		{name: "disabled", extensions: KindCapabilities{Provisioning: &ManifestVersionKindProvisioning{Enabled: new(false)}}},
		{name: "enabled", extensions: KindCapabilities{Provisioning: &ManifestVersionKindProvisioning{Enabled: new(true)}}, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kind := tc.extensions
			assert.Equal(t, tc.want, kind.IsProvisionable())
		})
	}
}

func TestKindCapabilities_ListKeysEndpoint(t *testing.T) {
	for _, tc := range []struct {
		name    string
		storage *ManifestVersionKindStorage
		want    bool
	}{
		{name: "omitted", want: true},
		{name: "empty storage", storage: &ManifestVersionKindStorage{}, want: true},
		{name: "enabled", storage: &ManifestVersionKindStorage{ListKeys: new(true)}, want: true},
		{name: "disabled", storage: &ManifestVersionKindStorage{ListKeys: new(false)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kind := KindCapabilities{Storage: tc.storage}
			assert.Equal(t, tc.want, kind.HasListKeysEndpoint())
			data, err := json.Marshal(kind)
			require.NoError(t, err)
			var decoded KindCapabilities
			require.NoError(t, json.Unmarshal(data, &decoded))
			assert.Equal(t, kind.Storage, decoded.Storage)
			assert.Equal(t, tc.want, decoded.HasListKeysEndpoint())
		})
	}
}

func TestKindDefinition_FixedNames(t *testing.T) {
	for _, tc := range []struct {
		name  string
		fixed []string
		has   map[string]bool
	}{
		{name: "omitted", has: map[string]bool{"current": false}},
		{name: "one", fixed: []string{"current"}, has: map[string]bool{"current": true, "other": false}},
		{name: "several", fixed: []string{"a", "b"}, has: map[string]bool{"a": true, "b": true, "c": false}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kind := KindDefinition{FixedNames: tc.fixed}
			for name, want := range tc.has {
				assert.Equal(t, want, kind.HasFixedName(name), name)
			}
			data, err := json.Marshal(kind)
			require.NoError(t, err)
			var decoded KindDefinition
			require.NoError(t, json.Unmarshal(data, &decoded))
			assert.Equal(t, kind.FixedNames, decoded.FixedNames)
		})
	}
}

func TestKindDefinition_UnmarshalJSON_DefaultsResource(t *testing.T) {
	t.Run("defaults to lowercased plural", func(t *testing.T) {
		var k KindDefinition
		require.NoError(t, json.Unmarshal([]byte(`{"kind":"Foo","plural":"Foos","scope":"Namespaced"}`), &k))
		assert.Equal(t, "foos", k.Resource)
		assert.Equal(t, "Foos", k.Plural)
	})
	t.Run("keeps explicit resource", func(t *testing.T) {
		var k KindDefinition
		require.NoError(t, json.Unmarshal([]byte(`{"kind":"Foo","plural":"Foos","resource":"fooz"}`), &k))
		assert.Equal(t, "fooz", k.Resource)
	})
	t.Run("nested in GroupDefinition", func(t *testing.T) {
		var m GroupDefinition
		require.NoError(t, json.Unmarshal([]byte(`{"appName":"a","group":"g.example.com","preferredVersion":"v1","kinds":{"Foo":{"plural":"Foos"}}}`), &m))
		assert.Equal(t, "foos", m.Kinds["Foo"].Resource)
	})
	t.Run("empty plural stays empty and fails validation", func(t *testing.T) {
		var k KindDefinition
		require.NoError(t, json.Unmarshal([]byte(`{"kind":"Foo"}`), &k))
		assert.Empty(t, k.Resource)
	})
}

func TestSettingsRequireHealth(t *testing.T) {
	for _, kind := range []struct {
		name, resource string
		required       bool
	}{
		{"Settings", "app", true}, {"DataSource", "datasources", true}, {"Widget", "widgets", false},
	} {
		for _, health := range []*ManifestVersionKindHealth{nil, {}, {Endpoint: new(true)}, {Endpoint: new(false)}} {
			t.Run(fmt.Sprintf("%s/%v", kind.name, health), func(t *testing.T) {
				m := GroupDefinition{Kinds: map[string]KindDefinition{kind.name: {Versions: map[string]VersionedKindDefinition{"v1": {Health: health}}, Resource: kind.resource, Plural: kind.resource}}, Group: "test.grafana.app", Versions: []VersionDefinition{{Name: "v1", Served: true}}}
				err := m.Validate()
				if kind.required && health == nil {
					require.ErrorContains(t, err, "requires health")
					return
				}
				if kind.required && health.Endpoint != nil && !*health.Endpoint {
					require.ErrorContains(t, err, "requires health.endpoint to be true")
					return
				}
				require.NoError(t, err)
			})
		}
	}
}

func TestDuplicateKindResource(t *testing.T) {
	g := GroupDefinition{Group: "example.test", Kinds: map[string]KindDefinition{
		"Thing": {Versions: map[string]VersionedKindDefinition{"v1": {}}, Plural: "Things", Resource: "things"}, "Other": {Versions: map[string]VersionedKindDefinition{"v1": {}}, Plural: "Others", Resource: "things"},
	}, Versions: []VersionDefinition{{Name: "v1", Served: true}}}
	require.ErrorContains(t, g.Validate(), "duplicate resource")
}
