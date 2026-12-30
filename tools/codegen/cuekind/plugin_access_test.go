package cuekind

import (
	"bytes"
	"strings"
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest/manifestio"
	"github.com/stretchr/testify/require"
)

var accessPlugin = `plugin: {
 id: "sample-app"
 server: false
 apis: "one.ext.grafana.app": kinds: Widget: hooks: conversions: {
  source: v1: target: v2: {engine:"noop"}
  source: v2: target: v1: {engine:"noop"}
 }
 apis: {
  "one.ext.grafana.app": kinds: Widget: versions: {
   v1: {schema: spec: title: string}
   v2: {schema: spec: title: string}
  }
  "one.ext.grafana.app": versions: {
   v1: {}
   v2: {}
  }
  "two.ext.grafana.app": {versions: v1: {}, kinds: Other: versions: v1: {schema: spec: title: string}}
  ` + settingsAPICue("sample-app") + `
 }
 roles: {
  declare: reader: {title: "Reader", description: "Read both groups", kinds: [
   {kind: "Widget", permissionSet: "viewer"},
   {kind: "Other", verbs: ["get"]}
  ]}
  bindings: viewer: ["reader"]
 }
 access: {
  kinds: [{group: "folder.grafana.app", resource: "folders", actions: ["get"]}]
  delegated: [{group: "dashboard.grafana.app", resource: "dashboards", actions: ["get"]}]
  permissions: [{action: "plugins.app:access", scope: "plugins:id:sample"}]
 }
}`

func TestPluginAccessGroupInference(t *testing.T) {
	p := pluginParser(t, accessPlugin)
	raw, err := p.PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	m, err := manifestio.Read(bytes.NewReader(raw))
	require.NoError(t, err)
	require.Equal(t, "one.ext.grafana.app", m.Roles.Declare["sample-app:reader"].Kinds[0].Group)
	require.Equal(t, "two.ext.grafana.app", m.Roles.Declare["sample-app:reader"].Kinds[1].Group)
	require.Len(t, m.Roles.Declare["sample-app:reader"].Kinds, 2, "versions do not multiply grants")
	require.Equal(t, "folder.grafana.app", m.Access.Kinds[0].Group)
	require.Equal(t, "dashboard.grafana.app", m.Access.Delegated[0].Group)
	require.Equal(t, "plugins.app:access", m.Access.Permissions[0].Action)
}

func TestPluginAccessCoversWholeGroup(t *testing.T) {
	p := pluginParser(t, strings.NewReplacer(`resource: "folders"`, `resource: ""`, `resource: "dashboards"`, `resource: ""`).Replace(accessPlugin))
	raw, err := p.PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	m, err := manifestio.Read(bytes.NewReader(raw))
	require.NoError(t, err)
	require.Equal(t, "folder.grafana.app", m.Access.Kinds[0].Group)
	require.Empty(t, m.Access.Kinds[0].Resource)
	require.Equal(t, "dashboard.grafana.app", m.Access.Delegated[0].Group)
	require.Empty(t, m.Access.Delegated[0].Resource)
}

func TestPluginAccessGenerationErrors(t *testing.T) {
	for _, tc := range []struct{ name, from, to, want string }{
		{"ambiguous", `Other`, `Widget`, "found 2 matching groups"},
		{"unknown kind", `kind: "Other", verbs`, `kind: "Unknown", verbs`, "is not declared in plugin.apis"},
		{"external group required", `group: "folder.grafana.app", `, ``, "requires group"},
		{"delegated group required", `group: "dashboard.grafana.app", `, ``, "requires group"},
		{"external resource required", `resource: "folders", `, ``, "kinds[0] requires resource"},
		{"delegated resource required", `resource: "dashboards", `, ``, "delegated[0] requires resource"},
		{"version rejected", `kind: "Widget", permissionSet`, `kind: "Widget", version: "v1", permissionSet`, "version"},
		{"both grants", `permissionSet: "viewer"`, `permissionSet: "viewer", verbs: ["get"]`, "either permissionSet or verbs"},
		{"unknown group", `kind: "Other", verbs`, `group: "missing.ext.grafana.app", kind: "Other", verbs`, `group "missing.ext.grafana.app" is not declared in plugin.apis`},
		{"missing binding", `viewer: ["reader"]`, `viewer: ["missing"]`, "cannot bind role"},
		{"empty title", `title: "Reader"`, `title: ""`, "title must not be empty"},
		{"old accessKinds", `access: {`, `access: {accessKinds: [],`, "accessKinds"},
		{"old delegatedAccessKinds", `access: {`, `access: {delegatedAccessKinds: [],`, "delegatedAccessKinds"},
		{"misplaced roles", `access: {`, `access: {roles: {},`, "roles"},
		{"additional bindings unsupported", `bindings: viewer: ["reader"]`, `bindings: {viewer: ["reader"], additional: operators: ["reader"]}`, "additional"},
		{"old bindings", `bindings: viewer:`, `roleBindings: viewer:`, "roleBindings"},
		{"unknown field", `access: {`, `access: {typo: true,`, "typo"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := pluginParser(t, strings.ReplaceAll(accessPlugin, tc.from, tc.to))
			_, _, err := p.ParsePlugin(true)
			require.ErrorContains(t, err, tc.want)
		})
	}
	t.Run("explicit ambiguous group", func(t *testing.T) {
		source := strings.ReplaceAll(accessPlugin, `Other`, `Widget`)
		source = strings.Replace(source, `{kind: "Widget", permissionSet`, `{group: "one.ext.grafana.app", kind: "Widget", permissionSet`, 1)
		source = strings.Replace(source, `{kind: "Widget", verbs`, `{group: "two.ext.grafana.app", kind: "Widget", verbs`, 1)
		_, err := pluginParser(t, source).PluginManifestJSON("plugin", true)
		require.NoError(t, err)
	})
}

