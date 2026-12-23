package manifestio

import (
	"io"

	"k8s.io/kube-openapi/pkg/spec3"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/plugincompat"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
)

// FromPluginJSON is a temporary migration helper for app and data source plugins that
// do not yet ship plugin.api.json. Callers must use Read whenever that
// document is available; readers provide no filesystem context to check for it.
// Do not use this helper as a fallback for an invalid plugin.api.json.
// For an app, its API uses the plugin ID as its group and declares app/Settings at v0alpha1.
// For a data source, its API is <id>.datasource.grafana.app and declares datasources/DataSource
// at v0alpha1, with the plugin.json routes on the kind.
// Additional APIs can be appended to sdkmanifest.PluginManifest.APIs by the caller.
// WithPartialRoutes skips invalid legacy declarations and reports their original indexes.
func FromPluginJSON(r io.Reader, options ...Option) (sdkmanifest.PluginManifest, error) {
	opts, err := manifestOptions(options)
	if err != nil {
		return sdkmanifest.PluginManifest{}, err
	}
	if opts.partial {
		return plugincompat.DerivePartial(r, func(group string, problem routes.Problem) {
			opts.report(RouteProblem{Group: group, Problem: problem})
		})
	}
	return plugincompat.DeriveManifestFromPluginJSON(r)
}

// SettingsFromPluginJSON returns the settings group for an installed app.
// Older app IDs need not end in -app. The host can supply version-relative
// resource and proxy paths from a legacy schema or app manifest. Each set of
// supplied paths replaces the corresponding plugin.json defaults.
func SettingsFromPluginJSON(r io.Reader, paths map[string]spec3.PathProps) (sdkmanifest.GroupDefinition, error) {
	return plugincompat.DeriveSettingsFromPluginJSON(r, paths)
}

// ValidatePluginJSON checks that the manifest retains the app or data source plugin identity,
// IAM grants and routes declared in plugin.json. Additional APIs and routes are
// allowed, provided they do not change how legacy requests are forwarded.
// It does not modify the manifest or derive a replacement.
func ValidatePluginJSON(m sdkmanifest.PluginManifest, r io.Reader) error {
	return plugincompat.ValidatePluginJSON(m, r)
}
