package jennies

import (
	"testing"

	"cuelang.org/go/cue"

	"cuelang.org/go/cue/cuecontext"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
)

func TestProcessKindVersion_Embed(t *testing.T) {
	for _, tc := range []struct {
		name     string
		embed    *codegen.KindEmbed
		expected *sdkmanifest.ManifestVersionKindEmbed
	}{
		{name: "unset", embed: nil, expected: nil},
		{
			name: "independent fields retain declaration order",
			embed: &codegen.KindEmbed{
				Fields: []codegen.EmbedField{
					{Name: "summary", Path: "spec.summary"},
					{Name: "title", Path: "spec.title"},
				},
			},
			expected: &sdkmanifest.ManifestVersionKindEmbed{
				Fields: []sdkmanifest.ManifestVersionKindEmbedField{
					{Name: "summary", Path: "spec.summary"},
					{Name: "title", Path: "spec.title"},
				},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, mver, err := processKindVersion(codegen.VersionedKind{
				Kind:         "Foo",
				PluralName:   "Foos",
				FolderScoped: true,
				Embed:        tc.embed,
			}, "v1", false)
			require.NoError(t, err)
			assert.Equal(t, tc.expected, mver.Embed)
			assert.Empty(t, mver.SearchFields)
		})
	}
}

func TestProcessKindVersion_IndependentSearchAndEmbedFields(t *testing.T) {
	schema := cuecontext.New().CompileString(`spec: { title: string, summary: string, count: int }`)
	require.NoError(t, schema.Err())

	_, mver, err := processKindVersion(codegen.VersionedKind{
		Kind:         "Foo",
		PluralName:   "Foos",
		FolderScoped: true,
		Schema:       schema,
		SearchFields: []codegen.SearchField{
			{Name: "title", Path: "spec.title", Type: "string", Capabilities: []string{"text"}},
			{Name: "count", Path: "spec.count", Type: "int64", Capabilities: []string{"filter"}},
		},
		Embed: &codegen.KindEmbed{
			Fields: []codegen.EmbedField{
				{Name: "summary", Path: "spec.summary"},
			},
		},
	}, "v1", false)
	require.NoError(t, err)
	assert.Equal(t, []sdkmanifest.ManifestVersionKindSearchField{
		{Name: "title", Path: "spec.title", Type: "string", Capabilities: []string{"text"}},
		{Name: "count", Path: "spec.count", Type: "int64", Capabilities: []string{"filter"}},
	}, mver.SearchFields)
	require.NotNil(t, mver.Embed)
	assert.Equal(t, []sdkmanifest.ManifestVersionKindEmbedField{
		{Name: "summary", Path: "spec.summary"},
	}, mver.Embed.Fields)
}

func TestBuildManifestData_GlobalEmbedReembedVersion(t *testing.T) {
	ctx := cuecontext.New()
	for _, tt := range []struct {
		name    string
		embed   map[string]sdkmanifest.KindCapabilities
		wantErr string
	}{
		{
			name:  "one revision for different versioned fields",
			embed: map[string]sdkmanifest.KindCapabilities{"Foo": {Embed: &sdkmanifest.ManifestResourceEmbed{ReembedVersion: 3}}},
		},
		{
			name:    "versioned fields require a resource revision",
			wantErr: "foos",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			manifest := &codegen.SimpleManifest{
				AppName:      "test",
				FullGroup:    "test.grafana.app",
				Capabilities: tt.embed,
				Hooks:        map[string]sdkmanifest.KindHooks{"Foo": {Conversions: []sdkmanifest.ObjectConversion{{Engine: "plugin"}}}},
				AllVersions: map[string]*codegen.SimpleVersion{
					"v1": {
						VersionProperties: codegen.VersionProperties{Name: "v1"},
						AllKinds: []codegen.VersionedKind{{
							Kind:       "Foo",
							PluralName: "Foos",
							Schema:     ctx.CompileString(`spec: { title: string }`),
							Embed: &codegen.KindEmbed{
								Fields: []codegen.EmbedField{{Name: "title", Path: "spec.title"}},
							},
						}},
					},
					"v2": {
						VersionProperties: codegen.VersionProperties{Name: "v2"},
						AllKinds: []codegen.VersionedKind{{
							Kind:       "Foo",
							PluralName: "Foos",
							Schema:     ctx.CompileString(`spec: { displayName: string }`),
							Embed: &codegen.KindEmbed{
								Fields: []codegen.EmbedField{{Name: "title", Path: "spec.displayName"}},
							},
						}},
					},
				},
			}

			got, err := BuildGroupDefinition(manifest, false)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, &sdkmanifest.ManifestResourceEmbed{ReembedVersion: 3}, got.Kinds["Foo"].Capabilities.Embed)
			require.Len(t, got.Versions, 2)
			require.Len(t, got.Kinds, 1)
			require.Len(t, got.Kinds["Foo"].Versions, 2)
			require.NotNil(t, got.Kinds["Foo"].Versions[got.Versions[0].Name].Embed)
			require.NotNil(t, got.Kinds["Foo"].Versions[got.Versions[1].Name].Embed)
			assert.Equal(t, []sdkmanifest.ManifestVersionKindEmbedField{{Name: "title", Path: "spec.title"}}, got.Kinds["Foo"].Versions[got.Versions[0].Name].Embed.Fields)
			assert.Equal(t, []sdkmanifest.ManifestVersionKindEmbedField{{Name: "title", Path: "spec.displayName"}}, got.Kinds["Foo"].Versions[got.Versions[1].Name].Embed.Fields)
		})
	}
}

