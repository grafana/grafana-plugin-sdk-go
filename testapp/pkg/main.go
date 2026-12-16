// Command testapp is the SDK's test app: a backend-only app plugin that uses each feature of
// plugin.Serve once. See testapp/README.md.
package main

import (
	"os"

	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/testapp"
)

func main() {
	// Serve serves the app over the grafana.plugin.v3 services until the process is stopped: as a
	// process Grafana starts, or in server mode when GF_PLUGIN_SERVER_ADDRESS is set.
	if err := plugin.Serve(testapp.New()); err != nil {
		logging.DefaultLogger.Error(err.Error())
		os.Exit(1)
	}
}
