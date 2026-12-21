package plugin

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/apis/app/v1alpha1"
)

const mixedKindRoutes = `{"apiVersion":"app.grafana.app/v1alpha1","kind":"PluginManifest","spec":{"id":"sample-app","server":true,"apis":[{"group":"sample-app","versions":[{"name":"v1","served":true,"openapi":{"paths":{"/hello":{"get":{"operationId":"hello"}}}}}],"kinds":{` + settingsKindJSON + `,"Widget":{"plural":"Widgets","resource":"widgets","versions":{"v1":{"schemas":{},"routes":{"/preview":{"get":{"operationId":"preview"}}}}}}}}]}}`

func TestNativeKindAndVersionRoutes(t *testing.T) {
	for _, partial := range []bool{false, true} {
		var opts []ManifestLoadOption
		if partial {
			opts = append(opts, WithPartialRoutes(func(p ManifestRouteProblem) { t.Errorf("unexpected omission: %v", p) }))
		}
		m, err := ReadPluginManifest(strings.NewReader(mixedKindRoutes), opts...)
		require.NoError(t, err)
		paths := m.APIs[0].Versions[0].OpenAPI.Paths
		require.Len(t, paths, 1)
		require.Equal(t, "hello", paths["/hello"].Get.OperationId)
		require.Equal(t, "preview", m.APIs[0].Kinds["Widget"].Versions["v1"].Routes["/preview"].Get.OperationId)
		response, err := v1alpha1.NewKindDefinition(m, "sample-app", "Widget")
		require.NoError(t, err)
		require.Contains(t, response.Spec.Versions["v1"].Routes, "/preview")
		var out bytes.Buffer
		require.NoError(t, WritePluginManifest(m, &out))
		require.NotContains(t, out.String(), "/widgets/{name}/preview")
		require.Contains(t, out.String(), `"/preview"`)
	}
}

func TestConflictingRouteOwners(t *testing.T) {
	for _, partial := range []bool{false, true} {
		var opts []ManifestLoadOption
		if partial {
			opts = append(opts, WithPartialRoutes(func(p ManifestRouteProblem) { t.Errorf("unexpected omission: %v", p) }))
		}
		for _, path := range []string{"/namespaces/{namespace}/widgets/{name}/preview", "namespaces/{namespace}/widgets/{name}/preview"} {
			raw := strings.Replace(mixedKindRoutes, "/hello", path, 1)
			_, err := ReadPluginManifest(strings.NewReader(raw), opts...)
			require.ErrorContains(t, err, "conflicting route declarations")
		}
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
	raw = strings.Replace(raw, `"versions":[`, `"versions":[{"name":"v2","served":true},`, 1)
	raw = strings.Replace(raw, `"v1":{"schemas":{},"routes":`, `"v2":{"schemas":{},"routes":{"/preview":{"get":{}}}},"v1":{"schemas":{},"routes":`, 1)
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

func TestPartialMalformedRouteCannotHideConflict(t *testing.T) {
	raw := strings.Replace(mixedKindRoutes, `"/hello"`, `"/namespaces/{namespace}/widgets/{name}/preview"`, 1)
	raw = strings.Replace(raw, `"get":{"operationId":"hello"}`, `"get":123`, 1)
	_, err := ReadPluginManifest(strings.NewReader(raw), WithPartialRoutes(func(ManifestRouteProblem) { t.Error("structural conflict cannot be skipped") }))
	require.ErrorContains(t, err, "conflicting route declarations")
}

func TestPartialKindMethodsStayOnKind(t *testing.T) {
	raw := strings.Replace(mixedKindRoutes, `"get":{"operationId":"preview"}`, `"get":{"operationId":"preview"},"post":{"x-grafana-declared-authz-verb":"bogus"}`, 1)
	m, err := ReadPluginManifest(strings.NewReader(raw), WithPartialRoutes(func(problem ManifestRouteProblem) { require.Equal(t, "POST", problem.Method) }))
	require.NoError(t, err)
	props := m.APIs[0].Kinds["Widget"].Versions["v1"].Routes["/preview"]
	require.NotNil(t, props.Get)
	require.Nil(t, props.Post)
	require.Len(t, m.APIs[0].Versions[0].OpenAPI.Paths, 1)
}
