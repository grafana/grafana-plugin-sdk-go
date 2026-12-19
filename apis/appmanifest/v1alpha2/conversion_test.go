package v1alpha2

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/validation/spec"

	sdkapi "github.com/grafana/grafana-plugin-sdk-go/v3/api"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

func TestManifestVersionOpenAPIConversion(t *testing.T) {
	for _, document := range []string{
		`{}`,
		`{"paths":{},"components":{"schemas":{},"responses":{}}}`,
		`{"paths":{"/test":{"get":{"operationId":"test"}}}}`,
		`{"components":{"schemas":{"Test":{"type":"string"}}}}`,
		`{"components":{"responses":{"OK":{"description":"success"}}}}`,
		`{"components":{"examples":{"Sample":{"value":{"message":"hello"}}}}}`,
		`{"components":{"examples":{"Alias":{"$ref":"#/components/examples/Sample"},"Sample":{"value":{"$ref":"literal data"}}}}}`,
	} {
		t.Run(document, func(t *testing.T) {
			var openAPI sdkapi.ManifestVersionOpenAPI
			require.NoError(t, json.Unmarshal([]byte(document), &openAPI))
			data := sdkapi.GroupDefinition{Versions: []sdkapi.ManifestVersion{{Name: "v1", OpenAPI: openAPI}}}
			converted, err := SpecFromManifestData(data)
			require.NoError(t, err)
			if openAPI.IsZero() {
				assert.Nil(t, converted.Versions[0].Openapi)
				return
			}
			require.NotNil(t, converted.Versions[0].Openapi)
			restored, err := converted.ToManifestData()
			require.NoError(t, err)
			assert.Equal(t, openAPI, restored.Versions[0].OpenAPI)
		})
	}
}

//nolint:staticcheck // Legacy route schemas must survive conversion.
func TestManifestVersionRouteSchemasConversion(t *testing.T) {
	data := sdkapi.GroupDefinition{Versions: []sdkapi.ManifestVersion{{
		Name: "v1",
		Routes: sdkapi.ManifestVersionRoutes{Schemas: map[string]spec.Schema{
			"Result": {SchemaProps: spec.SchemaProps{Type: []string{"string"}}},
		}},
	}}}
	converted, err := SpecFromManifestData(data)
	require.NoError(t, err)
	require.NotNil(t, converted.Versions[0].Routes)
	assert.Contains(t, converted.Versions[0].Routes.Schemas, "Result")
	restored, err := converted.ToManifestData()
	require.NoError(t, err)
	assert.Equal(t, data.Versions[0].Routes, restored.Versions[0].Routes)
}

func TestSearchFieldsConversion(t *testing.T) {
	ptr := func(s string) *string { return &s }
	truePtr := func() *bool { b := true; return &b }

	md := sdkapi.GroupDefinition{
		AppName: "foo",
		Versions: []sdkapi.ManifestVersion{{
			Name:   "v1",
			Served: true,
			Kinds: []sdkapi.ManifestVersionKind{{
				Kind:  "Foo",
				Scope: "Namespaced",
				SearchFields: []sdkapi.ManifestVersionKindSearchField{
					{
						Name:         "email",
						Path:         "spec.email",
						Type:         "string",
						Capabilities: []string{"filter", "text", "retrieve"},
						Description:  "User email",
					},
					{
						Name:             "labels",
						Type:             "int64",
						Array:            true,
						Capabilities:     []string{"filter", "retrieve"},
						EmitZeroIfAbsent: true,
					},
				},
			}},
		}},
	}

	// manifest -> spec: optional scalars become pointers and only the set ones are
	// populated; type and capabilities become the generated enum types.
	spec, err := SpecFromManifestData(md)
	require.NoError(t, err)
	require.Len(t, spec.Versions[0].Kinds[0].SearchFields, 2)
	assert.Equal(t, AppManifestSearchField{
		Name:         "email",
		Path:         ptr("spec.email"),
		Type:         AppManifestSearchFieldTypeString,
		Capabilities: []AppManifestSearchFieldCapabilities{"filter", "text", "retrieve"},
		Description:  ptr("User email"),
	}, spec.Versions[0].Kinds[0].SearchFields[0])
	assert.Equal(t, AppManifestSearchField{
		Name:             "labels",
		Type:             AppManifestSearchFieldTypeInt64,
		Array:            truePtr(),
		Capabilities:     []AppManifestSearchFieldCapabilities{"filter", "retrieve"},
		EmitZeroIfAbsent: truePtr(),
	}, spec.Versions[0].Kinds[0].SearchFields[1])
	encoded, err := json.Marshal(spec.Versions[0].Kinds[0].SearchFields)
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), `"embed"`)

	// spec -> manifest: the set pointers are dereferenced back, unset ones stay zero.
	roundTripped, err := spec.ToManifestData()
	require.NoError(t, err)
	assert.Equal(t, md.Versions[0].Kinds[0].SearchFields, roundTripped.Versions[0].Kinds[0].SearchFields)
}

