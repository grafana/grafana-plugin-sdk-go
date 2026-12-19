package main

import (
	"bytes"
	"go/format"
	"strings"
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/stretchr/testify/require"
)

func TestPluginAccessGoPreservesBindingsAndValues(t *testing.T) {
	roles := app.PluginRoles{
		Declare: map[string]app.Role{
			"z": {Title: "app.Role", Kinds: []app.RoleKind{{Group: "one.ext.grafana.app", Kind: "Widget", PermissionSet: new("viewer")}}},
			"a": {Description: "app.route"},
		},
		Bindings: &app.ManifestRoleBindings{Admin: []string{"a", "z"}},
	}
	access := app.PluginAccess{
		Kinds:       []app.KindPermission{{Group: "folder.grafana.app", Resource: "folders", Actions: []app.KindPermissionAction{"get"}}},
		Permissions: []app.Permission{{Action: "plugins.app:access", Scope: "plugins:id:app.example"}},
	}
	var out bytes.Buffer
	out.WriteString("package example\n var manifest = sdkapp.PluginManifest{\n")
	writePluginPolicy(&out, access, roles)
	out.WriteString("}\n")
	formatted, err := format.Source(out.Bytes())
	require.NoError(t, err)
	source := string(formatted)
	require.Contains(t, source, `Title: "app.Role"`)
	require.Contains(t, source, `Description: "app.route"`)
	require.Contains(t, source, `Admin: []string{"a", "z"}`)
	require.Contains(t, source, `PermissionSet: new("viewer")`)
	require.Less(t, strings.Index(source, `"a":`), strings.Index(source, `"z":`))
	var again bytes.Buffer
	again.WriteString("package example\n var manifest = sdkapp.PluginManifest{\n")
	writePluginPolicy(&again, access, roles)
	again.WriteString("}\n")
	require.Equal(t, out.String(), again.String())
}
