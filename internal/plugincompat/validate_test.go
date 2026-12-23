package plugincompat

import (
	"strings"
	"testing"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"

	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/spec3"

	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
)

const compatibleLegacy = `{"id":"example-app","name":"Example","type":"app","info":{"version":"1.0","description":"An example plugin."},"iam":{"permissions":[{"action":"dashboards:read","scope":"dashboards:*"}]},"routes":[{"path":"api/*","method":"GET","url":"https://upstream.example.com","reqRole":"Admin"}]}`

func TestManifestValidatePluginJSON(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*sdkmanifest.PluginManifest)
		want   string
	}{
		{"unchanged", func(*sdkmanifest.PluginManifest) {}, ""},
		{"identity", func(m *sdkmanifest.PluginManifest) { m.ID = "other-app" }, "ID"},
		{"description", func(m *sdkmanifest.PluginManifest) { m.Description = "Different" }, "info.description"},
		{"name", func(m *sdkmanifest.PluginManifest) { m.Title = "Different" }, "name"},
		{"version", func(m *sdkmanifest.PluginManifest) { m.Version = "2.0" }, "info.version"},
		{"IAM", func(m *sdkmanifest.PluginManifest) { m.Access.Permissions = nil }, "missing action"},
		{"missing API", func(m *sdkmanifest.PluginManifest) { m.APIs = nil }, "must declare the Settings kind"},
		{"unserved API", func(m *sdkmanifest.PluginManifest) {
			m.APIs[0].Versions[0].Served = false
			m.APIs[0].PreferredVersion = ""
		}, "settings API"},
		{"settings without fixed name", func(m *sdkmanifest.PluginManifest) {
			d := m.APIs[0].Kinds["Settings"]
			d.FixedNames = nil
			m.APIs[0].Kinds["Settings"] = d
		}, "fixed name instance"},
		{"missing route", func(m *sdkmanifest.PluginManifest) { m.APIs[0].Versions[0].OpenAPI.Paths = nil }, "missing"},
		{"changed target", func(m *sdkmanifest.PluginManifest) {
			m.APIs[0].Versions[0].OpenAPI.Paths[legacySettingsRoot+"/proxy/api/{path:*}"].Get.Extensions[routes.ExtensionProxy] = routes.ProxyTarget{URL: "https://other.example.com", ReqRole: "Admin"}
		}, "conflicts"},
		{"changed access", func(m *sdkmanifest.PluginManifest) {
			m.APIs[0].Versions[0].OpenAPI.Paths[legacySettingsRoot+"/proxy/api/{path:*}"].Get.Extensions[routes.ExtensionProxy] = routes.ProxyTarget{URL: "https://upstream.example.com"}
		}, "conflicts"},
		{"additional route", func(m *sdkmanifest.PluginManifest) {
			op := legacyOperation("extra")
			op.AddExtension(routes.ExtensionProxy, routes.ProxyTarget{URL: "https://other.example.com"})
			m.APIs[0].Versions[0].OpenAPI.Paths[legacySettingsRoot+"/proxy/extra"] = spec3.PathProps{Get: op}
		}, ""},
		{"encoded shadowing route", func(m *sdkmanifest.PluginManifest) {
			op := legacyOperation("shadow")
			op.AddExtension(routes.ExtensionProxy, routes.ProxyTarget{URL: "https://other.example.com"})
			m.APIs[0].Versions[0].OpenAPI.Paths[legacySettingsRoot+"/proxy/%61pi/special"] = spec3.PathProps{Get: op}
		}, "conflicts"},
		{"shadowing route", func(m *sdkmanifest.PluginManifest) {
			op := legacyOperation("shadow")
			op.AddExtension(routes.ExtensionProxy, routes.ProxyTarget{URL: "https://other.example.com"})
			m.APIs[0].Versions[0].OpenAPI.Paths[legacySettingsRoot+"/proxy/api/special"] = spec3.PathProps{Get: op}
		}, "conflicts"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, err := DeriveManifestFromPluginJSON(strings.NewReader(compatibleLegacy))
			require.NoError(t, err)
			tc.change(&m)
			err = ValidatePluginJSON(m, strings.NewReader(compatibleLegacy))
			if tc.want == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.want)
			}
		})
	}
}

