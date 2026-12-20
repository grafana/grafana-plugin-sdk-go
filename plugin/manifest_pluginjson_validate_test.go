package plugin

import (
	"strings"
	"testing"

	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"

	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/spec3"

	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
)

const compatibleLegacy = `{"id":"example-app","name":"Example","type":"app","info":{"version":"1.0","description":"An example plugin."},"iam":{"permissions":[{"action":"dashboards:read","scope":"dashboards:*"}]},"routes":[{"path":"api/*","method":"GET","url":"https://upstream.example.com","reqRole":"Admin"}]}`

func TestManifestValidatePluginJSON(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*sdkapp.PluginManifest)
		want   string
	}{
		{"unchanged", func(*sdkapp.PluginManifest) {}, ""},
		{"identity", func(m *sdkapp.PluginManifest) { m.ID = "other-app" }, "ID"},
		{"description", func(m *sdkapp.PluginManifest) { m.Description = "Different" }, "info.description"},
		{"name", func(m *sdkapp.PluginManifest) { m.Title = "Different" }, "name"},
		{"version", func(m *sdkapp.PluginManifest) { m.Version = "2.0" }, "info.version"},
		{"IAM", func(m *sdkapp.PluginManifest) { m.Access.Permissions = nil }, "missing action"},
		{"missing API", func(m *sdkapp.PluginManifest) { m.APIs = nil }, "must declare the Settings kind"},
		{"unserved API", func(m *sdkapp.PluginManifest) { m.APIs[0].Versions[0].Served = false }, "settings API"},
		{"settings without fixed name", func(m *sdkapp.PluginManifest) {
			d := m.APIs[0].Kinds["Settings"]
			d.FixedNames = nil
			m.APIs[0].Kinds["Settings"] = d
		}, "fixed name instance"},
		{"missing route", func(m *sdkapp.PluginManifest) { m.APIs[0].Versions[0].OpenAPI.Paths = nil }, "missing"},
		{"changed target", func(m *sdkapp.PluginManifest) {
			m.APIs[0].Versions[0].OpenAPI.Paths[legacySettingsRoot+"/proxy/api/{path:*}"].Get.Extensions[routes.ExtensionProxy] = routes.ProxyTarget{URL: "https://other.example.com", ReqRole: "Admin"}
		}, "conflicts"},
		{"changed access", func(m *sdkapp.PluginManifest) {
			m.APIs[0].Versions[0].OpenAPI.Paths[legacySettingsRoot+"/proxy/api/{path:*}"].Get.Extensions[routes.ExtensionProxy] = routes.ProxyTarget{URL: "https://upstream.example.com"}
		}, "conflicts"},
		{"additional route", func(m *sdkapp.PluginManifest) {
			op := legacyOperation("extra")
			op.AddExtension(routes.ExtensionProxy, routes.ProxyTarget{URL: "https://other.example.com"})
			m.APIs[0].Versions[0].OpenAPI.Paths[legacySettingsRoot+"/proxy/extra"] = spec3.PathProps{Get: op}
		}, ""},
		{"encoded shadowing route", func(m *sdkapp.PluginManifest) {
			op := legacyOperation("shadow")
			op.AddExtension(routes.ExtensionProxy, routes.ProxyTarget{URL: "https://other.example.com"})
			m.APIs[0].Versions[0].OpenAPI.Paths[legacySettingsRoot+"/proxy/%61pi/special"] = spec3.PathProps{Get: op}
		}, "conflicts"},
		{"shadowing route", func(m *sdkapp.PluginManifest) {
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
