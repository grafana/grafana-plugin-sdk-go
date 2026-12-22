package manifest

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest/manifestio"
)

func TestUpdateValidatesUnchangedFile(t *testing.T) {
	for name, invalidManifest := range map[string]bool{"legacy mismatch": false, "invalid manifest": true} {
		t.Run(name, func(t *testing.T) {
			dir := setupPlugin(t)
			require.NoError(t, Ensure(dir))
			require.NoError(t, Update(dir))
			_, original := readManifest(t, dir)
			if invalidManifest {
				original = bytes.Replace(original, []byte(`"server": true`), []byte(`"server": null`), 1)
				var doc any
				require.NoError(t, json.Unmarshal(original, &doc))
				var err error
				original, err = json.Marshal(doc, json.Deterministic(true), jsontext.WithIndent("  "))
				require.NoError(t, err)
				original = append(original, '\n')
			} else {
				// Only plugin.json changed; the modern manifest must still be checked.
				require.NoError(t, os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"id":"different-app","type":"app"}`), 0600))
			}
			path := filepath.Join(dir, "plugin.api.json")
			require.NoError(t, os.WriteFile(path, original, 0600))
			require.Error(t, Update(dir))
			after, err := os.ReadFile(path) // #nosec G304 -- fixed fixture path inside t.TempDir.
			require.NoError(t, err)
			require.Equal(t, original, after)
		})
	}
}

func appManifest(group, version string) []byte {
	return []byte(`{"apiVersion":"apps.grafana.app/v1alpha2","kind":"AppManifest","spec":{"appName":"extra","group":"` + group + `","versions":[{"name":"` + version + `","served":true,"kinds":[]}]}}`)
}

func readManifest(t *testing.T, dir string) (sdkmanifest.PluginManifest, []byte) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "plugin.api.json")) // #nosec G304 -- path is inside t.TempDir.
	require.NoError(t, err)
	m, err := manifestio.Read(bytes.NewReader(raw))
	require.NoError(t, err)
	return m, raw
}

func groupVersions(m sdkmanifest.PluginManifest) map[string]string {
	out := map[string]string{}
	for _, api := range m.APIs {
		out[api.Group] = api.Versions[0].Name
	}
	return out
}

func TestUpdateCreatesMissingFile(t *testing.T) {
	dir := setupPlugin(t)
	extra := filepath.Join(dir, "app-sdk-manifest.json")
	require.NoError(t, os.WriteFile(extra, appManifest("extra.ext.grafana.app", "v1"), 0600))
	require.NoError(t, Update(dir, extra))
	m, raw := readManifest(t, dir)
	require.Equal(t, map[string]string{"example-app": "v0alpha1", "extra.ext.grafana.app": "v1"}, groupVersions(m))
	require.Contains(t, string(raw), "9007199254740993")
}

func TestUpdateWritesAPIVersionAndKindFirst(t *testing.T) {
	dir := setupPlugin(t)
	require.NoError(t, Ensure(dir))
	_, raw := readManifest(t, dir)
	raw = bytes.Replace(raw, []byte("{"), []byte(`{"metadata":{"name":"example-app"},`), 1)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "plugin.api.json"), raw, 0600))

	require.NoError(t, Update(dir))
	_, updated := readManifest(t, dir)
	require.True(t, bytes.HasPrefix(updated, []byte(`{
  "apiVersion": "apps.grafana.app/v1alpha1",
  "kind": "PluginManifest",`)), string(updated))
	require.Contains(t, string(updated), `"name": "example-app"`)
}

func TestUpdateReplacesTheSameGroupAndKeepsTheRest(t *testing.T) {
	dir := setupPlugin(t)
	extra := filepath.Join(dir, "app-sdk-manifest.json")
	require.NoError(t, os.WriteFile(extra, appManifest("extra.ext.grafana.app", "v1"), 0600))
	require.NoError(t, Ensure(dir, extra))
	path := filepath.Join(dir, "plugin.api.json")
	// Declarations that only the file has, such as a runnable, are kept.
	raw, err := os.ReadFile(path) // #nosec G304 -- path is inside t.TempDir.
	require.NoError(t, err)
	raw = bytes.Replace(raw, []byte(`"server": true`), []byte(`"server": true, "runnable": [{"target": "sync", "description": "Sync"}]`), 1)
	require.NoError(t, os.WriteFile(path, raw, 0600)) // #nosec G703 -- rewrite only the fixture inside t.TempDir.

	other := filepath.Join(dir, "other-manifest.json")
	require.NoError(t, os.WriteFile(extra, appManifest("extra.ext.grafana.app", "v2"), 0600))
	require.NoError(t, os.WriteFile(other, appManifest("other.ext.grafana.app", "v1"), 0600))
	require.NoError(t, Update(dir, extra, other))

	m, updated := readManifest(t, dir)
	require.Equal(t, map[string]string{"example-app": "v0alpha1", "extra.ext.grafana.app": "v2", "other.ext.grafana.app": "v1"}, groupVersions(m))
	require.Equal(t, []sdkmanifest.Runnable{{Target: "sync", Description: "Sync"}}, m.Runnables)
	require.Contains(t, string(updated), "9007199254740993")
	require.NotContains(t, string(updated), `"kind": "AppManifest"`)
	require.NotContains(t, string(updated), `"kind": "GroupDefinition"`)

	// Nothing changed: the file is not rewritten.
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.NoError(t, Update(dir, extra, other))
	after, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, info.ModTime(), after.ModTime())
}

func TestUpdateRejectsAndKeepsTheFile(t *testing.T) {
	for name, api := range map[string][]byte{
		"a group the plugin does not own": appManifest("extra.grafana.app", "v1"),
		"YAML":                            []byte("kind: AppManifest\nspec:\n  group: extra.ext.grafana.app\n"),
		"not an AppManifest":              []byte(`{"kind":"PluginManifest","spec":{}}`),
	} {
		t.Run(name, func(t *testing.T) {
			dir := setupPlugin(t)
			require.NoError(t, Ensure(dir))
			_, original := readManifest(t, dir)
			extra := filepath.Join(dir, "app-sdk-manifest.json")
			require.NoError(t, os.WriteFile(extra, api, 0600))
			require.Error(t, Update(dir, extra))
			_, after := readManifest(t, dir)
			require.Equal(t, original, after)
			matches, err := filepath.Glob(filepath.Join(dir, ".plugin-api-*"))
			require.NoError(t, err)
			require.Empty(t, matches)
		})
	}
}

func TestUpdatePromotesLegacyAccess(t *testing.T) {
	dir := setupPlugin(t)
	require.NoError(t, Ensure(dir))
	extra := filepath.Join(dir, "app-sdk-manifest.json")
	raw := bytes.Replace(appManifest("extra.ext.grafana.app", "v1"), []byte(`"versions":`), []byte(`"roles":{"extra:reader":{"title":"Reader","description":"Read"}},"roleBindings":{"viewer":["extra:reader"]},"extraPermissions":{"accessKinds":[{"group":"folder.grafana.app","resource":"folders","actions":["get"]}]},"versions":`), 1)
	require.NoError(t, os.WriteFile(extra, raw, 0600))
	require.NoError(t, Update(dir, extra))
	m, _ := readManifest(t, dir)
	require.Equal(t, []sdkmanifest.KindPermission{{Group: "folder.grafana.app", Resource: "folders", Actions: []sdkmanifest.KindPermissionAction{"get"}}}, m.Access.Kinds)
	require.Contains(t, m.Roles.Declare, "extra:reader")
	require.Equal(t, []string{"extra:reader"}, m.Roles.Bindings.Viewer)
	require.NoError(t, Update(dir, extra))
	again, _ := readManifest(t, dir)
	require.Equal(t, m.Access, again.Access, "repeat updates deduplicate grants")
	require.Equal(t, m.Roles, again.Roles)
}

func TestUpdateRejectsOldAccessNamesWithoutRewriting(t *testing.T) {
	dir := setupPlugin(t)
	require.NoError(t, Ensure(dir))
	_, raw := readManifest(t, dir)
	raw = bytes.Replace(raw, []byte(`"server": true`), []byte(`"server": true, "access": {"accessKinds": []}`), 1)
	path := filepath.Join(dir, "plugin.api.json")
	require.NoError(t, os.WriteFile(path, raw, 0600))
	extra := filepath.Join(dir, "app-sdk-manifest.json")
	require.NoError(t, os.WriteFile(extra, appManifest("extra.ext.grafana.app", "v1"), 0600))
	require.ErrorContains(t, Update(dir, extra), "accessKinds")
	after, err := os.ReadFile(path) // #nosec G304 -- fixed fixture path inside t.TempDir.
	require.NoError(t, err)
	require.Equal(t, raw, after)
}

func legacyWithPolicy(action string) []byte {
	raw := bytes.Replace(appManifest("extra.ext.grafana.app", "v1"), []byte(`"kinds":[]`), []byte(`"kinds":[{"kind":"Widget","plural":"Widgets","scope":"Namespaced"}]`), 1)
	if action == "" {
		return raw
	}
	policy := `"roles":{"reader":{"title":"Reader","description":"Read","kinds":[{"kind":"Widget","verbs":["` + action + `"]}]}},"roleBindings":{"viewer":["reader"]},"extraPermissions":{"accessKinds":[{"group":"folder.grafana.app","resource":"folders","actions":["` + action + `"]}],"delegatedAccessKinds":[{"group":"other.ext.grafana.app","resource":"widgets","actions":["` + action + `"]}]},"versions":`
	return bytes.Replace(raw, []byte(`"versions":`), []byte(policy), 1)
}

func TestUpdateReplacesGroupRolesAndUnionsRootAccess(t *testing.T) {
	dir := setupPlugin(t)
	file := filepath.Join(dir, "app-sdk-manifest.json")
	require.NoError(t, os.WriteFile(file, legacyWithPolicy("get"), 0600))
	require.NoError(t, Ensure(dir, file))
	require.NoError(t, os.WriteFile(file, legacyWithPolicy("list"), 0600))
	require.NoError(t, Update(dir, file))
	m, _ := readManifest(t, dir)
	require.Equal(t, []sdkmanifest.RoleKind{{Group: "extra.ext.grafana.app", Kind: "Widget", Verbs: []string{"list"}}}, m.Roles.Declare["reader"].Kinds)
	require.Len(t, m.Access.Kinds, 2)
	require.Len(t, m.Access.Delegated, 2)
	require.Equal(t, []sdkmanifest.KindPermissionAction{"get"}, m.Access.Kinds[0].Actions)
	require.Equal(t, []sdkmanifest.KindPermissionAction{"list"}, m.Access.Kinds[1].Actions)
	access := m.Access.DeepCopy()
	require.NoError(t, os.WriteFile(file, legacyWithPolicy(""), 0600))
	require.NoError(t, Update(dir, file))
	m, _ = readManifest(t, dir)
	require.Equal(t, access, m.Access, "root access is shared by the whole process")
	require.NotContains(t, m.Roles.Declare, "reader")
	require.Empty(t, m.Roles.Bindings.Viewer)
	require.NoError(t, Update(dir, file))
}