func TestFolderScopedConversion(t *testing.T) {
	boolPtr := func(b bool) *bool { return &b }

	for _, tc := range []struct {
		name  string
		value *bool
	}{
		{name: "unset", value: nil},
		{name: "explicit true", value: boolPtr(true)},
		{name: "explicit false", value: boolPtr(false)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			md := sdkapi.GroupDefinition{
				AppName: "foo",
				Versions: []sdkapi.ManifestVersion{{
					Name:   "v1",
					Served: true,
					Kinds: []sdkapi.ManifestVersionKind{{
						Kind:         "Foo",
						Scope:        "Namespaced",
						FolderScoped: tc.value,
					}},
				}},
			}

			// manifest -> spec: the pointer is copied verbatim.
			spec, err := SpecFromManifestData(md)
			require.NoError(t, err)
			assert.Equal(t, tc.value, spec.Versions[0].Kinds[0].FolderScoped)

			// spec -> manifest: the pointer is copied back verbatim, preserving unset vs explicit.
			roundTripped, err := spec.ToManifestData()
			require.NoError(t, err)
			assert.Equal(t, tc.value, roundTripped.Versions[0].Kinds[0].FolderScoped)
		})
	}
}

func TestAppManifestSpec_ToManifestData(t *testing.T) {
	t.Run("successful conversion", func(t *testing.T) {
		// For v1alpha2, sdkapi.GroupDefinition is essentially a subset of v1alpha2.AppManifestSpec,
		// so we only need to check that the same JSON loaded for the AppManifestSpec and using ToManifestData()
		// is identical to loading that JSON for sdkapi.GroupDefinition
		file, err := os.ReadFile(filepath.Join("testfiles", "spec-01.json"))
		require.Nil(t, err)
		v1alpha2 := AppManifestSpec{}
		md := sdkapi.GroupDefinition{}
		err = json.Unmarshal(file, &v1alpha2)
		require.Nil(t, err)
		err = json.Unmarshal(file, &md)
		require.Nil(t, err)
		schFile, err := os.ReadFile(filepath.Join("testfiles", "schema-01.json"))
		require.Nil(t, err)
		m := make(map[string]any)
		err = json.Unmarshal(schFile, &m)
		require.Nil(t, err)
		md.Versions[0].Kinds[0].Schema, err = sdkapi.VersionSchemaFromMap(m, md.Versions[0].Kinds[0].Kind)
		require.Nil(t, err)
		require.Nil(t, err)
		v1md, err := v1alpha2.ToManifestData()
		require.Nil(t, err)
		assert.Equal(t, md, v1md)
	})

	t.Run("bad schema data", func(t *testing.T) {
		v1alpha2 := AppManifestSpec{
			Versions: []AppManifestManifestVersion{{
				Kinds: []AppManifestManifestVersionKind{{
					Kind: "Foo",
					Schemas: map[string]any{
						"bar": "foo", // Bad OpenAPI document, conversion will fail when loading the openAPI
					},
				}},
			}},
		}
		_, err := v1alpha2.ToManifestData()
		assert.Equal(t, errors.New("schemas for Foo must contain an entry named 'Foo'"), err)
	})

	t.Run("no versions", func(t *testing.T) {
		v1alpha2 := AppManifestSpec{
			AppName: "foo",
		}
		md, err := v1alpha2.ToManifestData()
		require.NoError(t, err)
		assert.Equal(t, sdkapi.GroupDefinition{
			AppName:  "foo",
			Versions: []sdkapi.ManifestVersion{},
		}, md)
	})

	t.Run("Roles not cast", func(t *testing.T) {
		roleKind1 := AppManifestRoleKindWithPermissionSet{
			Kind:          "Kind1",
			PermissionSet: "viewer",
		}
		roleKind1Json, err := json.Marshal(roleKind1)
		require.Nil(t, err)
		var roleKind1Unmarshaled any
		assert.Nil(t, json.Unmarshal(roleKind1Json, &roleKind1Unmarshaled))
		roleKind2 := AppManifestRoleKindWithVerbs{
			Kind:  "Kind2",
			Verbs: []string{"get", "list"},
		}
		roleKind2Json, err := json.Marshal(roleKind2)
		require.Nil(t, err)
		var roleKind2Unmarshaled any
		assert.Nil(t, json.Unmarshal(roleKind2Json, &roleKind2Unmarshaled))
		spec := AppManifestSpec{
			AppName: "foo",
			Versions: []AppManifestManifestVersion{{
				Name:  "v1",
				Kinds: []AppManifestManifestVersionKind{{Kind: "Kind1"}, {Kind: "Kind2"}},
			}},
			Roles: map[string]AppManifestRole{
				"foo": {
					Title:       "Foo",
					Description: "Bar",
					Kinds:       []AppManifestRoleKind{roleKind1Unmarshaled, roleKind2Unmarshaled},
				},
			},
		}
		md, err := spec.ToManifestData()
		require.NoError(t, err)
		permSet := string(roleKind1.PermissionSet)
		assert.Equal(t, map[string]sdkapi.ManifestRole{
			"foo": {
				Title:       "Foo",
				Description: "Bar",
				Kinds: []sdkapi.ManifestRoleKind{{
					Kind:          roleKind1.Kind,
					PermissionSet: &permSet,
				}, {
					Kind:  roleKind2.Kind,
					Verbs: roleKind2.Verbs,
				}},
				Routes: []string{},
			},
		}, md.Roles)
	})
}

