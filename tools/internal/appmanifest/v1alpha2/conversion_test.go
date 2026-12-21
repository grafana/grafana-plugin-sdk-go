package v1alpha2

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"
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
			var openAPI sdkapp.VersionOpenAPI
			require.NoError(t, json.Unmarshal([]byte(document), &openAPI))
			data := ManifestData{Versions: []sdkapp.VersionDefinition{{Name: "v1", OpenAPI: openAPI}}}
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

	md := ManifestData{Kinds: map[string]sdkapp.KindDefinition{"Foo": {Versions: map[string]sdkapp.VersionedKindDefinition{"v1": {SearchFields: []sdkapp.ManifestVersionKindSearchField{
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
		Versions: []sdkapp.VersionDefinition{{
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
			md := ManifestData{Kinds: map[string]sdkapp.KindDefinition{"Foo": {Versions: map[string]sdkapp.VersionedKindDefinition{"v1": {}}, FolderScoped: tc.value}},
				AppName: "foo",
				Versions: []sdkapp.VersionDefinition{{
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
		schema, err := sdkapp.VersionSchemaFromMap(m, "Issue")
		require.NoError(t, err)
		md := ManifestData{
			AppName:          "issue-tracker-project",
			Group:            "issuetrackerproject.ext.grafana.com",
			PreferredVersion: "v1",
			Kinds:            map[string]sdkapp.KindDefinition{"Issue": {Versions: map[string]sdkapp.VersionedKindDefinition{"v1": {Schema: schema}}, Plural: "Issues", Resource: "issues"}},
			Versions:         []sdkapp.VersionDefinition{{Name: "v1", Served: true}},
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
			Versions: []sdkapp.VersionDefinition{},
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
		search *sdkapp.ManifestVersionKindSearch
	}{
		{name: "unset", search: nil},
		{name: "empty", search: &sdkapp.ManifestVersionKindSearch{}},
		{name: "search opt-out", search: &sdkapp.ManifestVersionKindSearch{Endpoint: boolPtr(false)}},
		{name: "trash opt-out", search: &sdkapp.ManifestVersionKindSearch{Trash: boolPtr(false)}},
		{name: "explicit true", search: &sdkapp.ManifestVersionKindSearch{Endpoint: boolPtr(true), Trash: boolPtr(true)}},
		{name: "hybrid opt-in", search: &sdkapp.ManifestVersionKindSearch{Hybrid: boolPtr(true)}},
		{name: "hybrid explicit false", search: &sdkapp.ManifestVersionKindSearch{Hybrid: boolPtr(false)}},
		{name: "hybrid opt-in with search opt-out", search: &sdkapp.ManifestVersionKindSearch{Endpoint: boolPtr(false), Hybrid: boolPtr(true)}},
		{name: "global opt-in", search: &sdkapp.ManifestVersionKindSearch{Global: boolPtr(true)}},
		{name: "global explicit false", search: &sdkapp.ManifestVersionKindSearch{Global: boolPtr(false)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			md := ManifestData{Kinds: map[string]sdkapp.KindDefinition{"Foo": {Capabilities: sdkapp.KindCapabilities{Search: tc.search}, Versions: map[string]sdkapp.VersionedKindDefinition{"v1": {}}}},
				AppName: "foo",
				Versions: []sdkapp.VersionDefinition{{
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
		extensions sdkapp.KindCapabilities
	}{
		{name: "unset"},
		{name: "empty", extensions: sdkapp.KindCapabilities{}},
		{name: "partial ui", extensions: sdkapp.KindCapabilities{UI: &sdkapp.ManifestVersionKindUI{Icon: "apps"}}},
		{
			name: "provisioning and ui",
			extensions: sdkapp.KindCapabilities{
				Provisioning: &sdkapp.ManifestVersionKindProvisioning{Enabled: new(true)},
				UI: &sdkapp.ManifestVersionKindUI{
					Icon: "apps", Route: "/a/foo/widgets/{name}", CreateRoute: "/a/foo/widgets/new", Label: "widget", LabelPlural: "widgets",
				},
			},
		},
		{
			name: "empty blocks",
			extensions: sdkapp.KindCapabilities{
				Provisioning: &sdkapp.ManifestVersionKindProvisioning{},
			},
		},
		{
			name: "provisioning disabled",
			extensions: sdkapp.KindCapabilities{
				Provisioning: &sdkapp.ManifestVersionKindProvisioning{Enabled: new(false)},
			},
		},
		{
			name: "provisioning enabled",
			extensions: sdkapp.KindCapabilities{
				Provisioning: &sdkapp.ManifestVersionKindProvisioning{Enabled: new(true)},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			md := ManifestData{Kinds: map[string]sdkapp.KindDefinition{"Foo": {Capabilities: tc.extensions, Versions: map[string]sdkapp.VersionedKindDefinition{"v1": {}}}},
				AppName: "foo",
				Versions: []sdkapp.VersionDefinition{{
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
		embed          *sdkapp.ManifestVersionKindEmbed
		wantJSON       string
		wantRoundTrip  *sdkapp.ManifestVersionKindEmbed
	}{
		{name: "custom builder omits embedding declarations"},
		{
			name:           "initial re-embedding version",
			reembedVersion: 1,
			embed: &sdkapp.ManifestVersionKindEmbed{
				Fields: []sdkapp.ManifestVersionKindEmbedField{
					{Name: "title", Path: "spec.title"},
				},
			},
			wantJSON: `{"fields":[{"name":"title","path":"spec.title"}]}`,
		},
		{
			name:           "increased re-embedding version with multiple fields",
			reembedVersion: 3,
			embed: &sdkapp.ManifestVersionKindEmbed{
				Fields: []sdkapp.ManifestVersionKindEmbedField{
					{Name: "title", Path: "spec.title"},
					{Name: "tags", Path: "spec.tags"},
				},
			},
			wantJSON: `{"fields":[{"name":"title","path":"spec.title"},{"name":"tags","path":"spec.tags"}]}`,
		},
		{
			name:           "empty fields",
			reembedVersion: 1,
			embed: &sdkapp.ManifestVersionKindEmbed{
				Fields: []sdkapp.ManifestVersionKindEmbedField{},
			},
			wantJSON: `{"fields":[]}`,
		},
		{
			name:           "zero-value embedding declaration",
			reembedVersion: 1,
			embed:          &sdkapp.ManifestVersionKindEmbed{},
			wantJSON:       `{"fields":[]}`,
			wantRoundTrip: &sdkapp.ManifestVersionKindEmbed{
				Fields: []sdkapp.ManifestVersionKindEmbedField{},
			},
		},
		{
			name:           "resource revision without versioned fields",
			reembedVersion: 2,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			md := ManifestData{Kinds: map[string]sdkapp.KindDefinition{"Foo": {Versions: map[string]sdkapp.VersionedKindDefinition{"v1": {Embed: tc.embed, SearchFields: []sdkapp.ManifestVersionKindSearchField{{
				Name:         "category",
				Path:         "spec.category",
				Type:         "string",
				Capabilities: []string{"filter"},
			}}}}, Plural: "Foos", Resource: "foos"}},
				AppName: "foo",
				Versions: []sdkapp.VersionDefinition{{
					Name:   "v1",
					Served: true,
				}},
			}
			if tc.reembedVersion != 0 {
				foo := md.Kinds["Foo"]
				foo.Capabilities.Embed = &sdkapp.ManifestResourceEmbed{ReembedVersion: tc.reembedVersion}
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
				wantEmbedJSON, err := json.Marshal(map[string]*sdkapp.ManifestResourceEmbed{"foos": md.Kinds["Foo"].Capabilities.Embed})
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
	md := ManifestData{Kinds: map[string]sdkapp.KindDefinition{"Foo": {Versions: map[string]sdkapp.VersionedKindDefinition{"v1": {Embed: &sdkapp.ManifestVersionKindEmbed{Fields: []sdkapp.ManifestVersionKindEmbedField{
		{Name: "title", Path: "spec.title"},
	}}}, "v2": {Embed: &sdkapp.ManifestVersionKindEmbed{Fields: []sdkapp.ManifestVersionKindEmbedField{
		{Name: "title", Path: "spec.details.title"},
	}}}}, Resource: "foos", Capabilities: sdkapp.KindCapabilities{Embed: &sdkapp.ManifestResourceEmbed{ReembedVersion: 3}}}, "Child": {Capabilities: sdkapp.KindCapabilities{Embed: &sdkapp.ManifestResourceEmbed{ReembedVersion: 7}}, Versions: map[string]sdkapp.VersionedKindDefinition{"v1": {}, "v2": {}}, Plural: "children", Resource: "children"}},
		AppName: "testapp",
		Group:   "testapp.grafana.app",
		Versions: []sdkapp.VersionDefinition{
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
			data := ManifestData{Kinds: map[string]sdkapp.KindDefinition{"Foo": {Versions: map[string]sdkapp.VersionedKindDefinition{"v1": {}}}}, AppName: "foo", Versions: []sdkapp.VersionDefinition{{
				Name: "v1", Served: true,
			}}}
			if tc.value != nil {
				foo := data.Kinds["Foo"]
				foo.Capabilities.Storage = &sdkapp.ManifestVersionKindStorage{ListKeys: tc.value}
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
			data := ManifestData{Kinds: map[string]sdkapp.KindDefinition{"Foo": {Versions: map[string]sdkapp.VersionedKindDefinition{"v1": {}}, FixedNames: tc.fixed}}, AppName: "foo", Versions: []sdkapp.VersionDefinition{{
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
		strategy *sdkapp.ManifestKindNamingStrategy
	}{
		{name: "omitted"},
		{name: "mode only", strategy: &sdkapp.ManifestKindNamingStrategy{Mode: sdkapp.NamingStrategyModeOwner}},
		{name: "owners only", strategy: &sdkapp.ManifestKindNamingStrategy{
			Mode:  sdkapp.NamingStrategyModeOwner,
			Owner: &sdkapp.ManifestKindNamingStrategyOwner{Owners: []resource.Owner{resource.UserResourceOwner}},
		}},
		{name: "everything", strategy: &sdkapp.ManifestKindNamingStrategy{
			Mode: sdkapp.NamingStrategyModeOwner,
			Owner: &sdkapp.ManifestKindNamingStrategyOwner{
				Owners:        []resource.Owner{resource.NamespaceResourceOwner, resource.UserResourceOwner, resource.TeamResourceOwner},
				AllowOrgAdmin: true,
			},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := ManifestData{Kinds: map[string]sdkapp.KindDefinition{"Foo": {Versions: map[string]sdkapp.VersionedKindDefinition{"v1": {}}, NamingStrategy: tc.strategy}}, AppName: "foo", Versions: []sdkapp.VersionDefinition{{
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
			assert.Equal(t, tc.strategy, roundTrip.Kinds["Foo"].NamingStrategy)
		})
	}
}

func TestExtraPermissionsConversion(t *testing.T) {
	kind := func(group, resource string, actions ...sdkapp.KindPermissionAction) sdkapp.KindPermission {
		return sdkapp.KindPermission{Group: group, Resource: resource, Actions: actions}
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
			perms:    &Permissions{AccessKinds: []sdkapp.KindPermission{kind("foo.test", "foos", "get", "list")}},
			wantSpec: true,
		},
		{
			name:     "delegated access kinds only",
			perms:    &Permissions{DelegatedAccessKinds: []sdkapp.KindPermission{kind("bar.test", "bars", "create")}},
			wantSpec: true,
		},
		{
			name: "both",
			perms: &Permissions{
				AccessKinds:          []sdkapp.KindPermission{kind("foo.test", "foos", "get")},
				DelegatedAccessKinds: []sdkapp.KindPermission{kind("bar.test", "bars", "create", "update")},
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
	details, err := sdkapp.VersionSchemaFromMap(map[string]any{
		"HealthCheckDetails": map[string]any{"type": "object", "properties": map[string]any{"features": map[string]any{"$ref": "#/components/schemas/Features"}}},
		"Features":           map[string]any{"type": "object", "properties": map[string]any{"enabled": map[string]any{"type": "boolean"}}},
	}, "HealthCheckDetails")
	require.NoError(t, err)
	data := ManifestData{Kinds: map[string]sdkapp.KindDefinition{"Widget": {Versions: map[string]sdkapp.VersionedKindDefinition{"v1": {Health: &sdkapp.ManifestVersionKindHealth{Endpoint: new(true), Details: details}}}}}, Versions: []sdkapp.VersionDefinition{{Name: "v1"}}}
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
		data := ManifestData{Kinds: map[string]sdkapp.KindDefinition{"DataSource": {Versions: map[string]sdkapp.VersionedKindDefinition{"v1": {Health: &sdkapp.ManifestVersionKindHealth{}, Query: &sdkapp.ManifestVersionKindQuery{Endpoint: endpoint}}}, Resource: "datasources"}}, Versions: []sdkapp.VersionDefinition{{Name: "v1"}}}
		converted, err := SpecFromManifestData(data)
		require.NoError(t, err)
		restored, err := converted.ToManifestData()
		require.NoError(t, err)
		require.NotNil(t, restored.Kinds["DataSource"].Versions["v1"].Query)
		require.Equal(t, endpoint == nil || *endpoint, *restored.Kinds["DataSource"].Versions["v1"].Query.Endpoint)
	}
}

func TestLegacyConversionDefault(t *testing.T) {
	data := ManifestData{Group: "example.test", Kinds: map[string]sdkapp.KindDefinition{"Thing": {Versions: map[string]sdkapp.VersionedKindDefinition{"v1": {}, "v2": {}}, Plural: "Things", Resource: "things", Hooks: sdkapp.KindHooks{Conversions: []sdkapp.ObjectConversion{{Engine: "plugin"}}}}}}
	for _, v := range []string{"v1", "v2"} {
		data.Versions = append(data.Versions, sdkapp.VersionDefinition{Name: v, Served: true})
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
	d.Hooks.Conversions = []sdkapp.ObjectConversion{{Source: "v1", Target: "v2", Engine: "risor", Script: "object"}}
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