func TestBuildManifestData_ValidateRoutes(t *testing.T) {
	for _, tt := range []struct {
		name    string
		path    string
		wantErr string
	}{
		{name: "valid route", path: "/query/{id}"},
		{name: "invalid route", path: "/{resource}/query", wantErr: "v1 /{resource}/query: a route must start with a literal segment"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			manifest := &codegen.SimpleManifest{
				AppName: "test", FullGroup: "test.grafana.app",
				AllVersions: map[string]*codegen.SimpleVersion{
					"v1": {
						VersionProperties: codegen.VersionProperties{Name: "v1"},
						ImportedRoutes: codegen.ScopedRoutes{ //nolint:staticcheck // ImportedRoutes uses the legacy route representation.
							Cluster: map[string]spec3.PathProps{tt.path: {Get: &spec3.Operation{}}},
						},
					},
				},
			}
			_, err := BuildGroupDefinition(manifest, false)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

// A long-running declaration a host would read as false fails generation, so
// the route is not left subject to the request timeout without anyone knowing.
func TestBuildManifestData_ValidateLongRunning(t *testing.T) {
	for _, tt := range []struct {
		name    string
		value   any
		wantErr string
	}{
		{name: "boolean", value: true},
		{name: "string", value: "true", wantErr: `v1 GET /stream: x-grafana-long-running must be a boolean, not "true"`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			op := &spec3.Operation{}
			op.AddExtension(routes.ExtensionLongRunning, tt.value)
			manifest := &codegen.SimpleManifest{
				AppName: "test", FullGroup: "test.grafana.app",
				AllVersions: map[string]*codegen.SimpleVersion{
					"v1": {
						VersionProperties: codegen.VersionProperties{Name: "v1"},
						ImportedRoutes: codegen.ScopedRoutes{ //nolint:staticcheck // ImportedRoutes uses the legacy route representation.
							Cluster: map[string]spec3.PathProps{"/stream": {Get: op}},
						},
					},
				},
			}
			_, err := BuildGroupDefinition(manifest, false)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestBuildManifestData_RejectsReservedKindRoutes(t *testing.T) {
	schema := cuecontext.New().CompileString("{}")
	manifest := &codegen.SimpleManifest{
		AppName: "test", FullGroup: "test.grafana.app",
		AllVersions: map[string]*codegen.SimpleVersion{
			"v1": {
				VersionProperties: codegen.VersionProperties{Name: "v1"},
				AllKinds: []codegen.VersionedKind{{
					Kind:       "Foo",
					PluralName: "foos",
					Schema:     schema,
				}},
				CustomRoutes: &codegen.VersionCustomRoutes{
					Namespaced: map[string]map[string]codegen.CustomRoute{
						"foos/search": {},
					},
				},
			},
		},
	}

	_, err := BuildGroupDefinition(manifest, false)
	require.ErrorContains(t, err, "custom route '/foos/search' conflicts with reserved 'search' route for kind 'foos'")
}

func TestCustomRouteExtensions(t *testing.T) {
	tests := []struct {
		name  string
		route codegen.CustomRoute
		want  spec.Extensions
	}{
		{
			name:  "no extensions and no authz",
			route: codegen.CustomRoute{},
			want:  nil,
		},
		{
			name: "extensions only",
			route: codegen.CustomRoute{
				Extensions: map[string]any{"x-foo": true},
			},
			want: spec.Extensions{"x-foo": true},
		},
		{
			name: "authz resource only",
			route: codegen.CustomRoute{
				Authz: &codegen.CustomRouteAuthz{Resource: "foos"},
			},
			want: spec.Extensions{routes.ExtensionAuthzResource: "foos"},
		},
		{
			name: "full authz",
			route: codegen.CustomRoute{
				Authz: &codegen.CustomRouteAuthz{
					Resource:    "foos",
					Subresource: new("reconcile"),
					Verb:        new("create"),
				},
			},
			want: spec.Extensions{
				routes.ExtensionAuthzResource:    "foos",
				routes.ExtensionAuthzSubresource: "reconcile",
				routes.ExtensionAuthzVerb:        "create",
			},
		},
		{
			name: "allow missing parent",
			route: codegen.CustomRoute{
				AllowMissingParent: true,
			},
			want: spec.Extensions{routes.ExtensionAllowMissingParent: true},
		},
		{
			name: "allow missing parent alongside authz",
			route: codegen.CustomRoute{
				Authz:              &codegen.CustomRouteAuthz{Resource: "foos"},
				AllowMissingParent: true,
			},
			want: spec.Extensions{
				routes.ExtensionAuthzResource:      "foos",
				routes.ExtensionAllowMissingParent: true,
			},
		},
		{
			name: "long running",
			route: codegen.CustomRoute{
				LongRunning: true,
			},
			want: spec.Extensions{routes.ExtensionLongRunning: true},
		},
		{
			name:  "any method",
			route: codegen.CustomRoute{AnyMethod: true},
			want:  spec.Extensions{extensionAnyMethod: true},
		},
		{
			name: "authz alongside extensions",
			route: codegen.CustomRoute{
				Extensions: map[string]any{"x-foo": true},
				Authz: &codegen.CustomRouteAuthz{
					Resource: "foos",
					Verb:     new("get"),
				},
			},
			want: spec.Extensions{
				"x-foo":                       true,
				routes.ExtensionAuthzResource: "foos",
				routes.ExtensionAuthzVerb:     "get",
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, customRouteExtensions(test.route))
		})
	}
}

func TestCustomRouteResponseToSpec3Responses_EmptyResponse(t *testing.T) {
	tests := []struct {
		name         string
		metadata     codegen.CustomRouteResponseMetadata
		wantProps    []string
		wantRequired []string
	}{
		{
			name:     "no metadata",
			metadata: codegen.CustomRouteResponseMetadata{},
		},
		{
			name:         "typeMeta",
			metadata:     codegen.CustomRouteResponseMetadata{TypeMeta: true},
			wantProps:    []string{keyAPIVersion, keyKind},
			wantRequired: []string{keyAPIVersion, keyKind},
		},
		{
			name:         "typeMeta and objectMeta",
			metadata:     codegen.CustomRouteResponseMetadata{TypeMeta: true, ObjectMeta: true},
			wantProps:    []string{keyAPIVersion, keyKind, keyMetadata},
			wantRequired: []string{keyAPIVersion, keyKind, keyMetadata},
		},
		{
			name:         "typeMeta and listMeta",
			metadata:     codegen.CustomRouteResponseMetadata{TypeMeta: true, ListMeta: true},
			wantProps:    []string{keyAPIVersion, keyKind, keyMetadata},
			wantRequired: []string{keyAPIVersion, keyKind, keyMetadata},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := cuecontext.New().CompileString(`{}`)
			responses, _, err := customRouteResponseToSpec3Responses(v, tt.metadata, "test")
			require.NoError(t, err)
			require.NotNil(t, responses.Default)
			schema := responses.Default.Content["application/json"].Schema
			props := make([]string, 0, len(schema.Properties))
			for k := range schema.Properties {
				props = append(props, k)
			}
			assert.ElementsMatch(t, tt.wantProps, props)
			assert.ElementsMatch(t, tt.wantRequired, schema.Required)
		})
	}
}

func TestBuildPathPropsFromMethods_Parameters(t *testing.T) {
	ctx := cuecontext.New()
	schema := func(src string) cue.Value { return ctx.CompileString(src) }
	get := func(t *testing.T, path string, request codegen.CustomRouteRequest) ([]*spec3.Parameter, error) {
		t.Helper()
		props, _, err := buildPathPropsFromMethods(path, map[string]codegen.CustomRoute{"GET": {Name: "getThing", Request: request}})
		if err != nil {
			return nil, err
		}
		return props.Get.Parameters, nil
	}
	byName := func(params []*spec3.Parameter) map[string]*spec3.Parameter {
		out := map[string]*spec3.Parameter{}
		for _, p := range params {
			out[p.Name] = p
		}
		return out
	}

	t.Run("a path parameter is a required string unless it has a schema", func(t *testing.T) {
		params, err := get(t, "/things/{kind}/{id}/{group}", codegen.CustomRouteRequest{Parameters: []codegen.CustomRouteParam{
			{Name: "kind", In: "path", Description: "Kind of the thing", Example: "Dashboard"},
			{Name: "group", In: "path", Description: "API group of the thing"},
			{Name: "id", In: "path", Schema: schema("int")},
		}})
		require.NoError(t, err)
		require.Len(t, params, 3)
		assert.Equal(t, []string{"group", "id", "kind"}, []string{params[0].Name, params[1].Name, params[2].Name}, "in name order")
		got := byName(params)
		for _, p := range params {
			assert.Equal(t, "path", p.In)
			assert.True(t, p.Required)
		}
		assert.Equal(t, spec.StringProperty(), got["group"].Schema)
		assert.Equal(t, spec.StringOrArray{"integer"}, got["id"].Schema.Type)
		assert.Equal(t, "Dashboard", got["kind"].Example)
		assert.Nil(t, got["group"].Example, "an example is only emitted when declared")
	})

	t.Run("a parameter that matches the rest of the path is found by its name", func(t *testing.T) {
		for _, path := range []string{"/files/{path}", "/files/{path...}", "/files/{path:*}"} {
			params, err := get(t, path, codegen.CustomRouteRequest{Parameters: []codegen.CustomRouteParam{{Name: "path", In: "path"}}})
			require.NoError(t, err, path)
			require.Len(t, params, 1, path)
		}
	})

	t.Run("a path parameter must be in the path, and cannot be optional", func(t *testing.T) {
		_, err := get(t, "/things/{id}", codegen.CustomRouteRequest{Parameters: []codegen.CustomRouteParam{{Name: "idd", In: "path"}}})
		require.ErrorContains(t, err, `path parameter "idd" is not a parameter in the path "/things/{id}"`)
		_, err = get(t, "/things/{id}", codegen.CustomRouteRequest{Parameters: []codegen.CustomRouteParam{{Name: "id", In: "path", Required: new(false)}}})
		require.ErrorContains(t, err, `path parameter "id" cannot be optional`)
	})

	t.Run("query parameters are defined by their entries", func(t *testing.T) {
		params, err := get(t, "/search", codegen.CustomRouteRequest{Parameters: []codegen.CustomRouteParam{
			{Name: "q", In: "query", Required: new(true), Description: "Terms to look for", Example: "dashboards"},
			{Name: "limit", In: "query", Schema: schema("int | *10"), Example: int64(25), Deprecated: true},
			{Name: "force", In: "query", Schema: schema("bool")},
		}})
		require.NoError(t, err)
		got := byName(params)
		require.Len(t, params, 3)
		assert.Equal(t, "query", got["q"].In)
		assert.True(t, got["q"].Required)
		assert.Equal(t, spec.StringProperty(), got["q"].Schema, "a string unless it has a schema")
		assert.Equal(t, "Terms to look for", got["q"].Description)
		assert.Equal(t, "dashboards", got["q"].Example)
		assert.False(t, got["limit"].Required, "a query parameter is optional unless it says so")
		assert.Equal(t, spec.StringOrArray{"integer"}, got["limit"].Schema.Type)
		assert.EqualValues(t, 10, got["limit"].Schema.Default, "the default comes from the schema")
		assert.Equal(t, int64(25), got["limit"].Example)
		assert.True(t, got["limit"].Deprecated)
		assert.Equal(t, spec.StringOrArray{"boolean"}, got["force"].Schema.Type)
	})

	t.Run("the deprecated query still defines query parameters, from its doc comments", func(t *testing.T) {
		params, err := get(t, "/search", codegen.CustomRouteRequest{Query: schema(`{
			// The search terms.
			q: string
			limit?: int
		}`)})
		require.NoError(t, err)
		got := byName(params)
		assert.Equal(t, "The search terms.", got["q"].Description)
		assert.True(t, got["q"].Required)
		assert.False(t, got["limit"].Required)
	})

	t.Run("a route declares query parameters in one place", func(t *testing.T) {
		_, err := get(t, "/search", codegen.CustomRouteRequest{
			Query:      schema(`{q: string}`),
			Parameters: []codegen.CustomRouteParam{{Name: "limit", In: "query"}},
		})
		require.ErrorContains(t, err, "declares query parameters in parameters and in the deprecated query")
	})

	t.Run("header and cookie parameters are emitted, after the path and query ones", func(t *testing.T) {
		params, err := get(t, "/things/{id}", codegen.CustomRouteRequest{Parameters: []codegen.CustomRouteParam{
			{Name: "session", In: "cookie", Required: new(true)},
			{Name: "X-Request-Id", In: "header", Description: "Correlates the request in logs", Example: "7f0c"},
			{Name: "page", In: "query"},
			{Name: "id", In: "path"},
		}})
		require.NoError(t, err)
		require.Len(t, params, 4)
		assert.Equal(t, []string{"path", "query", "header", "cookie"}, []string{params[0].In, params[1].In, params[2].In, params[3].In})
		got := byName(params)
		assert.False(t, got["X-Request-Id"].Required, "optional unless it says so")
		assert.True(t, got["session"].Required)
	})

	t.Run("a parameter is identified by its name and where it is", func(t *testing.T) {
		_, err := get(t, "/things/{id}", codegen.CustomRouteRequest{Parameters: []codegen.CustomRouteParam{
			{Name: "id", In: "path"}, {Name: "id", In: "query"}, {Name: "id", In: "header"},
		}})
		require.NoError(t, err, "the same name in other places is another parameter")
		_, err = get(t, "/things/{id}", codegen.CustomRouteRequest{Parameters: []codegen.CustomRouteParam{
			{Name: "id", In: "query"}, {Name: "id", In: "query"},
		}})
		require.ErrorContains(t, err, `query parameter "id" is declared twice`)
	})

	t.Run("an example has to satisfy the schema", func(t *testing.T) {
		_, err := get(t, "/search", codegen.CustomRouteRequest{Parameters: []codegen.CustomRouteParam{
			{Name: "limit", In: "query", Schema: schema("int"), Example: "many"},
		}})
		require.ErrorContains(t, err, `example many of query parameter "limit" does not satisfy its schema`)
		_, err = get(t, "/search", codegen.CustomRouteRequest{Parameters: []codegen.CustomRouteParam{
			{Name: "q", In: "query", Example: int64(3)},
		}})
		require.ErrorContains(t, err, `example 3 of query parameter "q" does not satisfy its schema`, "a parameter is a string without a schema")
	})
}

func TestBuildPathPropsFromMethods_OperationID(t *testing.T) {
	for _, tc := range []struct {
		name  string
		route codegen.CustomRoute
		want  string
	}{
		{name: "the route's name by default", route: codegen.CustomRoute{Name: "createStar"}, want: "createStar"},
		{name: "an override", route: codegen.CustomRoute{Name: "createStar", OperationID: "addStar"}, want: "addStar"},
		{name: "a default when there is no name", route: codegen.CustomRoute{}, want: defaultRouteName("PUT", "/star")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			props, _, err := buildPathPropsFromMethods("/star", map[string]codegen.CustomRoute{"PUT": tc.route})
			require.NoError(t, err)
			assert.Equal(t, tc.want, props.Put.OperationId)
		})
	}
}

func TestProcessKindVersion_FixedNames(t *testing.T) {
	for _, fixed := range [][]string{nil, {"current"}, {"a", "b"}} {
		kind, _, err := processKindVersion(codegen.VersionedKind{
			Kind: "Foo", FixedNames: fixed,
		}, "v1", false)
		require.NoError(t, err)
		assert.Equal(t, fixed, kind.FixedNames)
	}
}

func TestProcessKindVersion_NamingStrategy(t *testing.T) {
	kind, _, err := processKindVersion(codegen.VersionedKind{Kind: "Foo"}, "v1", false)
	require.NoError(t, err)
	assert.Nil(t, kind.NamingStrategy)

	kind, _, err = processKindVersion(codegen.VersionedKind{
		Kind: "Foo",
		NamingStrategy: &codegen.KindNamingStrategy{
			Mode: "owner",
			Owner: &codegen.KindOwnerNames{
				Owners:        []resource.Owner{resource.UserResourceOwner, resource.TeamResourceOwner},
				AllowOrgAdmin: true,
			},
		},
	}, "v1", false)
	require.NoError(t, err)
	assert.Equal(t, &sdkmanifest.ManifestKindNamingStrategy{
		Mode: "owner",
		Owner: &sdkmanifest.ManifestKindNamingStrategyOwner{
			Owners:        []resource.Owner{resource.UserResourceOwner, resource.TeamResourceOwner},
			AllowOrgAdmin: true,
		},
	}, kind.NamingStrategy)
}
