package v1alpha2

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/apis/apps/v1alpha1"
)

// The documents in grafana/grafana#141247.
const (
	groupList = `{"apiVersion":"discovery/v1alpha2","kind":"GroupSummaryList","items":[
		{"group":"forwarded.grafana.app","plugin":"","backend":{"handler":"proxy"},"preferredVersion":"v1","versions":["v1"]},
		{"group":"routes.ext.grafana.app","plugin":"routes-app","backend":{"handler":"plugin"},"preferredVersion":"v1","versions":["v1"],"kinds":[]},
		{"group":"widgets.ext.grafana.app","plugin":"widgets-app","backend":{"handler":"plugin"},"preferredVersion":"v2","versions":["v2","v1"],
		 "routes":{"cluster":3,"namespaced":5,"kind":2},
		 "kinds":[
			{"kind":"Gadget","resource":"gadgets","clusterScoped":true,"versions":["v2"]},
			{"kind":"Widget","resource":"widgets","versions":["v2","v1"],"capabilities":{"search":{"global":true}},
			 "hooks":{"mutation":["risor"],"validation":["cel","plugin"]}}]}]}`
	pluginList = `{"apiVersion":"discovery/v1alpha2","kind":"PluginSummaryList","items":[
		{"id":"quiet-app","groups":["quiet.ext.grafana.app"],"access":{}},
		{"id":"unknown-app","groups":["unknown.ext.grafana.app"]},
		{"id":"widgets-app","title":"Widgets","version":"1.2.3","runnables":[{"target":"sync","description":"Syncs widgets"}],
		 "access":{"kinds":[{"group":"folder.grafana.app","resource":"folders","actions":["get"]}]},
		 "roles":{"declare":{"reader":{"title":"Reader","description":"Reads widgets",
			"kinds":[{"group":"widgets.ext.grafana.app","kind":"Widget","permissionSet":"viewer"}]}},"bindings":{"viewer":["reader"]}},
		 "server":true,"groups":["widgets.ext.grafana.app"]}]}`
)

// requireSameJSON checks that nothing is lost or added, with either JSON encoder: Grafana's
// router writes the lists with encoding/json.
func requireSameJSON(t *testing.T, want string, got any) {
	t.Helper()
	b, err := json.Marshal(got)
	require.NoError(t, err)
	require.JSONEq(t, want, string(b))
	b, err = jsonv1.Marshal(got)
	require.NoError(t, err)
	require.JSONEq(t, want, string(b))
}

func TestGroupSummaryList(t *testing.T) {
	var list GroupSummaryList
	require.NoError(t, json.Unmarshal([]byte(groupList), &list))
	requireSameJSON(t, groupList, list)

	forwarded, routes, widgets := list.Items[0], list.Items[1], list.Items[2]
	require.Equal(t, BackendProxy, forwarded.Backend.Handler)
	require.Nil(t, forwarded.Kinds, "not known")
	require.NotNil(t, routes.Kinds, "known to have none")
	require.Equal(t, &RouteSummary{Cluster: 3, Namespaced: 5, Kind: 2}, widgets.Routes)
	require.Contains(t, widgets.Kinds[1].Hooks.Validation, HookEnginePlugin)

	requireSameJSON(t, `{"apiVersion":"discovery/v1alpha2","kind":"GroupSummaryList","items":[]}`, NewGroupSummaryList())
}

func TestPluginSummaryList(t *testing.T) {
	var list PluginSummaryList
	require.NoError(t, json.Unmarshal([]byte(pluginList), &list))
	requireSameJSON(t, pluginList, list)

	require.Equal(t, &v1alpha1.PluginManifestAccess{}, list.Items[0].Access, "asks for nothing")
	require.Nil(t, list.Items[1].Access, "not known")

	requireSameJSON(t, `{"apiVersion":"discovery/v1alpha2","kind":"PluginSummaryList","items":[]}`, NewPluginSummaryList())
}
