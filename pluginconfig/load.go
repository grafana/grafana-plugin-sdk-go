// Package pluginconfig loads application settings for plugins constructed
// directly by tests, tools or in-process hosts. For normal startup, pass Configure
// to plugin.Run. For tests using only defaults, use plugin.ConfigureDefaults.
package pluginconfig

import internal "github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginconfig"

// Sources selects the inputs to Load. Its zero value uses field defaults and
// the process environment.
type Sources struct {
	// PluginID selects [plugin.<id>] and its subsections for hand-written
	// configs. A generated Config supplies its own ID via ConfigPluginID.
	PluginID string
	// File is an optional plugin INI file.
	File string
	// Args contains cfg:section.key=value and cfg:default.section.key=value
	// properties. Other arguments are ignored.
	Args []string
	// Lookup replaces the environment lookup when set.
	Lookup func(string) (string, bool)
}

// Load decodes [app] and its subsections into a struct T and calls its
// Validate() error method if present. A ConfigPluginID() string method on T
// selects the plugin section and overrides Sources.PluginID. In increasing priority, inputs are
// field defaults, cfg:default properties, File, nonempty environment values
// and cfg properties. Load checks shared SDK settings but leaves the running
// process unchanged.
func Load[T any](sources Sources) (T, error) {
	cfg, _, err := internal.Load[T](internal.Sources(sources))
	return cfg, err
}

// Defaults loads and validates T using only its field defaults.
func Defaults[T any]() (T, error) {
	return Load[T](Sources{Lookup: func(string) (string, bool) { return "", false }})
}