func TestDefaultPluginAccessSpansGroups(t *testing.T) {
	source, _, found := strings.Cut(accessPlugin, " roles: {")
	require.True(t, found)
	source += "}"
	raw, err := pluginParser(t, source).PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	m, err := manifestio.Read(bytes.NewReader(raw))
	require.NoError(t, err)
	require.Len(t, m.Roles.Declare, 3)
	require.Len(t, m.Roles.Declare["sample-app:reader"].Kinds, 3, "one.ext Widget, two.ext Other and the Settings kind")
	require.Equal(t, []string{"sample-app:reader"}, m.Roles.Bindings.Viewer)
	require.Equal(t, []string{"sample-app:reader", "sample-app:editor"}, m.Roles.Bindings.Editor)
	require.Equal(t, []string{"sample-app:reader", "sample-app:editor", "sample-app:admin"}, m.Roles.Bindings.Admin)
	emptySource := strings.TrimSuffix(source, "}") + "roles: declare: {} }"
	raw, err = pluginParser(t, emptySource).PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	m, err = manifestio.Read(bytes.NewReader(raw))
	require.NoError(t, err)
	require.Empty(t, m.Roles.Declare, "an explicit empty map suppresses default roles")
}

func TestPluginRoleRoutesRejected(t *testing.T) {
	source := strings.Replace(accessPlugin, `title: "Reader"`, `title: "Reader", routes: [{operationId: "getHello"}]`, 1)
	p := pluginParser(t, source)
	raw, err := p.PluginManifestJSON("plugin", true)
	require.ErrorContains(t, err, "routes")
	require.Empty(t, raw)
	_, _, err = p.ParsePlugin(true)
	require.ErrorContains(t, err, "routes")
}

func TestPluginRoleNames(t *testing.T) {
	source := `plugin: {
 id: "sample-app", server: false, apis: {` + settingsAPICue("sample-app") + `}
 roles: {
  declare: {
   reader: {title: "Reader"}
   "sample-app:editor": {title: "Editor"}
   "other-app:admin": {title: "Administrator"}
  }
  bindings: {
   viewer: ["reader"]
   editor: ["sample-app:reader", "editor"]
   admin: ["reader", "sample-app:editor", "other-app:admin"]
  }
 }
}`
	raw, err := pluginParser(t, source).PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	manifest, err := manifestio.Read(bytes.NewReader(raw))
	require.NoError(t, err)
	require.Len(t, manifest.Roles.Declare, 3)
	require.Contains(t, manifest.Roles.Declare, "sample-app:reader")
	require.Contains(t, manifest.Roles.Declare, "sample-app:editor")
	require.Contains(t, manifest.Roles.Declare, "other-app:admin")
	bindings := manifest.Roles.Bindings
	require.Equal(t, []string{"sample-app:reader"}, bindings.Viewer)
	require.Equal(t, []string{"sample-app:reader", "sample-app:editor"}, bindings.Editor)
	require.Equal(t, []string{"sample-app:reader", "sample-app:editor", "other-app:admin"}, bindings.Admin)

	t.Run("collision", func(t *testing.T) {
		conflict := strings.Replace(source, `reader: {title: "Reader"}`, `reader: {title: "Reader"}, "sample-app:reader": {title: "Qualified reader"}`, 1)
		p := pluginParser(t, conflict)
		raw, err := p.PluginManifestJSON("plugin", true)
		require.ErrorContains(t, err, `both resolve to "sample-app:reader"`)
		require.Empty(t, raw)
		_, _, err = p.ParsePlugin(true)
		require.ErrorContains(t, err, `both resolve to "sample-app:reader"`)
	})
	t.Run("empty role", func(t *testing.T) {
		invalid := strings.Replace(source, `reader: {title: "Reader"}`, `"": {title: "Reader"}`, 1)
		_, err := pluginParser(t, invalid).PluginManifestJSON("plugin", true)
		require.ErrorContains(t, err, "role name must not be empty")
	})
	t.Run("short binding to default role", func(t *testing.T) {
		prefix, _, found := strings.Cut(accessPlugin, " roles: {")
		require.True(t, found)
		raw, err := pluginParser(t, prefix+`roles: bindings: viewer: ["reader"] }`).PluginManifestJSON("plugin", true)
		require.NoError(t, err)
		m, err := manifestio.Read(bytes.NewReader(raw))
		require.NoError(t, err)
		require.Equal(t, []string{"sample-app:reader"}, m.Roles.Bindings.Viewer)
	})
}