func TestSearchEndpointsConversion(t *testing.T) {
	boolPtr := func(b bool) *bool { return &b }

	for _, tc := range []struct {
		name   string
		search *sdkapi.ManifestVersionKindSearch
	}{
		{name: "unset", search: nil},
		{name: "empty", search: &sdkapi.ManifestVersionKindSearch{}},
		{name: "search opt-out", search: &sdkapi.ManifestVersionKindSearch{Endpoint: boolPtr(false)}},
		{name: "trash opt-out", search: &sdkapi.ManifestVersionKindSearch{Trash: boolPtr(false)}},
		{name: "explicit true", search: &sdkapi.ManifestVersionKindSearch{Endpoint: boolPtr(true), Trash: boolPtr(true)}},
		{name: "hybrid opt-in", search: &sdkapi.ManifestVersionKindSearch{Hybrid: boolPtr(true)}},
		{name: "hybrid explicit false", search: &sdkapi.ManifestVersionKindSearch{Hybrid: boolPtr(false)}},
		{name: "hybrid opt-in with search opt-out", search: &sdkapi.ManifestVersionKindSearch{Endpoint: boolPtr(false), Hybrid: boolPtr(true)}},
		{name: "global opt-in", search: &sdkapi.ManifestVersionKindSearch{Global: boolPtr(true)}},
		{name: "global explicit false", search: &sdkapi.ManifestVersionKindSearch{Global: boolPtr(false)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			md := sdkapi.GroupDefinition{
				AppName: "foo",
				Versions: []sdkapi.ManifestVersion{{
					Name:   "v1",
					Served: true,
					Kinds: []sdkapi.ManifestVersionKind{{
						Kind:   "Foo",
						Scope:  "Namespaced",
						Search: tc.search,
					}},
				}},
			}

			spec, err := SpecFromManifestData(md)
			require.NoError(t, err)

			// spec -> manifest: unset vs explicit is preserved in both directions.
			roundTripped, err := spec.ToManifestData()
			require.NoError(t, err)
			assert.Equal(t, tc.search, roundTripped.Versions[0].Kinds[0].Search)
		})
	}
}

