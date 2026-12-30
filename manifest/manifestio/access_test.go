package manifestio

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/stretchr/testify/require"
)

func TestPluginAccessRoundTrip(t *testing.T) {
	m := manifest.PluginManifest{ID: "sample-app", Roles: manifest.PluginRoles{
		Declare:  map[string]manifest.Role{"reader": {Title: "Reader", Description: "Read widgets", Kinds: []manifest.RoleKind{{Group: "sample-app", Kind: "Widget", PermissionSet: new("viewer")}}}},
		Bindings: &manifest.RoleBindings{Viewer: []string{"reader"}},
	}, Access: manifest.PluginAccess{
		Kinds:       []manifest.KindPermission{{Group: "folder.grafana.app", Resource: "folders", Actions: []manifest.KindPermissionAction{"get"}}},
		Delegated:   []manifest.KindPermission{{Group: "dashboard.grafana.app", Actions: []manifest.KindPermissionAction{"get"}}},
		Permissions: []manifest.Permission{{Action: "read", Scope: "all"}},
	}, APIs: []manifest.GroupDefinition{{Group: "sample-app", Kinds: map[string]manifest.KindDefinition{"Widget": {Versions: map[string]manifest.VersionedKindDefinition{"v1": {}}, Resource: "widgets"}, "Settings": {Versions: map[string]manifest.VersionedKindDefinition{"v1": settingsKind()}, Resource: "app"}}, Versions: []manifest.VersionDefinition{{Name: "v1"}}}}}
	var out bytes.Buffer
	require.NoError(t, Write(&out, m))
	loaded, err := Read(bytes.NewReader(out.Bytes()))
	require.NoError(t, err)
	require.Equal(t, m.Access, loaded.Access)
	require.Equal(t, m.Roles, loaded.Roles)
	// The grant and the API have the same group. Only edit the role.
	before, roles, found := strings.Cut(out.String(), `"roles":`)
	require.True(t, found)
	for _, tc := range []struct{ name, from, to, want string }{
		{"missing group", `"group": "sample-app",`, ``, "missing group"},
		{"version rejected", `"kind": "Widget",`, `"kind": "Widget", "version":"v1",`, "version"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := before + `"roles":` + strings.Replace(roles, tc.from, tc.to, 1)
			require.NotEqual(t, out.String(), raw)
			_, err := Read(strings.NewReader(raw))
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestAccessResourceIsExplicit(t *testing.T) {
	for _, list := range []string{"kinds", "delegated"} {
		for _, tc := range []struct {
			name, resource string
			wantErr        bool
		}{
			{"empty", `"resource":"",`, false},
			{"missing", ``, true},
			{"null", `"resource":null,`, true},
		} {
			t.Run(list+" "+tc.name, func(t *testing.T) {
				raw := `{"apiVersion":"apps.grafana.app/v1alpha1","kind":"PluginManifest","spec":{"id":"sample-app","server":false,"apis":[{"group":"sample-app","versions":[{"name":"v1"}],"kinds":{` + settingsKindJSON + `}}],"access":{"` + list + `":[{"group":"folder.grafana.app",` + tc.resource + `"actions":["get"]}]}}}`
				_, err := Read(strings.NewReader(raw))
				if !tc.wantErr {
					require.NoError(t, err)
					return
				}
				require.ErrorContains(t, err, "spec.access."+list+"[0] requires resource")
			})
		}
	}
}

func TestGroupAccessMustBePromoted(t *testing.T) {
	for _, field := range []string{"roles", "roleBindings", "extraPermissions"} {
		raw := `{"apiVersion":"apps.grafana.app/v1alpha1","kind":"PluginManifest","spec":{"id":"sample-app","server":false,"apis":[{"group":"sample-app","versions":[],"` + field + `":{}}]}}`
		_, err := Read(strings.NewReader(raw))
		require.ErrorContains(t, err, field)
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
			raw := `{"apiVersion":"apps.grafana.app/v1alpha1","kind":"PluginManifest","spec":{"id":"sample-app","server":false,"apis":[],` + tc.policy + `}}`
			m, err := Read(strings.NewReader(raw))
			require.ErrorContains(t, err, tc.field)
			require.Equal(t, manifest.PluginManifest{}, m)
		})
	}
}

func TestManifestRejectsOperatorMetadata(t *testing.T) {
	for _, field := range []string{"operator", "operatorURL", "dryRunKinds"} {
		t.Run(field, func(t *testing.T) {
			raw := `{"apiVersion":"apps.grafana.app/v1alpha1","kind":"PluginManifest","spec":{"id":"sample-app","server":false,"apis":[{"group":"sample-app","versions":[],"` + field + `":null}]}}`
			m, err := Read(strings.NewReader(raw))
			require.ErrorContains(t, err, field)
			require.Equal(t, manifest.PluginManifest{}, m)
		})
	}
}

func TestWritePluginManifestKindDefaults(t *testing.T) {
	m := manifest.PluginManifest{ID: "sample-app", APIs: []manifest.GroupDefinition{{
		Group: "sample-app", PreferredVersion: "v1",
		Versions: []manifest.VersionDefinition{{Name: "v0", Rewrite: "v1"}, {Name: "v1", Served: true}},
		Kinds: map[string]manifest.KindDefinition{
			"Settings": {Resource: "app", Versions: map[string]manifest.VersionedKindDefinition{"v1": settingsKind()}},
			"Widget": {Resource: "widgets", FixedNames: []string{"current"}, Versions: map[string]manifest.VersionedKindDefinition{"v1": {}},
				Capabilities: manifest.KindCapabilities{Storage: &manifest.Storage{ListKeys: new(false)}}},
		},
	}}}
	var out bytes.Buffer
	require.NoError(t, Write(&out, m))
	var doc struct {
		Spec struct {
			APIs []struct {
				Versions []jsontext.Value                     `json:"versions"`
				Kinds    map[string]map[string]jsontext.Value `json:"kinds"`
			} `json:"apis"`
		} `json:"spec"`
	}
	require.NoError(t, json.Unmarshal(out.Bytes(), &doc))
	api := doc.Spec.APIs[0]
	require.JSONEq(t, `{"name":"v0","rewrite":"v1"}`, string(api.Versions[0]))
	require.NotContains(t, api.Kinds["Settings"], "capabilities")
	require.NotContains(t, api.Kinds["Widget"], "hooks")
	require.JSONEq(t, `{"storage":{"listKeys":false}}`, string(api.Kinds["Widget"]["capabilities"]))
	loaded, err := Read(&out)
	require.NoError(t, err)
	widget := loaded.APIs[0].Kinds["Widget"]
	require.True(t, widget.HasFixedName("current"))
	require.False(t, widget.Capabilities.HasListKeysEndpoint())
}
