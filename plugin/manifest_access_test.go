package plugin

import (
	"bytes"
	"strings"
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/stretchr/testify/require"
)

func TestPluginAccessRoundTrip(t *testing.T) {
	m := app.PluginManifest{ID: "sample-app", Roles: app.PluginRoles{
		Declare:  map[string]app.Role{"reader": {Title: "Reader", Description: "Read widgets", Kinds: []app.RoleKind{{Group: "sample-app", Kind: "Widget", PermissionSet: new("viewer")}}}},
		Bindings: &app.ManifestRoleBindings{Viewer: []string{"reader"}},
	}, Access: app.PluginAccess{
		Kinds:       []app.KindPermission{{Group: "folder.grafana.app", Resource: "folders", Actions: []app.KindPermissionAction{"get"}}},
		Permissions: []app.Permission{{Action: "read", Scope: "all"}},
	}, APIs: []app.GroupDefinition{{Group: "sample-app", Kinds: map[string]app.KindDefinition{"Widget": {Plural: "Widgets", Resource: "widgets", Namespaced: true}, "Settings": {Resource: "app", Plural: "Settings", Namespaced: true}}, Versions: []app.ManifestVersion{{Name: "v1", Kinds: map[string]app.ManifestVersionKind{"Settings": settingsKind(), "Widget": {}}}}}}}
	var out bytes.Buffer
	require.NoError(t, WritePluginManifest(m, &out))
	loaded, err := ReadPluginManifest(bytes.NewReader(out.Bytes()))
	require.NoError(t, err)
	require.Equal(t, m.Access, loaded.Access)
	require.Equal(t, m.Roles, loaded.Roles)
	for _, tc := range []struct{ name, from, to, want string }{
		{"missing group", `"group": "sample-app",`, ``, "missing group"},
		{"version rejected", `"kind": "Widget",`, `"kind": "Widget", "version":"v1",`, "version"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			idx := strings.LastIndex(out.String(), tc.from)
			require.NotEqual(t, -1, idx)
			raw := out.String()[:idx] + strings.Replace(out.String()[idx:], tc.from, tc.to, 1)
			require.NotEqual(t, out.String(), raw)
			_, err := ReadPluginManifest(strings.NewReader(raw))
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestGroupAccessMustBePromoted(t *testing.T) {
	for _, field := range []string{"roles", "roleBindings", "extraPermissions"} {
		raw := `{"apiVersion":"app.grafana.app/v1alpha1","kind":"PluginManifest","spec":{"id":"sample-app","server":false,"apis":[{"apiVersion":"app.grafana.app/v1alpha1","kind":"GroupDefinition","spec":{"appName":"sample-app","group":"sample-app","versions":[],"` + field + `":{}}}]}}`
		_, err := ReadPluginManifest(strings.NewReader(raw))
		require.ErrorContains(t, err, "move GroupDefinition."+field)
	}
}

func TestManifestRejectsOldPolicyFields(t *testing.T) {
	for _, tc := range []struct{ field, policy string }{
		{"accessKinds", `"access":{"accessKinds":[]}`},
		{"delegatedAccessKinds", `"access":{"delegatedAccessKinds":[]}`},
		{"roles", `"access":{"roles":{}}`},
		{"roleBindings", `"access":{"roleBindings":{}}`},
		{"roleBindings", `"roles":{"roleBindings":{}}`},
		{"additional", `"roles":{"bindings":{"additional":{"operators":["sample-app:reader"]}}}`},
		{"routes", `"roles":{"declare":{"reader":{"title":"Reader","routes":[{"group":"sample-app","name":"getHello"}]}}}`},
		{"reader", `"roles":{"reader":{"title":"Reader"}}`},
	} {
		t.Run(tc.field+tc.policy, func(t *testing.T) {
			raw := `{"apiVersion":"app.grafana.app/v1alpha1","kind":"PluginManifest","spec":{"id":"sample-app","server":false,"apis":[],` + tc.policy + `}}`
			m, err := ReadPluginManifest(strings.NewReader(raw))
			require.ErrorContains(t, err, tc.field)
			require.Equal(t, app.PluginManifest{}, m)
		})
	}
}

func TestManifestRejectsOperatorMetadata(t *testing.T) {
	for _, field := range []string{"operator", "operatorURL", "dryRunKinds"} {
		t.Run(field, func(t *testing.T) {
			raw := `{"apiVersion":"app.grafana.app/v1alpha1","kind":"PluginManifest","spec":{"id":"sample-app","server":false,"apis":[{"apiVersion":"app.grafana.app/v1alpha1","kind":"GroupDefinition","spec":{"appName":"sample-app","group":"sample-app","versions":[],"` + field + `":null}}]}}`
			m, err := ReadPluginManifest(strings.NewReader(raw))
			require.ErrorContains(t, err, "GroupDefinition."+field+" is not supported")
			require.Equal(t, app.PluginManifest{}, m)
		})
	}
}