func TestPluginRolesRequireDeclaredKindsAndGroups(t *testing.T) {
	for _, tc := range []struct{ name, grant, want string }{
		{"unknown group", `group: "missing.ext.grafana.app", kind: "Widget"`, `group "missing.ext.grafana.app" is not declared in plugin.apis`},
		{"external access is not an owned group", `group: "folder.grafana.app", kind: "Folder"`, `group "folder.grafana.app" is not declared in plugin.apis`},
		{"unknown kind", `kind: "Missing"`, `kind "Missing" is not declared in plugin.apis`},
		{"unknown kind in explicit group", `group: "one.ext.grafana.app", kind: "Missing"`, `kind "Missing" is not declared in group "one.ext.grafana.app"`},
		{"kind exists only in another group", `group: "two.ext.grafana.app", kind: "Widget"`, `kind "Widget" is not declared in group "two.ext.grafana.app"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := strings.Replace(accessPlugin, `kind: "Widget", permissionSet`, tc.grant+`, permissionSet`, 1)
			p := pluginParser(t, source)
			raw, err := p.PluginManifestJSON("plugin", true)
			require.ErrorContains(t, err, `role "sample-app:reader"`)
			require.ErrorContains(t, err, tc.want)
			require.Empty(t, raw)
			apis, _, err := p.ParsePlugin(true)
			require.ErrorContains(t, err, tc.want)
			require.Nil(t, apis)
		})
	}
}

func TestDefaultRoleBindings(t *testing.T) {
	for _, tc := range []struct {
		name, declared, bindings string
		viewer, editor, admin    []string
	}{
		{name: "conventional roles", declared: `reader:{title:"Reader"}, editor:{title:"Editor"}, admin:{title:"Admin"}`, viewer: []string{"sample-app:reader"}, editor: []string{"sample-app:reader", "sample-app:editor"}, admin: []string{"sample-app:reader", "sample-app:editor", "sample-app:admin"}},
		{name: "qualified roles", declared: `"sample-app:reader":{title:"Reader"}, "sample-app:editor":{title:"Editor"}, "sample-app:admin":{title:"Admin"}`, viewer: []string{"sample-app:reader"}, editor: []string{"sample-app:reader", "sample-app:editor"}, admin: []string{"sample-app:reader", "sample-app:editor", "sample-app:admin"}},
		{name: "only declared roles", declared: `reader:{title:"Reader"}`, viewer: []string{"sample-app:reader"}, editor: []string{"sample-app:reader"}, admin: []string{"sample-app:reader"}},
		{name: "explicit empty", declared: `reader:{title:"Reader"}`, bindings: `bindings:{}`},
		{name: "explicit override", declared: `reader:{title:"Reader"}, editor:{title:"Editor"}`, bindings: `bindings:{admin:["editor"]}`, admin: []string{"sample-app:editor"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := `plugin:{id:"sample-app",server:false,apis:{` + settingsAPICue("sample-app") + `},roles:{declare:{` + tc.declared + `},` + tc.bindings + `}}`
			raw, err := pluginParser(t, source).PluginManifestJSON("plugin", true)
			require.NoError(t, err)
			m, err := manifestio.Read(bytes.NewReader(raw))
			require.NoError(t, err)
			require.NotNil(t, m.Roles.Bindings)
			require.Equal(t, append([]string{}, tc.viewer...), m.Roles.Bindings.Viewer)
			require.Equal(t, append([]string{}, tc.editor...), m.Roles.Bindings.Editor)
			require.Equal(t, append([]string{}, tc.admin...), m.Roles.Bindings.Admin)
		})
	}
}
