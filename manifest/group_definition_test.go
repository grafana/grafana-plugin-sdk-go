package manifest

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/go-multierror"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"
)

func TestGroupDefinition_Validate(t *testing.T) {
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
			Versions:         []VersionDefinition{{Name: "v1"}, {Name: "v2", Served: true}},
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
		name: "missing resource",
		data: GroupDefinition{Kinds: map[string]KindDefinition{"Foo": {Versions: map[string]VersionedKindDefinition{"v1": {}}}},
			Versions: []VersionDefinition{{
				Name: "v1",
			}},
		},
		expectedErr: multierror.Append(nil,
			errors.New("kind 'Foo' in version 'v1' has no resource")),
	}, {
		name: "invalid resource name",
		data: GroupDefinition{Kinds: map[string]KindDefinition{"Foo": {Versions: map[string]VersionedKindDefinition{"v1": {}}, Resource: "Foos"}},
			Versions: []VersionDefinition{{
				Name: "v1",
			}},
		},
		expectedErr: multierror.Append(nil,
			errors.New("kind 'Foo' in version 'v1' has an invalid resource 'Foos': a lowercase RFC 1123 label must consist of lower case alphanumeric characters or '-', and must start and end with an alphanumeric character (e.g. 'my-name',  or '123-abc', regex used for validation is '[a-z0-9]([-a-z0-9]*[a-z0-9])?')")),
	}, {
		name: "longest resource",
		data: GroupDefinition{Kinds: map[string]KindDefinition{"Foo": {Versions: map[string]VersionedKindDefinition{"v1": {}}, Resource: strings.Repeat("a", 40)}},
			Versions: []VersionDefinition{{Name: "v1"}}},
	}, {
		name: "resource too short",
		data: GroupDefinition{Kinds: map[string]KindDefinition{"Foo": {Versions: map[string]VersionedKindDefinition{"v1": {}}, Resource: "fo"}},
			Versions: []VersionDefinition{{Name: "v1"}}},
		expectedErr: multierror.Append(nil,
			errors.New("kind 'Foo' in version 'v1' has an invalid resource 'fo': use 3 to 40 characters that start with a letter")),
	}, {
		name: "resource too long",
		data: GroupDefinition{Kinds: map[string]KindDefinition{"Foo": {Versions: map[string]VersionedKindDefinition{"v1": {}}, Resource: strings.Repeat("a", 41)}},
			Versions: []VersionDefinition{{Name: "v1"}}},
		expectedErr: multierror.Append(nil,
			errors.New("kind 'Foo' in version 'v1' has an invalid resource '"+strings.Repeat("a", 41)+"': use 3 to 40 characters that start with a letter")),
	}, {
		name: "resource starts with a digit",
		data: GroupDefinition{Kinds: map[string]KindDefinition{"Foo": {Versions: map[string]VersionedKindDefinition{"v1": {}}, Resource: "1foos"}},
			Versions: []VersionDefinition{{Name: "v1"}}},
		expectedErr: multierror.Append(nil,
			errors.New("kind 'Foo' in version 'v1' has an invalid resource '1foos': use 3 to 40 characters that start with a letter")),
	}, {
		name: "conflicting routes and kinds",
		data: GroupDefinition{Kinds: map[string]KindDefinition{"Foo": {Versions: map[string]VersionedKindDefinition{"v1": {}}, Resource: "foos"}, "Bar": {Versions: map[string]VersionedKindDefinition{"v1": {}}, Resource: "bars", ClusterScoped: &ClusterScopedKind{}}, "Foobar": {Versions: map[string]VersionedKindDefinition{"v1": {}}, Resource: "foobars", ClusterScoped: &ClusterScopedKind{}}},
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
		data: GroupDefinition{Kinds: map[string]KindDefinition{"Foo": {Capabilities: KindCapabilities{Search: &Search{
			Endpoint: new(false),
		}}, Versions: map[string]VersionedKindDefinition{"v1": {}}, Resource: "foos"}, "Bar": {Capabilities: KindCapabilities{Search: &Search{
			Trash: new(false),
		}}, Versions: map[string]VersionedKindDefinition{"v1": {}}, Resource: "bars", ClusterScoped: &ClusterScopedKind{}}},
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
		name: "declared authz resource cannot contain a slash",
		data: GroupDefinition{Kinds: map[string]KindDefinition{"Foo": {Versions: map[string]VersionedKindDefinition{"v1": {Routes: map[string]spec3.PathProps{
			"/render": {Get: &spec3.Operation{Extensions: spec.Extensions{
				OpenAPIExtensionAuthzResource: "foos/render",
			}}},
		}}}, Resource: "foos"}},
			Versions: []VersionDefinition{{Name: "v1"}},
		},
		expectedErr: multierror.Append(nil,
			errors.New(`kind "Foo" version "v1" route "/render": x-grafana-declared-authz-resource must be a resource name, not "foos/render"`)),
	}, {
		name: "kind routes conflicting with built-in subresources",
		data: GroupDefinition{Kinds: map[string]KindDefinition{"Foo": {Versions: map[string]VersionedKindDefinition{"v1": {Routes: map[string]spec3.PathProps{
			"/status":       {},
			"status/bar":    {},
			"/status/foo":   {},
			"/SCALE":        {},
			"/statusreport": {},
		}}}, Resource: "foos"}},
			Versions: []VersionDefinition{{
				Name: "v1",
			}},
		},
		expectedErr: multierror.Append(nil,
			errors.New(`kind "Foo" version "v1": custom route "/SCALE" conflicts with the built-in "scale" subresource`),
			errors.New(`kind "Foo" version "v1": custom route "/status" conflicts with the built-in "status" subresource`),
			errors.New(`kind "Foo" version "v1": custom route "/status/foo" conflicts with the built-in "status" subresource`),
			errors.New(`kind "Foo" version "v1": custom route "status/bar" conflicts with the built-in "status" subresource`)),
	}, {
		name: "status and scale version routes are reserved",
		data: GroupDefinition{Kinds: map[string]KindDefinition{"Foo": {Versions: map[string]VersionedKindDefinition{"v1": {}}, Resource: "foos"}, "Bar": {Versions: map[string]VersionedKindDefinition{"v1": {}}, Resource: "bars", ClusterScoped: &ClusterScopedKind{}}},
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

func TestGroupDefinition_ValidateHybridRoutes(t *testing.T) {
	for _, tt := range []struct {
		name   string
		search *Search
	}{
		{name: "unset"},
		{name: "disabled", search: &Search{Hybrid: new(false)}},
		{name: "enabled", search: &Search{Hybrid: new(true)}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			manifest := GroupDefinition{Kinds: map[string]KindDefinition{"Foo": {Capabilities: KindCapabilities{Search: tt.search}, Versions: map[string]VersionedKindDefinition{"v1": {}}, Resource: "foos"}, "Bar": {Capabilities: KindCapabilities{Search: tt.search}, Versions: map[string]VersionedKindDefinition{"v1": {}}, Resource: "bars", ClusterScoped: &ClusterScopedKind{}}},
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

func TestGroupDefinition_ValidateEmbed(t *testing.T) {
	for _, tt := range []struct {
		name         string
		embed        *ResourceEmbed
		kindVersions []VersionedKindDefinition
		wantErr      string
	}{
		{
			name:         "custom builder omits embedding declarations",
			kindVersions: []VersionedKindDefinition{{}},
		},
		{
			name:  "positive revision with versioned fields",
			embed: &ResourceEmbed{ReembedVersion: 1},
			kindVersions: []VersionedKindDefinition{{
				Embed: &Embed{
					Fields: []EmbedField{{Name: "title", Path: "spec.title"}},
				},
			}},
		},
		{
			name:  "declared field requires a path",
			embed: &ResourceEmbed{ReembedVersion: 1},
			kindVersions: []VersionedKindDefinition{{
				Embed: &Embed{
					Fields: []EmbedField{{Name: "title"}},
				},
			}},
			wantErr: "embed field \"title\" requires a path",
		},
		{
			name:         "resource revision without versioned fields",
			embed:        &ResourceEmbed{ReembedVersion: 2},
			kindVersions: []VersionedKindDefinition{{}},
		},
		{
			name:         "zero revision",
			embed:        &ResourceEmbed{ReembedVersion: 0},
			kindVersions: []VersionedKindDefinition{{}},
			wantErr:      "reembedVersion",
		},
		{
			name:         "negative revision",
			embed:        &ResourceEmbed{ReembedVersion: -1},
			kindVersions: []VersionedKindDefinition{{}},
			wantErr:      "reembedVersion",
		},
		{
			name: "versioned fields require a resource revision",
			kindVersions: []VersionedKindDefinition{{
				Embed: &Embed{
					Fields: []EmbedField{{Name: "title", Path: "spec.title"}},
				},
			}},
			wantErr: "foos",
		},
		{
			name:         "empty versioned embed still requires a resource revision",
			kindVersions: []VersionedKindDefinition{{Embed: &Embed{}}},
			wantErr:      "foos",
		},
		{
			name:  "only some API versions declare fields",
			embed: &ResourceEmbed{ReembedVersion: 1},
			kindVersions: []VersionedKindDefinition{
				{},
				{
					Embed: &Embed{
						Fields: []EmbedField{{Name: "title", Path: "spec.title"}},
					},
				},
			},
		},
		{
			name:  "versioned fields can differ with one resource revision",
			embed: &ResourceEmbed{ReembedVersion: 3},
			kindVersions: []VersionedKindDefinition{
				{
					Embed: &Embed{
						Fields: []EmbedField{{Name: "title", Path: "spec.title"}},
					},
				},
				{
					Embed: &Embed{
						Fields: []EmbedField{{Name: "title", Path: "spec.displayName"}},
					},
				},
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			manifest := GroupDefinition{Kinds: map[string]KindDefinition{}}
			name := "Foo"
			def := KindDefinition{Resource: "foos", Capabilities: KindCapabilities{Embed: tt.embed}}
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

func TestKindNamesForVersion(t *testing.T) {
	group := GroupDefinition{Kinds: map[string]KindDefinition{
		"Widget": {Versions: map[string]VersionedKindDefinition{"v1": {}, "v2": {}}},
		"Alert":  {Versions: map[string]VersionedKindDefinition{"v1": {}}},
		"Config": {Versions: map[string]VersionedKindDefinition{"v2": {}}},
	}}
	assert.Equal(t, []string{"Alert", "Widget"}, group.KindNamesForVersion("v1"))
	assert.Equal(t, []string{"Config", "Widget"}, group.KindNamesForVersion("v2"))
	assert.Empty(t, group.KindNamesForVersion("v3"))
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
		})
	}
}

func TestSettingsRequireHealth(t *testing.T) {
	for _, kind := range []struct {
		name, resource string
		required       bool
	}{
		{"Settings", "app", true}, {"DataSource", "datasources", true}, {"Widget", "widgets", false},
	} {
		for _, health := range []*Health{nil, {}, {Endpoint: new(true)}, {Endpoint: new(false)}} {
			t.Run(fmt.Sprintf("%s/%v", kind.name, health), func(t *testing.T) {
				m := GroupDefinition{Kinds: map[string]KindDefinition{kind.name: {Versions: map[string]VersionedKindDefinition{"v1": {Health: health}}, Resource: kind.resource}}, Group: "test.grafana.app", Versions: []VersionDefinition{{Name: "v1", Served: true}}}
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
		"Thing": {Versions: map[string]VersionedKindDefinition{"v1": {}}, Resource: "things"}, "Other": {Versions: map[string]VersionedKindDefinition{"v1": {}}, Resource: "things"},
	}, Versions: []VersionDefinition{{Name: "v1", Served: true}}}
	require.ErrorContains(t, g.Validate(), "duplicate resource")
}

func TestResolvedPaths(t *testing.T) {
	for _, cluster := range []bool{false, true} {
		kind := KindDefinition{Resource: "widgets", Versions: map[string]VersionedKindDefinition{"v1": {Routes: map[string]spec3.PathProps{"/describe": {Get: &spec3.Operation{OperationId: "describe"}}}}}}
		path := "/namespaces/{namespace}/widgets/{name}/describe"
		if cluster {
			kind.ClusterScoped = &ClusterScopedKind{}
			path = "/widgets/{name}/describe"
		}
		group := GroupDefinition{Group: "test.ext.grafana.app", Kinds: map[string]KindDefinition{"Widget": kind}, Versions: []VersionDefinition{{Name: "v1", Served: true}, {Name: "v2", Served: true}}}
		require.NoError(t, group.Validate())
		paths, err := group.Versions[0].ResolvedPaths(group.Kinds)
		require.NoError(t, err)
		require.Equal(t, "describe", paths[path].Get.OperationId)
		delete(paths, path)
		require.Contains(t, kind.Versions["v1"].Routes, "/describe")
		require.Empty(t, group.Versions[0].OpenAPI.Paths)
		other, err := group.Versions[1].ResolvedPaths(group.Kinds)
		require.NoError(t, err)
		require.Empty(t, other)
		group.Versions[0].OpenAPI.Paths = map[string]spec3.PathProps{path: {Post: &spec3.Operation{}}}
		require.ErrorContains(t, group.Validate(), "conflicting route declarations for \""+path+"\"")
	}
}

func TestGroupDefinition_ValidatePrinterColumns(t *testing.T) {
	group := func(columns ...AdditionalPrinterColumn) GroupDefinition {
		return GroupDefinition{
			Versions: []VersionDefinition{{Name: "v1", Served: true}},
			Kinds: map[string]KindDefinition{"Widget": {
				Resource: "widgets",
				Versions: map[string]VersionedKindDefinition{"v1": {AdditionalPrinterColumns: columns}},
			}},
		}
	}
	valid := group(AdditionalPrinterColumn{Name: "Title", Type: "string", JSONPath: ".spec.title"})
	require.NoError(t, valid.Validate())
	invalid := group(AdditionalPrinterColumn{Name: "Title", Type: "string"})
	require.ErrorContains(t, invalid.Validate(), "printer column 0 requires a name, type and jsonPath")
}
