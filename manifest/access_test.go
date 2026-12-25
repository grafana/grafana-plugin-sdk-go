package manifest

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMergeAccess(t *testing.T) {
	a := PluginAccess{Kinds: []KindPermission{{Group: "folder.grafana.app", Resource: "folders", Actions: []KindPermissionAction{"get"}}}, Permissions: []Permission{{Action: "read", Scope: "all"}}}
	out := MergeAccess(a, a)
	require.Equal(t, a, out)
	out.Kinds[0].Actions[0] = "list"
	out.Permissions[0].Scope = "changed"
	require.Equal(t, KindPermissionAction("get"), a.Kinds[0].Actions[0])
	require.Equal(t, "all", a.Permissions[0].Scope)
	require.NoError(t, a.Validate())
}

func TestValidateAccess(t *testing.T) {
	for _, tc := range []struct {
		name    string
		grant   KindPermission
		wantErr string
	}{
		{"resource", KindPermission{Group: "folder.grafana.app", Resource: "folders", Actions: []KindPermissionAction{"get"}}, ""},
		{"every resource", KindPermission{Group: "folder.grafana.app", Actions: []KindPermissionAction{"get"}}, ""},
		{"blank resource", KindPermission{Group: "folder.grafana.app", Resource: " ", Actions: []KindPermissionAction{"get"}}, "resource must be empty or a resource name"},
		{"no group", KindPermission{Resource: "folders", Actions: []KindPermissionAction{"get"}}, "access kind requires group"},
		{"empty action", KindPermission{Group: "folder.grafana.app", Actions: []KindPermissionAction{""}}, "action must not be empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, access := range []PluginAccess{{Kinds: []KindPermission{tc.grant}}, {Delegated: []KindPermission{tc.grant}}} {
				err := access.Validate()
				if tc.wantErr == "" {
					require.NoError(t, err)
				} else {
					require.ErrorContains(t, err, tc.wantErr)
				}
			}
		})
	}
}

func TestTokenPermission(t *testing.T) {
	require.Equal(t, "folder.grafana.app/folders:get", KindPermission{Group: "folder.grafana.app", Resource: "folders"}.TokenPermission("get"))
	require.Equal(t, "folder.grafana.app:get", KindPermission{Group: "folder.grafana.app"}.TokenPermission("get"))
}