func TestExtensionsConversion(t *testing.T) {
	for _, tc := range []struct {
		name       string
		extensions *sdkapi.ManifestVersionKindExtensions
	}{
		{name: "unset"},
		{name: "empty", extensions: &sdkapi.ManifestVersionKindExtensions{}},
		{name: "partial ui", extensions: &sdkapi.ManifestVersionKindExtensions{UI: &sdkapi.ManifestVersionKindUI{Icon: "apps"}}},
		{
			name: "provisioning and ui",
			extensions: &sdkapi.ManifestVersionKindExtensions{
				Provisioning: &sdkapi.ManifestVersionKindProvisioning{Enabled: new(true)},
				UI: &sdkapi.ManifestVersionKindUI{
					Icon: "apps", Route: "/a/foo/widgets/{name}", CreateRoute: "/a/foo/widgets/new", Label: "widget", LabelPlural: "widgets",
				},
			},
		},
		{
			name: "empty blocks",
			extensions: &sdkapi.ManifestVersionKindExtensions{
				Provisioning: &sdkapi.ManifestVersionKindProvisioning{},
			},
		},
		{
			name: "provisioning disabled",
			extensions: &sdkapi.ManifestVersionKindExtensions{
				Provisioning: &sdkapi.ManifestVersionKindProvisioning{Enabled: new(false)},
			},
		},
		{
			name: "provisioning enabled",
			extensions: &sdkapi.ManifestVersionKindExtensions{
				Provisioning: &sdkapi.ManifestVersionKindProvisioning{Enabled: new(true)},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			md := sdkapi.GroupDefinition{
				AppName: "foo",
				Versions: []sdkapi.ManifestVersion{{
					Name:   "v1",
					Served: true,
					Kinds: []sdkapi.ManifestVersionKind{{
						Kind:       "Foo",
						Scope:      "Namespaced",
						Extensions: tc.extensions,
					}},
				}},
			}

			spec, err := SpecFromManifestData(md)
			require.NoError(t, err)

			roundTripped, err := spec.ToManifestData()
			require.NoError(t, err)
			assert.Equal(t, tc.extensions, roundTripped.Versions[0].Kinds[0].Extensions)
		})
	}
}

func TestEmbedConversion(t *testing.T) {
	for _, tc := range []struct {
		name           string
		reembedVersion int
		embed          *sdkapi.ManifestVersionKindEmbed
		wantJSON       string
		wantRoundTrip  *sdkapi.ManifestVersionKindEmbed
	}{
		{name: "custom builder omits embedding declarations"},
		{
			name:           "initial re-embedding version",
			reembedVersion: 1,
			embed: &sdkapi.ManifestVersionKindEmbed{
				Fields: []sdkapi.ManifestVersionKindEmbedField{
					{Name: "title", Path: "spec.title"},
				},
			},
			wantJSON: `{"fields":[{"name":"title","path":"spec.title"}]}`,
		},
		{
			name:           "increased re-embedding version with multiple fields",
			reembedVersion: 3,
			embed: &sdkapi.ManifestVersionKindEmbed{
				Fields: []sdkapi.ManifestVersionKindEmbedField{
					{Name: "title", Path: "spec.title"},
					{Name: "tags", Path: "spec.tags"},
				},
			},
			wantJSON: `{"fields":[{"name":"title","path":"spec.title"},{"name":"tags","path":"spec.tags"}]}`,
		},
		{
			name:           "empty fields",
			reembedVersion: 1,
			embed: &sdkapi.ManifestVersionKindEmbed{
				Fields: []sdkapi.ManifestVersionKindEmbedField{},
			},
			wantJSON: `{"fields":[]}`,
		},
		{
			name:           "zero-value embedding declaration",
			reembedVersion: 1,
			embed:          &sdkapi.ManifestVersionKindEmbed{},
			wantJSON:       `{"fields":[]}`,
			wantRoundTrip: &sdkapi.ManifestVersionKindEmbed{
				Fields: []sdkapi.ManifestVersionKindEmbedField{},
			},
		},
		{
			name:           "resource revision without versioned fields",
			reembedVersion: 2,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			md := sdkapi.GroupDefinition{
				AppName: "foo",
				Versions: []sdkapi.ManifestVersion{{
					Name:   "v1",
					Served: true,
					Kinds: []sdkapi.ManifestVersionKind{{
						Kind:     "Foo",
						Plural:   "Foos",
						Resource: "foos",
						Scope:    "Namespaced",
						Embed:    tc.embed,
						SearchFields: []sdkapi.ManifestVersionKindSearchField{{
							Name:         "category",
							Path:         "spec.category",
							Type:         "string",
							Capabilities: []string{"filter"},
						}},
					}},
				}},
			}
			if tc.reembedVersion != 0 {
				md.Embed = map[string]sdkapi.ManifestResourceEmbed{
					"foos": {ReembedVersion: tc.reembedVersion},
				}
			}

			require.NoError(t, md.Validate())
			spec, err := SpecFromManifestData(md)
			require.NoError(t, err)
			kindJSON, err := json.Marshal(spec.Versions[0].Kinds[0])
			require.NoError(t, err)
			var kindFields map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(kindJSON, &kindFields))
			if tc.embed == nil {
				assert.NotContains(t, kindFields, "embed")
			} else {
				assert.JSONEq(t, tc.wantJSON, string(kindFields["embed"]))
			}
			assert.NotContains(t, string(kindFields["searchFields"]), `"embed"`)
			encoded, err := json.Marshal(spec)
			require.NoError(t, err)
			var specFields map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(encoded, &specFields))
			if tc.reembedVersion == 0 {
				assert.NotContains(t, specFields, "embed")
			} else {
				wantEmbedJSON, err := json.Marshal(md.Embed)
				require.NoError(t, err)
				assert.JSONEq(t, string(wantEmbedJSON), string(specFields["embed"]))
			}
			var decoded AppManifestSpec
			require.NoError(t, json.Unmarshal(encoded, &decoded))
			roundTripped, err := decoded.ToManifestData()
			require.NoError(t, err)
			assert.Equal(t, md.Embed, roundTripped.Embed)
			wantRoundTrip := tc.wantRoundTrip
			if wantRoundTrip == nil {
				wantRoundTrip = tc.embed
			}
			assert.Equal(t, wantRoundTrip, roundTripped.Versions[0].Kinds[0].Embed)
			assert.Equal(t, md.Versions[0].Kinds[0].SearchFields, roundTripped.Versions[0].Kinds[0].SearchFields)
		})
	}
}

