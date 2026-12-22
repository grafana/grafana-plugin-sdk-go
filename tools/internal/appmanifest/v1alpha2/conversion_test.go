package v1alpha2

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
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
			var openAPI sdkmanifest.VersionOpenAPI
			require.NoError(t, json.Unmarshal([]byte(document), &openAPI))
			data := ManifestData{Versions: []sdkmanifest.VersionDefinition{{Name: "v1", OpenAPI: openAPI}}}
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

func TestManifestVersionRouteSchemasConversion(t *testing.T) {
	legacy := AppManifestSpec{Versions: []AppManifestManifestVersion{{Name: "v1", Routes: &AppManifestManifestVersionRoutes{Schemas: map[string]any{"Result": map[string]any{"type": "string"}}}}}}
	data, err := legacy.ToManifestData()
	require.NoError(t, err)
	assert.Contains(t, data.Versions[0].OpenAPI.Components.Schemas, "Result")
	converted, err := SpecFromManifestData(data)
	require.NoError(t, err)
	require.Nil(t, converted.Versions[0].Routes)
	require.NotNil(t, converted.Versions[0].Openapi)
	restored, err := converted.ToManifestData()
	require.NoError(t, err)
	assert.Equal(t, data.Versions[0].OpenAPI, restored.Versions[0].OpenAPI)
}

func TestSearchFieldsConversion(t *testing.T) {
	ptr := func(s string) *string { return &s }
	truePtr := func() *bool { b := true; return &b }

	md := ManifestData{Kinds: map[string]sdkmanifest.KindDefinition{"Foo": {Versions: map[string]sdkmanifest.VersionedKindDefinition{"v1": {SearchFields: []sdkmanifest.SearchField{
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
	}}}}},
		AppName: "foo",
		Versions: []sdkmanifest.VersionDefinition{{
			Name:   "v1",
			Served: true,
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
	assert.Equal(t, md.Kinds["Foo"].Versions["v1"].SearchFields, roundTripped.Kinds["Foo"].Versions["v1"].SearchFields)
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
			md := ManifestData{Kinds: map[string]sdkmanifest.KindDefinition{"Foo": {Versions: map[string]sdkmanifest.VersionedKindDefinition{"v1": {}}, FolderScoped: tc.value}},
				AppName: "foo",
				Versions: []sdkmanifest.VersionDefinition{{
					Name:   "v1",
					Served: true,
				}},
			}

			// manifest -> spec: the pointer is copied verbatim.
			spec, err := SpecFromManifestData(md)
			require.NoError(t, err)
			assert.Equal(t, tc.value, spec.Versions[0].Kinds[0].FolderScoped)

			// spec -> manifest: the pointer is copied back verbatim, preserving unset vs explicit.
			roundTripped, err := spec.ToManifestData()
			require.NoError(t, err)
			assert.Equal(t, tc.value, roundTripped.Kinds["Foo"].FolderScoped)
		})
	}
}

func TestLegacyResourceName(t *testing.T) {
	for _, tc := range []struct {
		resource *string
		want     string
	}{
		{nil, "people"},
		{new("contacts"), "contacts"},
	} {
		legacy := AppManifestSpec{Versions: []AppManifestManifestVersion{{
			Name: "v1", Kinds: []AppManifestManifestVersionKind{{
				Kind: "Person", Plural: new("People"), Resource: tc.resource,
			}},
		}}}
		data, err := legacy.ToManifestData()
		require.NoError(t, err)
		require.Equal(t, tc.want, data.Kinds["Person"].Resource)
		exported, err := SpecFromManifestData(data)
		require.NoError(t, err)
		kind := exported.Versions[0].Kinds[0]
		require.Equal(t, new(tc.want), kind.Resource)
		require.Equal(t, new(tc.want), kind.Plural)
	}
}

