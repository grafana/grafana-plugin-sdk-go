package plugin

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const mixedKindRoutes = `{"apiVersion":"app.grafana.app/v1alpha1","kind":"PluginManifest","spec":{"id":"sample-app","server":true,"apis":[{"apiVersion":"app.grafana.app/v1alpha1","kind":"GroupDefinition","spec":{"group":"sample-app","versions":[{"name":"v1","served":true,"kinds":[` + settingsKindJSON + `,{"kind":"Widget","plural":"Widgets","resource":"widgets","namespaced":true,"routes":{"/preview":{"get":{"operationId":"preview"}}}}],"openapi":{"paths":{"/hello":{"get":{"operationId":"hello"}}}}}]}}]}}`

func TestNativeKindAndVersionRoutes(t *testing.T) {
	for _, partial := range []bool{false, true} {
		var opts []ManifestLoadOption
		if partial {
			opts = append(opts, WithPartialRoutes(func(p ManifestRouteProblem) { t.Errorf("unexpected omission: %v", p) }))
		}
		m, err := ReadPluginManifest(strings.NewReader(mixedKindRoutes), opts...)
		require.NoError(t, err)
		paths := m.APIs[0].Versions[0].OpenAPI.Paths
		require.Len(t, paths, 2)
		require.Equal(t, "hello", paths["/hello"].Get.OperationId)
		require.Equal(t, "preview", paths["/namespaces/{namespace}/widgets/{name}/preview"].Get.OperationId)
	}
}

func TestNativeExplicitPathOverridesKindRoute(t *testing.T) {
	raw := strings.Replace(mixedKindRoutes, `"/hello"`, `"/namespaces/{namespace}/widgets/{name}/preview"`, 1)
	for _, partial := range []bool{false, true} {
		var opts []ManifestLoadOption
		if partial {
			opts = append(opts, WithPartialRoutes(func(p ManifestRouteProblem) { t.Errorf("unexpected omission: %v", p) }))
		}
		m, err := ReadPluginManifest(strings.NewReader(raw), opts...)
		require.NoError(t, err)
		paths := m.APIs[0].Versions[0].OpenAPI.Paths
		require.Len(t, paths, 1)
		require.Equal(t, "hello", paths["/namespaces/{namespace}/widgets/{name}/preview"].Get.OperationId)
	}
}

func TestPartialRoutesOmitOnlyAffectedRoleGrants(t *testing.T) {
	for _, broken := range []string{`123`, `{"x-grafana-declared-authz-resource":"widgets","x-grafana-declared-authz-verb":"bogus"}`} {
		raw := strings.Replace(mixedKindRoutes, `"get":{"operationId":"preview"}`, `"get":`+broken, 1)
		raw = strings.Replace(raw, `"server":true`, `"server":true,"roles":{"declare":{"reader":{"title":"Reader","kinds":[{"group":"sample-app","kind":"Widget","verbs":["get"]},{"group":"sample-app","kind":"Widget/preview","verbs":["get"]}]}},"bindings":{"viewer":["reader"]}}`, 1)
		_, err := ReadPluginManifest(strings.NewReader(raw))
		require.Error(t, err)
		var problems []ManifestRouteProblem
		m, err := ReadPluginManifest(strings.NewReader(raw), WithPartialRoutes(func(p ManifestRouteProblem) { problems = append(problems, p) }))
		require.NoError(t, err)
		require.NoError(t, m.Validate())
		require.Contains(t, m.APIs[0].Versions[0].OpenAPI.Paths, "/hello")
		require.Len(t, m.Roles.Declare["reader"].Kinds, 1)
		require.Equal(t, "Widget", m.Roles.Declare["reader"].Kinds[0].Kind)
		require.Equal(t, []string{"reader"}, m.Roles.Bindings.Viewer)
		require.Contains(t, problems[len(problems)-1].Reason, `omitted role "reader" grant`)
		invalid := strings.Replace(raw, `"Widget/preview"`, `"Widget/missing"`, 1)
		_, err = ReadPluginManifest(strings.NewReader(invalid), WithPartialRoutes(func(ManifestRouteProblem) {}))
		require.ErrorContains(t, err, "not a custom route")
	}
}

func TestPartialRolesKeepGrantServedByAnotherVersion(t *testing.T) {
	raw := strings.Replace(mixedKindRoutes, `"server":true`, `"server":true,"roles":{"declare":{"reader":{"title":"Reader","kinds":[{"group":"sample-app","kind":"Widget/preview","verbs":["get"]}]}}}`, 1)
	// A valid v2 route still supplies the subresource after the v1 route is omitted.
	raw = strings.Replace(raw, `"versions":[`, `"versions":[{"name":"v2","served":true,"kinds":[{"kind":"Widget","plural":"Widgets","resource":"widgets","namespaced":true,"routes":{"/preview":{"get":{}}}}]},`, 1)
	raw = strings.Replace(raw, `"get":{"operationId":"preview"}`, `"get":123`, 1)
	m, err := ReadPluginManifest(strings.NewReader(raw), WithPartialRoutes(func(ManifestRouteProblem) {}))
	require.NoError(t, err)
	require.Len(t, m.Roles.Declare["reader"].Kinds, 1)
}

func TestPartialRolesAuthzTarget(t *testing.T) {
	for _, verb := range []string{"get", "bogus"} {
		raw := strings.Replace(mixedKindRoutes, `"server":true`, `"server":true,"roles":{"declare":{"reader":{"title":"Reader","kinds":[{"group":"sample-app","kind":"Widget/render","verbs":["get"]}]}}}`, 1)
		raw = strings.Replace(raw, `"get":{"operationId":"preview"}`, `"get":{"x-grafana-declared-authz-resource":"widgets","x-grafana-declared-authz-subresource":"render","x-grafana-declared-authz-verb":"`+verb+`"}`, 1)
		m, err := ReadPluginManifest(strings.NewReader(raw), WithPartialRoutes(func(ManifestRouteProblem) {}))
		require.NoError(t, err)
		if verb == "get" {
			require.Len(t, m.Roles.Declare["reader"].Kinds, 1)
		} else {
			require.Empty(t, m.Roles.Declare["reader"].Kinds)
		}
	}
}

func TestPartialExplicitPathDoesNotFallBackToKindRoute(t *testing.T) {
	raw := strings.Replace(mixedKindRoutes, `"/hello"`, `"/namespaces/{namespace}/widgets/{name}/preview"`, 1)
	raw = strings.Replace(raw, `"get":{"operationId":"hello"}`, `"get":123`, 1)
	var problems []ManifestRouteProblem
	m, err := ReadPluginManifest(strings.NewReader(raw), WithPartialRoutes(func(p ManifestRouteProblem) { problems = append(problems, p) }))
	require.NoError(t, err)
	require.NotEmpty(t, problems)
	require.Empty(t, m.APIs[0].Versions[0].OpenAPI.Paths)
}