func TestEmbedConversion_SharedReembedVersion(t *testing.T) {
	md := sdkapi.GroupDefinition{
		AppName: "testapp",
		Group:   "testapp.grafana.app",
		Embed: map[string]sdkapi.ManifestResourceEmbed{
			"foos":     {ReembedVersion: 3},
			"children": {ReembedVersion: 7},
		},
		Versions: []sdkapi.ManifestVersion{
			{
				Name:   "v1",
				Served: true,
				Kinds: []sdkapi.ManifestVersionKind{
					{
						Kind:  "Foo",
						Scope: "Namespaced",
						Embed: &sdkapi.ManifestVersionKindEmbed{Fields: []sdkapi.ManifestVersionKindEmbedField{
							{Name: "title", Path: "spec.title"},
						}},
					},
					{
						Kind:   "Child",
						Plural: "children", Resource: "children",
						Scope: "Namespaced",
					},
				},
			},
			{
				Name:   "v2",
				Served: true,
				Kinds: []sdkapi.ManifestVersionKind{
					{
						Kind:  "Foo",
						Scope: "Namespaced",
						Embed: &sdkapi.ManifestVersionKindEmbed{Fields: []sdkapi.ManifestVersionKindEmbedField{
							{Name: "title", Path: "spec.details.title"},
						}},
					},
					{
						Kind:   "Child",
						Plural: "children", Resource: "children",
						Scope: "Namespaced",
					},
				},
			},
		},
	}

	spec, err := SpecFromManifestData(md)
	require.NoError(t, err)
	encoded, err := json.Marshal(spec)
	require.NoError(t, err)
	var specFields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(encoded, &specFields))
	assert.JSONEq(t, `{"foos":{"reembedVersion":3},"children":{"reembedVersion":7}}`, string(specFields["embed"]))
	assert.NotContains(t, string(specFields["versions"]), `"reembedVersion"`)

	var decoded AppManifestSpec
	require.NoError(t, json.Unmarshal(encoded, &decoded))
	roundTripped, err := decoded.ToManifestData()
	require.NoError(t, err)
	assert.Equal(t, md.Embed, roundTripped.Embed)
	for vi, version := range md.Versions {
		for ki, kind := range version.Kinds {
			assert.Equal(t, kind.Embed, roundTripped.Versions[vi].Kinds[ki].Embed)
		}
	}
}

