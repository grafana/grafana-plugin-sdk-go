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
