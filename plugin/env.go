package plugin

import "github.com/grafana/grafana-plugin-sdk-go/v3/backend/auth"

// Environment variables read by a plugin process. Grafana sets them when it
// starts the plugin. They are defined by the plugin SDK (see the
// grafana-plugin-sdk-go backend/auth package), and repeated here for
// compatibility.
const (
	// EnvVarTarget names the environment variable that selects which named runnables
	// of the App Run starts (see WithTarget): a comma-separated list of names, "all",
	// or "none". Unset, empty, or "all" runs everything.
	EnvVarTarget = "GF_APP_TARGET"
)

// getEnv returns the value of the environment variable name, falling back to
// the legacy name it replaces when it is empty.
func getEnv(name string) string {
	return auth.GetEnv(name)
}