func TestAppManifestSpec_ToManifestData(t *testing.T) {
	t.Run("successful conversion", func(t *testing.T) {
		// Legacy version arrays become separate shared and version-specific maps.
		file, err := os.ReadFile(filepath.Join("testfiles", "spec-01.json"))
		require.Nil(t, err)
		v1alpha2 := AppManifestSpec{}
		require.NoError(t, json.Unmarshal(file, &v1alpha2))
		schFile, err := os.ReadFile(filepath.Join("testfiles", "schema-01.json"))
		require.Nil(t, err)
		m := make(map[string]any)
		err = json.Unmarshal(schFile, &m)
		require.Nil(t, err)
		schema, err := sdkmanifest.RawSchemaFromMap(m, "Issue")
		require.NoError(t, err)
		md := ManifestData{
			AppName:          "issue-tracker-project",
			Group:            "issuetrackerproject.ext.grafana.com",
			PreferredVersion: "v1",
			Kinds:            map[string]sdkmanifest.KindDefinition{"Issue": {Versions: map[string]sdkmanifest.VersionedKindDefinition{"v1": {Schema: schema}}, Resource: "issues"}},
			Versions:         []sdkmanifest.VersionDefinition{{Name: "v1", Served: true}},
		}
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
		assert.Equal(t, ManifestData{
			AppName:  "foo",
			Versions: []sdkmanifest.VersionDefinition{},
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
		assert.Equal(t, map[string]ManifestRole{
			"foo": {
				Title:       "Foo",
				Description: "Bar",
				Kinds: []ManifestRoleKind{{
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
		search *sdkmanifest.Search
	}{
		{name: "unset", search: nil},
		{name: "empty", search: &sdkmanifest.Search{}},
		{name: "search opt-out", search: &sdkmanifest.Search{Endpoint: boolPtr(false)}},
		{name: "trash opt-out", search: &sdkmanifest.Search{Trash: boolPtr(false)}},
		{name: "explicit true", search: &sdkmanifest.Search{Endpoint: boolPtr(true), Trash: boolPtr(true)}},
		{name: "hybrid opt-in", search: &sdkmanifest.Search{Hybrid: boolPtr(true)}},
		{name: "hybrid explicit false", search: &sdkmanifest.Search{Hybrid: boolPtr(false)}},
		{name: "hybrid opt-in with search opt-out", search: &sdkmanifest.Search{Endpoint: boolPtr(false), Hybrid: boolPtr(true)}},
		{name: "global opt-in", search: &sdkmanifest.Search{Global: boolPtr(true)}},
		{name: "global explicit false", search: &sdkmanifest.Search{Global: boolPtr(false)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			md := ManifestData{Kinds: map[string]sdkmanifest.KindDefinition{"Foo": {Capabilities: sdkmanifest.KindCapabilities{Search: tc.search}, Versions: map[string]sdkmanifest.VersionedKindDefinition{"v1": {}}}},
				AppName: "foo",
				Versions: []sdkmanifest.VersionDefinition{{
					Name:   "v1",
					Served: true,
				}},
			}

			spec, err := SpecFromManifestData(md)
			require.NoError(t, err)

			// spec -> manifest: unset vs explicit is preserved in both directions.
			roundTripped, err := spec.ToManifestData()
			require.NoError(t, err)
			assert.Equal(t, tc.search, roundTripped.Kinds["Foo"].Capabilities.Search)
		})
	}
}

func TestExtensionsConversion(t *testing.T) {
	for _, tc := range []struct {
		name       string
		extensions sdkmanifest.KindCapabilities
	}{
		{name: "unset"},
		{name: "empty", extensions: sdkmanifest.KindCapabilities{}},
		{name: "partial ui", extensions: sdkmanifest.KindCapabilities{UI: &sdkmanifest.UI{Icon: "apps"}}},
		{
			name: "provisioning and ui",
			extensions: sdkmanifest.KindCapabilities{
				Provisioning: &sdkmanifest.Provisioning{Enabled: new(true)},
				UI: &sdkmanifest.UI{
					Icon: "apps", Route: "/a/foo/widgets/{name}", CreateRoute: "/a/foo/widgets/new", Label: "widget", LabelPlural: "widgets",
				},
			},
		},
		{
			name: "empty blocks",
			extensions: sdkmanifest.KindCapabilities{
				Provisioning: &sdkmanifest.Provisioning{},
			},
		},
		{
			name: "provisioning disabled",
			extensions: sdkmanifest.KindCapabilities{
				Provisioning: &sdkmanifest.Provisioning{Enabled: new(false)},
			},
		},
		{
			name: "provisioning enabled",
			extensions: sdkmanifest.KindCapabilities{
				Provisioning: &sdkmanifest.Provisioning{Enabled: new(true)},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			md := ManifestData{Kinds: map[string]sdkmanifest.KindDefinition{"Foo": {Capabilities: tc.extensions, Versions: map[string]sdkmanifest.VersionedKindDefinition{"v1": {}}}},
				AppName: "foo",
				Versions: []sdkmanifest.VersionDefinition{{
					Name:   "v1",
					Served: true,
				}},
			}

			spec, err := SpecFromManifestData(md)
			require.NoError(t, err)

			roundTripped, err := spec.ToManifestData()
			require.NoError(t, err)
			assert.Equal(t, tc.extensions, roundTripped.Kinds["Foo"].Capabilities)
		})
	}
}

func TestEmbedConversion(t *testing.T) {
	for _, tc := range []struct {
		name           string
		reembedVersion int
		embed          *sdkmanifest.Embed
		wantJSON       string
		wantRoundTrip  *sdkmanifest.Embed
	}{
		{name: "custom builder omits embedding declarations"},
		{
			name:           "initial re-embedding version",
			reembedVersion: 1,
			embed: &sdkmanifest.Embed{
				Fields: []sdkmanifest.EmbedField{
					{Name: "title", Path: "spec.title"},
				},
			},
			wantJSON: `{"fields":[{"name":"title","path":"spec.title"}]}`,
		},
		{
			name:           "increased re-embedding version with multiple fields",
			reembedVersion: 3,
			embed: &sdkmanifest.Embed{
				Fields: []sdkmanifest.EmbedField{
					{Name: "title", Path: "spec.title"},
					{Name: "tags", Path: "spec.tags"},
				},
			},
			wantJSON: `{"fields":[{"name":"title","path":"spec.title"},{"name":"tags","path":"spec.tags"}]}`,
		},
		{
			name:           "empty fields",
			reembedVersion: 1,
			embed: &sdkmanifest.Embed{
				Fields: []sdkmanifest.EmbedField{},
			},
			wantJSON: `{"fields":[]}`,
		},
		{
			name:           "zero-value embedding declaration",
			reembedVersion: 1,
			embed:          &sdkmanifest.Embed{},
			wantJSON:       `{"fields":[]}`,
			wantRoundTrip: &sdkmanifest.Embed{
				Fields: []sdkmanifest.EmbedField{},
			},
		},
		{
			name:           "resource revision without versioned fields",
			reembedVersion: 2,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			md := ManifestData{Kinds: map[string]sdkmanifest.KindDefinition{"Foo": {Versions: map[string]sdkmanifest.VersionedKindDefinition{"v1": {Embed: tc.embed, SearchFields: []sdkmanifest.SearchField{{
				Name:         "category",
				Path:         "spec.category",
				Type:         "string",
				Capabilities: []string{"filter"},
			}}}}, Resource: "foos"}},
				AppName: "foo",
				Versions: []sdkmanifest.VersionDefinition{{
					Name:   "v1",
					Served: true,
				}},
			}
			if tc.reembedVersion != 0 {
				foo := md.Kinds["Foo"]
				foo.Capabilities.Embed = &sdkmanifest.ResourceEmbed{ReembedVersion: tc.reembedVersion}
				md.Kinds["Foo"] = foo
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
				wantEmbedJSON, err := json.Marshal(map[string]AppManifestResourceEmbed{"foos": {ReembedVersion: int64(tc.reembedVersion)}})
				require.NoError(t, err)
				assert.JSONEq(t, string(wantEmbedJSON), string(specFields["embed"]))
			}
			var decoded AppManifestSpec
			require.NoError(t, json.Unmarshal(encoded, &decoded))
			roundTripped, err := decoded.ToManifestData()
			require.NoError(t, err)
			assert.Equal(t, md.Kinds["Foo"].Capabilities.Embed, roundTripped.Kinds["Foo"].Capabilities.Embed)
			wantRoundTrip := tc.wantRoundTrip
			if wantRoundTrip == nil {
				wantRoundTrip = tc.embed
			}
			assert.Equal(t, wantRoundTrip, roundTripped.Kinds["Foo"].Versions["v1"].Embed)
			assert.Equal(t, md.Kinds["Foo"].Versions["v1"].SearchFields, roundTripped.Kinds["Foo"].Versions["v1"].SearchFields)
		})
	}
}

func TestEmbedConversion_SharedReembedVersion(t *testing.T) {
	md := ManifestData{Kinds: map[string]sdkmanifest.KindDefinition{"Foo": {Versions: map[string]sdkmanifest.VersionedKindDefinition{"v1": {Embed: &sdkmanifest.Embed{Fields: []sdkmanifest.EmbedField{
		{Name: "title", Path: "spec.title"},
	}}}, "v2": {Embed: &sdkmanifest.Embed{Fields: []sdkmanifest.EmbedField{
		{Name: "title", Path: "spec.details.title"},
	}}}}, Resource: "foos", Capabilities: sdkmanifest.KindCapabilities{Embed: &sdkmanifest.ResourceEmbed{ReembedVersion: 3}}}, "Child": {Capabilities: sdkmanifest.KindCapabilities{Embed: &sdkmanifest.ResourceEmbed{ReembedVersion: 7}}, Versions: map[string]sdkmanifest.VersionedKindDefinition{"v1": {}, "v2": {}}, Resource: "children"}},
		AppName: "testapp",
		Group:   "testapp.grafana.app",
		Versions: []sdkmanifest.VersionDefinition{
			{
				Name:   "v1",
				Served: true,
			},
			{
				Name:   "v2",
				Served: true,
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
	assert.Equal(t, md.Kinds["Foo"].Capabilities.Embed, roundTripped.Kinds["Foo"].Capabilities.Embed)
	for ki, def := range md.Kinds {
		for vi, kind := range def.Versions {
			assert.Equal(t, kind.Embed, roundTripped.Kinds[ki].Versions[vi].Embed)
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
			data := ManifestData{Kinds: map[string]sdkmanifest.KindDefinition{"Foo": {Versions: map[string]sdkmanifest.VersionedKindDefinition{"v1": {}}}}, AppName: "foo", Versions: []sdkmanifest.VersionDefinition{{
				Name: "v1", Served: true,
			}}}
			if tc.value != nil {
				foo := data.Kinds["Foo"]
				foo.Capabilities.Storage = &sdkmanifest.Storage{ListKeys: tc.value}
				data.Kinds["Foo"] = foo
			}
			spec, err := SpecFromManifestData(data)
			require.NoError(t, err)
			encoded, err := json.Marshal(spec)
			require.NoError(t, err)
			var decoded AppManifestSpec
			require.NoError(t, json.Unmarshal(encoded, &decoded))
			roundTrip, err := decoded.ToManifestData()
			require.NoError(t, err)
			assert.Equal(t, data.Kinds["Foo"].Capabilities.Storage, roundTrip.Kinds["Foo"].Capabilities.Storage)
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
			data := ManifestData{Kinds: map[string]sdkmanifest.KindDefinition{"Foo": {Versions: map[string]sdkmanifest.VersionedKindDefinition{"v1": {}}, FixedNames: tc.fixed}}, AppName: "foo", Versions: []sdkmanifest.VersionDefinition{{
				Name: "v1", Served: true,
			}}}
			spec, err := SpecFromManifestData(data)
			require.NoError(t, err)
			encoded, err := json.Marshal(spec)
			require.NoError(t, err)
			var decoded AppManifestSpec
			require.NoError(t, json.Unmarshal(encoded, &decoded))
			roundTrip, err := decoded.ToManifestData()
			require.NoError(t, err)
			assert.Equal(t, tc.fixed, roundTrip.Kinds["Foo"].FixedNames)
		})
	}
}

func TestNamingStrategyConversion(t *testing.T) {
	for _, tc := range []struct {
		name     string
		strategy *sdkmanifest.NamingStrategy
	}{
		{name: "omitted"},
		{name: "mode only", strategy: &sdkmanifest.NamingStrategy{Mode: sdkmanifest.NamingStrategyModeOwner}},
		{name: "owners only", strategy: &sdkmanifest.NamingStrategy{
			Mode:  sdkmanifest.NamingStrategyModeOwner,
			Owner: &sdkmanifest.OwnerNamingStrategy{Owners: []resource.Owner{resource.UserResourceOwner}},
		}},
		{name: "everything", strategy: &sdkmanifest.NamingStrategy{
			Mode: sdkmanifest.NamingStrategyModeOwner,
			Owner: &sdkmanifest.OwnerNamingStrategy{
				Owners:        []resource.Owner{resource.NamespaceResourceOwner, resource.UserResourceOwner, resource.TeamResourceOwner},
				AllowOrgAdmin: true,
			},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := ManifestData{Kinds: map[string]sdkmanifest.KindDefinition{"Foo": {Versions: map[string]sdkmanifest.VersionedKindDefinition{"v1": {}}, NamingStrategy: tc.strategy}}, AppName: "foo", Versions: []sdkmanifest.VersionDefinition{{
				Name: "v1", Served: true,
			}}}
			spec, err := SpecFromManifestData(data)
			require.NoError(t, err)
			encoded, err := json.Marshal(spec)
			require.NoError(t, err)
			var decoded AppManifestSpec
			require.NoError(t, json.Unmarshal(encoded, &decoded))
			roundTrip, err := decoded.ToManifestData()
			if tc.name == "mode only" {
				require.ErrorContains(t, err, "requires at least one owner")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.strategy, roundTrip.Kinds["Foo"].NamingStrategy)
		})
	}
}

func TestExtraPermissionsConversion(t *testing.T) {
	kind := func(group, resource string, actions ...sdkmanifest.KindPermissionAction) sdkmanifest.KindPermission {
		return sdkmanifest.KindPermission{Group: group, Resource: resource, Actions: actions}
	}
	tests := []struct {
		name     string
		perms    *Permissions
		wantSpec bool
	}{
		{name: "nil", perms: nil},
		{name: "empty lists", perms: &Permissions{}},
		{
			name:     "access kinds only",
			perms:    &Permissions{AccessKinds: []sdkmanifest.KindPermission{kind("foo.test", "foos", "get", "list")}},
			wantSpec: true,
		},
		{
			name:     "delegated access kinds only",
			perms:    &Permissions{DelegatedAccessKinds: []sdkmanifest.KindPermission{kind("bar.test", "bars", "create")}},
			wantSpec: true,
		},
		{
			name: "both",
			perms: &Permissions{
				AccessKinds:          []sdkmanifest.KindPermission{kind("foo.test", "foos", "get")},
				DelegatedAccessKinds: []sdkmanifest.KindPermission{kind("bar.test", "bars", "create", "update")},
			},
			wantSpec: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := ManifestData{AppName: "test", Group: "test.ext.grafana.app", ExtraPermissions: tt.perms}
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
	details, err := sdkmanifest.RawSchemaFromMap(map[string]any{
		"HealthCheckDetails": map[string]any{"type": "object", "properties": map[string]any{"features": map[string]any{"$ref": "#/components/schemas/Features"}}},
		"Features":           map[string]any{"type": "object", "properties": map[string]any{"enabled": map[string]any{"type": "boolean"}}},
	}, "HealthCheckDetails")
	require.NoError(t, err)
	data := ManifestData{Kinds: map[string]sdkmanifest.KindDefinition{"Widget": {Versions: map[string]sdkmanifest.VersionedKindDefinition{"v1": {Health: &sdkmanifest.Health{Endpoint: new(true), Details: details}}}}}, Versions: []sdkmanifest.VersionDefinition{{Name: "v1"}}}
	converted, err := SpecFromManifestData(data)
	require.NoError(t, err)
	encoded, err := json.Marshal(converted)
	require.NoError(t, err)
	var decoded AppManifestSpec
	require.NoError(t, json.Unmarshal(encoded, &decoded))
	restored, err := decoded.ToManifestData()
	require.NoError(t, err)
	require.Equal(t, data.Kinds["Widget"].Versions["v1"].Health, restored.Kinds["Widget"].Versions["v1"].Health)
	require.Nil(t, restored.Kinds["Widget"].Versions["v1"].Schema)
}

func TestQueryEndpointConversion(t *testing.T) {
	for _, endpoint := range []*bool{nil, new(true), new(false)} {
		data := ManifestData{Kinds: map[string]sdkmanifest.KindDefinition{"DataSource": {Versions: map[string]sdkmanifest.VersionedKindDefinition{"v1": {Health: &sdkmanifest.Health{}, Query: &sdkmanifest.Query{Endpoint: endpoint}}}, Resource: "datasources"}}, Versions: []sdkmanifest.VersionDefinition{{Name: "v1"}}}
		converted, err := SpecFromManifestData(data)
		require.NoError(t, err)
		restored, err := converted.ToManifestData()
		require.NoError(t, err)
		require.NotNil(t, restored.Kinds["DataSource"].Versions["v1"].Query)
		require.Equal(t, endpoint == nil || *endpoint, *restored.Kinds["DataSource"].Versions["v1"].Query.Endpoint)
	}
}

func TestLegacyConversionDefault(t *testing.T) {
	data := ManifestData{Group: "example.test", Kinds: map[string]sdkmanifest.KindDefinition{"Thing": {Versions: map[string]sdkmanifest.VersionedKindDefinition{"v1": {}, "v2": {}}, Resource: "things", Hooks: sdkmanifest.KindHooks{Conversions: []sdkmanifest.ObjectConversion{{Engine: "plugin"}}}}}}
	for _, v := range []string{"v1", "v2"} {
		data.Versions = append(data.Versions, sdkmanifest.VersionDefinition{Name: v, Served: true})
	}
	spec, err := SpecFromManifestData(data)
	require.NoError(t, err)
	for _, v := range spec.Versions {
		require.Equal(t, new(true), v.Kinds[0].Conversion)
	}
	restored, err := spec.ToManifestData()
	require.NoError(t, err)
	require.Equal(t, data.Kinds, restored.GroupDefinition().Kinds)
	spec.Versions[1].Kinds[0].Conversion = new(false)
	_, err = spec.ToManifestData()
	require.ErrorContains(t, err, "does not match")
	d := data.Kinds["Thing"]
	d.Hooks.Conversions = []sdkmanifest.ObjectConversion{{Source: "v1", Target: "v2", Engine: "risor", Script: "object"}}
	data.Kinds["Thing"] = d
	_, err = SpecFromManifestData(data)
	require.ErrorContains(t, err, "cannot represent")
}

func TestDuplicateKindInVersion(t *testing.T) {
	var spec AppManifestSpec
	require.NoError(t, json.Unmarshal([]byte(`{"versions":[{"name":"v1","kinds":[{"kind":"Thing"},{"kind":"Thing"}]}]}`), &spec))
	_, err := spec.ToManifestData()
	require.ErrorContains(t, err, "duplicate kind")
}

func TestRejectUnknownEmbeddingResource(t *testing.T) {
	spec := AppManifestSpec{Embed: map[string]AppManifestResourceEmbed{"missing": {ReembedVersion: 1}}}
	_, err := spec.ToManifestData()
	require.ErrorContains(t, err, `unknown resource "missing"`)
}

func TestLegacyPreferredVersionSkipsUnserved(t *testing.T) {
	spec := AppManifestSpec{Versions: []AppManifestManifestVersion{
		{Name: "v1"}, {Name: "v2", Served: new(false)}, {Name: "v0", Rewrite: new("v1")},
	}}
	data, err := spec.ToManifestData()
	require.NoError(t, err)
	require.Equal(t, "v1", data.PreferredVersion)
}
