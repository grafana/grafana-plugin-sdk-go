package v1alpha1

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

func TestAppManifestSpec_ToManifestData(t *testing.T) {
	t.Run("successful conversion", func(t *testing.T) {
		// For v1alpha1, app.ManifestData is essentially a subset of v1alpha1.AppManifestSpec,
		// so we only need to check that the same JSON loaded for the AppManifestSpec and using ToManifestData()
		// is identical to loading that JSON for app.ManifestData
		file, err := os.ReadFile(filepath.Join("testfiles", "spec-01.json"))
		require.Nil(t, err)
		v1alpha1 := AppManifestSpec{}
		md := app.ManifestData{}
		err = json.Unmarshal(file, &v1alpha1)
		require.Nil(t, err)
		err = json.Unmarshal(file, &md)
		require.Nil(t, err)
		schFile, err := os.ReadFile(filepath.Join("testfiles", "schema-01.json"))
		require.Nil(t, err)
		m := make(map[string]any)
		err = json.Unmarshal(schFile, &m)
		require.Nil(t, err)
		md.Versions[0].Kinds[0].Schema, err = app.VersionSchemaFromMap(m, md.Versions[0].Kinds[0].Kind)
		require.Nil(t, err)
		v1md, err := v1alpha1.ToManifestData()
		require.Nil(t, err)
		assert.Equal(t, md, v1md)
	})

	t.Run("no versions", func(t *testing.T) {
		v1alpha1 := AppManifestSpec{
			AppName: "foo",
		}
		md, err := v1alpha1.ToManifestData()
		require.NoError(t, err)
		assert.Equal(t, app.ManifestData{
			AppName:  "foo",
			Versions: []app.ManifestVersion{},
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
		v1alpha1 := AppManifestSpec{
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
		md, err := v1alpha1.ToManifestData()
		require.NoError(t, err)
		permSet := string(roleKind1.PermissionSet)
		assert.Equal(t, map[string]app.ManifestRole{
			"foo": {
				Title:       "Foo",
				Description: "Bar",
				Kinds: []app.ManifestRoleKind{{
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
			data := app.ManifestData{AppName: "foo", Versions: []app.ManifestVersion{{
				Name: "v1", Served: true, Kinds: []app.ManifestVersionKind{{
					Kind: "Foo", Scope: "Namespaced",
				}},
			}}}
			if tc.value != nil {
				data.Versions[0].Kinds[0].Storage = &app.ManifestVersionKindStorage{ListKeys: tc.value}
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
			data := app.ManifestData{AppName: "foo", Versions: []app.ManifestVersion{{
				Name: "v1", Served: true, Kinds: []app.ManifestVersionKind{{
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
		strategy *app.ManifestKindNamingStrategy
	}{
		{name: "omitted"},
		{name: "mode only", strategy: &app.ManifestKindNamingStrategy{Mode: app.NamingStrategyModeOwner}},
		{name: "owners only", strategy: &app.ManifestKindNamingStrategy{
			Mode:  app.NamingStrategyModeOwner,
			Owner: &app.ManifestKindNamingStrategyOwner{Owners: []resource.Owner{resource.UserResourceOwner}},
		}},
		{name: "everything", strategy: &app.ManifestKindNamingStrategy{
			Mode: app.NamingStrategyModeOwner,
			Owner: &app.ManifestKindNamingStrategyOwner{
				Owners:        []resource.Owner{resource.NamespaceResourceOwner, resource.UserResourceOwner, resource.TeamResourceOwner},
				AllowOrgAdmin: true,
			},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := app.ManifestData{AppName: "foo", Versions: []app.ManifestVersion{{
				Name: "v1", Served: true, Kinds: []app.ManifestVersionKind{{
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
	kind := func(group, resource string, actions ...app.KindPermissionAction) app.KindPermission {
		return app.KindPermission{Group: group, Resource: resource, Actions: actions}
	}
	tests := []struct {
		name     string
		perms    *app.Permissions
		wantSpec bool
	}{
		{name: "nil", perms: nil},
		{name: "empty lists", perms: &app.Permissions{}},
		{
			name:     "access kinds only",
			perms:    &app.Permissions{AccessKinds: []app.KindPermission{kind("foo.test", "foos", "get", "list")}},
			wantSpec: true,
		},
		{
			name:     "delegated access kinds only",
			perms:    &app.Permissions{DelegatedAccessKinds: []app.KindPermission{kind("bar.test", "bars", "create")}},
			wantSpec: true,
		},
		{
			name: "both",
			perms: &app.Permissions{
				AccessKinds:          []app.KindPermission{kind("foo.test", "foos", "get")},
				DelegatedAccessKinds: []app.KindPermission{kind("bar.test", "bars", "create", "update")},
			},
			wantSpec: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := app.ManifestData{AppName: "test", Group: "test.ext.grafana.app", ExtraPermissions: tt.perms}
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
