package appmanifest

import (
	"bytes"
	"encoding/json/v2"
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/stretchr/testify/require"
)

func TestAccessAcrossLegacyGroups(t *testing.T) {
	m := app.PluginManifest{ID: "sample-app", Roles: app.PluginRoles{
		Declare: map[string]app.Role{"reader": {Title: "Reader", Description: "Read both", Kinds: []app.RoleKind{
			{Group: "one.ext.grafana.app", Kind: "Widget", PermissionSet: new("viewer")},
			{Group: "two.ext.grafana.app", Kind: "Widget", Verbs: []string{"get"}},
		}}}, Bindings: &app.ManifestRoleBindings{Viewer: []string{"reader"}},
	}, Access: app.PluginAccess{
		Kinds:       []app.KindPermission{{Group: "folder.grafana.app", Resource: "folders", Actions: []app.KindPermissionAction{"get"}}},
		Permissions: []app.Permission{{Action: "plugins.app:access", Scope: "plugins:id:sample"}},
	}, APIs: []app.GroupDefinition{settingsAPI("sample-app")}}
	for _, group := range []string{"one.ext.grafana.app", "two.ext.grafana.app"} {
		m.APIs = append(m.APIs, app.GroupDefinition{Kinds: map[string]app.KindDefinition{"Widget": {Plural: "Widgets", Resource: "widgets", Namespaced: true}}, Group: group, Versions: []app.ManifestVersion{{Name: "v1", Kinds: map[string]app.ManifestVersionKind{"Widget": {}}}}})
	}
	docs, err := ExportAppManifests(m)
	require.NoError(t, err)
	require.Len(t, docs, 3)
	for i, doc := range docs[1:] {
		var envelope struct {
			Spec struct {
				Roles map[string]struct {
					Kinds []struct {
						Kind string `json:"kind"`
					} `json:"kinds"`
				} `json:"roles"`
			} `json:"spec"`
		}
		require.NoError(t, json.Unmarshal(doc, &envelope))
		require.Len(t, envelope.Spec.Roles["reader"].Kinds, 1)
		require.NotContains(t, string(doc), `"permissions"`)
		require.Contains(t, string(doc), m.APIs[i+1].Group)
	}
	restored, err := ImportAppManifests(app.PluginManifest{ID: m.ID}, bytes.NewReader(docs[0]), bytes.NewReader(docs[1]), bytes.NewReader(docs[2]))
	require.NoError(t, err)
	require.Equal(t, m.Roles.Declare, restored.Roles.Declare)
	require.Equal(t, m.Roles.Bindings, restored.Roles.Bindings)
	require.Equal(t, m.Access.Kinds, restored.Access.Kinds)
	require.Empty(t, restored.Access.Permissions, "legacy AppManifest cannot represent IAM grants")
	// Import preserves the supplied plugin's IAM declarations.
	restored, err = ImportAppManifests(app.PluginManifest{ID: m.ID, Access: app.PluginAccess{Permissions: m.Access.Permissions}}, bytes.NewReader(docs[0]), bytes.NewReader(docs[1]), bytes.NewReader(docs[2]))
	require.NoError(t, err)
	require.Equal(t, m.Access, restored.Access)
}

func TestImportRejectsAdditionalBindings(t *testing.T) {
	raw := `{"apiVersion":"apps.grafana.app/v1alpha2","kind":"AppManifest","spec":{"appName":"sample-app","group":"sample-app","versions":[],"roles":{"reader":{"title":"Reader","description":"Read"}},"roleBindings":{"additional":{"anonymous":["reader"]}}}}`
	m, err := ImportAppManifests(app.PluginManifest{ID: "sample-app"}, bytes.NewReader([]byte(raw)))
	require.ErrorContains(t, err, "roleBindings.additional is not supported")
	require.Equal(t, app.PluginManifest{}, m)
}

func TestImportRejectsLegacyRoleRoutes(t *testing.T) {
	raw := `{"apiVersion":"apps.grafana.app/v1alpha2","kind":"AppManifest","spec":{"appName":"sample-app","group":"sample-app","versions":[],"roles":{"reader":{"title":"Reader","description":"Read","routes":["getHello"]}}}}`
	m, err := ImportAppManifests(app.PluginManifest{ID: "sample-app"}, bytes.NewReader([]byte(raw)))
	require.ErrorContains(t, err, `legacy role "reader" uses routes`)
	require.ErrorContains(t, err, "declare route authz requirements")
	require.Equal(t, app.PluginManifest{}, m)
}

func TestImportOmitsOperatorMetadata(t *testing.T) {
	raw := `{"apiVersion":"apps.grafana.app/v1alpha2","kind":"AppManifest","spec":{"appName":"sample-app","group":"sample-app","versions":[{"name":"v0alpha1","served":true,"kinds":[` + legacySettingsKind + `]}],"operator":{"url":"https://operator.example","webhooks":{"conversionPath":"/convert"}},"dryRunKinds":true}}`
	m, err := ImportAppManifests(app.PluginManifest{ID: "sample-app"}, bytes.NewReader([]byte(raw)))
	require.NoError(t, err)
	docs, err := ExportAppManifests(m)
	require.NoError(t, err)
	require.Len(t, docs, 1)
	require.NotContains(t, string(docs[0]), `"operator"`)
	require.NotContains(t, string(docs[0]), `"dryRunKinds":true`)
}