func TestListKeysConversion(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value *bool
	}{
		{name: "omitted"},
		{name: "enabled", value: new(true)},
		{name: "disabled", value: new(false)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := sdkapi.GroupDefinition{AppName: "foo", Versions: []sdkapi.ManifestVersion{{
				Name: "v1", Served: true, Kinds: []sdkapi.ManifestVersionKind{{
					Kind: "Foo", Scope: "Namespaced",
				}},
			}}}
			if tc.value != nil {
				data.Versions[0].Kinds[0].Storage = &sdkapi.ManifestVersionKindStorage{ListKeys: tc.value}
			}
			spec, err := SpecFromManifestData(data)
			require.NoError(t, err)
			encoded, err := json.Marshal(spec)
			require.NoError(t, err)
			var decoded AppManifestSpec
			require.NoError(t, json.Unmarshal(encoded, &decoded))
			roundTrip, err := decoded.ToManifestData()
			require.NoError(t, err)
			assert.Equal(t, data.Versions[0].Kinds[0].Storage, roundTrip.Versions[0].Kinds[0].Storage)
		})
	}
}

func TestFixedNamesConversion(t *testing.T) {
	for _, tc := range []struct {
		name  string
		fixed []string
	}{
		{name: "omitted"},
		{name: "one", fixed: []string{"current"}},
		{name: "several", fixed: []string{"a", "b"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := sdkapi.GroupDefinition{AppName: "foo", Versions: []sdkapi.ManifestVersion{{
				Name: "v1", Served: true, Kinds: []sdkapi.ManifestVersionKind{{
					Kind: "Foo", Scope: "Namespaced", FixedNames: tc.fixed,
				}},
			}}}
			spec, err := SpecFromManifestData(data)
			require.NoError(t, err)
			encoded, err := json.Marshal(spec)
			require.NoError(t, err)
			var decoded AppManifestSpec
			require.NoError(t, json.Unmarshal(encoded, &decoded))
			roundTrip, err := decoded.ToManifestData()
			require.NoError(t, err)
			assert.Equal(t, tc.fixed, roundTrip.Versions[0].Kinds[0].FixedNames)
		})
	}
}

func TestNamingStrategyConversion(t *testing.T) {
	for _, tc := range []struct {
		name     string
		strategy *sdkapi.ManifestKindNamingStrategy
	}{
		{name: "omitted"},
		{name: "mode only", strategy: &sdkapi.ManifestKindNamingStrategy{Mode: sdkapi.NamingStrategyModeOwner}},
		{name: "owners only", strategy: &sdkapi.ManifestKindNamingStrategy{
			Mode:  sdkapi.NamingStrategyModeOwner,
			Owner: &sdkapi.ManifestKindNamingStrategyOwner{Owners: []resource.Owner{resource.UserResourceOwner}},
		}},
		{name: "everything", strategy: &sdkapi.ManifestKindNamingStrategy{
			Mode: sdkapi.NamingStrategyModeOwner,
			Owner: &sdkapi.ManifestKindNamingStrategyOwner{
				Owners:        []resource.Owner{resource.NamespaceResourceOwner, resource.UserResourceOwner, resource.TeamResourceOwner},
				AllowOrgAdmin: true,
			},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := sdkapi.GroupDefinition{AppName: "foo", Versions: []sdkapi.ManifestVersion{{
				Name: "v1", Served: true, Kinds: []sdkapi.ManifestVersionKind{{
					Kind: "Foo", Scope: "Namespaced", NamingStrategy: tc.strategy,
				}},
			}}}
			spec, err := SpecFromManifestData(data)
			require.NoError(t, err)
			encoded, err := json.Marshal(spec)
			require.NoError(t, err)
			var decoded AppManifestSpec
			require.NoError(t, json.Unmarshal(encoded, &decoded))
			roundTrip, err := decoded.ToManifestData()
			require.NoError(t, err)
			assert.Equal(t, tc.strategy, roundTrip.Versions[0].Kinds[0].NamingStrategy)
		})
	}
}