func TestCompatibilityPreservesLegacySpecificRoutes(t *testing.T) {
	source := `{"id":"example-app","type":"app","routes":[{"path":"api/special","url":"https://special.example.com"},{"path":"api/*","url":"https://default.example.com"}]}`
	m, err := DeriveManifestFromPluginJSON(strings.NewReader(source))
	require.NoError(t, err)
	require.NoError(t, ValidatePluginJSON(m, strings.NewReader(source)))
}

func TestLegacyBackendRequiresServer(t *testing.T) {
	for _, backend := range []string{"true", "false"} {
		source := `{"id":"example-app","type":"app","backend":` + backend + `}`
		m, err := DeriveManifestFromPluginJSON(strings.NewReader(source))
		require.NoError(t, err)
		require.Equal(t, backend == "true", m.Server)
		require.Empty(t, m.Runnables)
		require.NoError(t, ValidatePluginJSON(m, strings.NewReader(source)))
		m.Server = false
		if backend == "true" {
			require.ErrorContains(t, ValidatePluginJSON(m, strings.NewReader(source)), "backend requires")
		}
		m.Server = true
		require.NoError(t, ValidatePluginJSON(m, strings.NewReader(source)))
	}
}

const compatibleDataSource = `{"id":"example-datasource","name":"Example","type":"datasource","backend":true,"routes":[{"path":"api/*","method":"GET","url":"https://upstream.example.com","reqRole":"Admin"}]}`

func TestValidateDataSourcePluginJSON(t *testing.T) {
	const kind, version = "DataSource", "v0alpha1"
	routeOf := func(m *sdkmanifest.PluginManifest) map[string]spec3.PathProps {
		return m.APIs[0].Kinds[kind].Versions[version].Routes
	}
	for _, tc := range []struct {
		name   string
		change func(*sdkmanifest.PluginManifest)
		want   string
	}{
		{"unchanged", func(*sdkmanifest.PluginManifest) {}, ""},
		{"server", func(m *sdkmanifest.PluginManifest) { m.Server = false }, "backend requires"},
		{"plugin-ID group", func(m *sdkmanifest.PluginManifest) { m.APIs[0].Group = "example-datasource" }, "in group example-datasource.datasource.grafana.app"},
		{"missing route", func(m *sdkmanifest.PluginManifest) { delete(routeOf(m), "/proxy/api/{path:*}") }, "missing"},
		{"missing resources", func(m *sdkmanifest.PluginManifest) { delete(routeOf(m), "/resources/{path:*}") }, "missing"},
		{"changed target", func(m *sdkmanifest.PluginManifest) {
			routeOf(m)["/proxy/api/{path:*}"].Get.Extensions[routes.ExtensionProxy] = routes.ProxyTarget{URL: "https://other.example.com", ReqRole: "Admin"}
		}, "conflicts"},
		{"route on the version", func(m *sdkmanifest.PluginManifest) {
			paths := map[string]spec3.PathProps{}
			for rel, props := range routeOf(m) {
				paths["/namespaces/{namespace}/datasources/{name}"+rel] = props
			}
			v := m.APIs[0].Kinds[kind].Versions[version]
			v.Routes = nil
			m.APIs[0].Kinds[kind].Versions[version] = v
			m.APIs[0].Versions[0].OpenAPI.Paths = paths
		}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, err := DeriveManifestFromPluginJSON(strings.NewReader(compatibleDataSource))
			require.NoError(t, err)
			tc.change(&m)
			err = ValidatePluginJSON(m, strings.NewReader(compatibleDataSource))
			if tc.want == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.want)
			}
		})
	}
}

func TestValidatePluginJSONRejectsOtherTypes(t *testing.T) {
	m, err := DeriveManifestFromPluginJSON(strings.NewReader(compatibleLegacy))
	require.NoError(t, err)
	require.ErrorContains(t, ValidatePluginJSON(m, strings.NewReader(`{"id":"example-app","type":"panel"}`)), "app and datasource plugins")
}