func TestExtraPermissionsConversion(t *testing.T) {
	kind := func(group, resource string, actions ...sdkapi.KindPermissionAction) sdkapi.KindPermission {
		return sdkapi.KindPermission{Group: group, Resource: resource, Actions: actions}
	}
	tests := []struct {
		name     string
		perms    *sdkapi.Permissions
		wantSpec bool
	}{
		{name: "nil", perms: nil},
		{name: "empty lists", perms: &sdkapi.Permissions{}},
		{
			name:     "access kinds only",
			perms:    &sdkapi.Permissions{AccessKinds: []sdkapi.KindPermission{kind("foo.test", "foos", "get", "list")}},
			wantSpec: true,
		},
		{
			name:     "delegated access kinds only",
			perms:    &sdkapi.Permissions{DelegatedAccessKinds: []sdkapi.KindPermission{kind("bar.test", "bars", "create")}},
			wantSpec: true,
		},
		{
			name: "both",
			perms: &sdkapi.Permissions{
				AccessKinds:          []sdkapi.KindPermission{kind("foo.test", "foos", "get")},
				DelegatedAccessKinds: []sdkapi.KindPermission{kind("bar.test", "bars", "create", "update")},
			},
			wantSpec: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := sdkapi.GroupDefinition{AppName: "test", Group: "test.ext.grafana.app", ExtraPermissions: tt.perms}
			spec, err := SpecFromManifestData(data)
			require.NoError(t, err)
			if !tt.wantSpec {
				assert.Nil(t, spec.ExtraPermissions)
				return
			}
			require.NotNil(t, spec.ExtraPermissions)
			// accessKinds is required by the schema, so it must never be null.
			assert.NotNil(t, spec.ExtraPermissions.AccessKinds)

			got, err := spec.ToManifestData()
			require.NoError(t, err)
			require.NotNil(t, got.ExtraPermissions)
			assert.ElementsMatch(t, tt.perms.AccessKinds, got.ExtraPermissions.AccessKinds)
			assert.Equal(t, tt.perms.DelegatedAccessKinds, got.ExtraPermissions.DelegatedAccessKinds)
		})
	}
}

func TestHealthDetailsConversion(t *testing.T) {
	details, err := sdkapi.VersionSchemaFromMap(map[string]any{
		"HealthCheckDetails": map[string]any{"type": "object", "properties": map[string]any{"features": map[string]any{"$ref": "#/components/schemas/Features"}}},
		"Features":           map[string]any{"type": "object", "properties": map[string]any{"enabled": map[string]any{"type": "boolean"}}},
	}, "HealthCheckDetails")
	require.NoError(t, err)
	data := sdkapi.GroupDefinition{Versions: []sdkapi.ManifestVersion{{Name: "v1", Kinds: []sdkapi.ManifestVersionKind{{Kind: "Widget", Health: &sdkapi.ManifestVersionKindHealth{Endpoint: new(true), Details: details}}}}}}
	converted, err := SpecFromManifestData(data)
	require.NoError(t, err)
	encoded, err := json.Marshal(converted)
	require.NoError(t, err)
	var decoded AppManifestSpec
	require.NoError(t, json.Unmarshal(encoded, &decoded))
	restored, err := decoded.ToManifestData()
	require.NoError(t, err)
	require.Equal(t, data.Versions[0].Kinds[0].Health, restored.Versions[0].Kinds[0].Health)
	require.Nil(t, restored.Versions[0].Kinds[0].Schema)
}

func TestQueryEndpointConversion(t *testing.T) {
	for _, endpoint := range []*bool{nil, new(true), new(false)} {
		data := sdkapi.GroupDefinition{Versions: []sdkapi.ManifestVersion{{Name: "v1", Kinds: []sdkapi.ManifestVersionKind{{Kind: "DataSource", Resource: "datasources", Health: &sdkapi.ManifestVersionKindHealth{}, Query: &sdkapi.ManifestVersionKindQuery{Endpoint: endpoint}}}}}}
		converted, err := SpecFromManifestData(data)
		require.NoError(t, err)
		restored, err := converted.ToManifestData()
		require.NoError(t, err)
		require.NotNil(t, restored.Versions[0].Kinds[0].Query)
		require.Equal(t, endpoint == nil || *endpoint, *restored.Versions[0].Kinds[0].Query.Endpoint)
	}
}
