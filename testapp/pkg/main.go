// Command testapp is the SDK's test app: a backend-only app plugin that uses each feature of
// plugin.Run once. See testapp/README.md.
package main

import (
	"os"

	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/testapp"
)

func main() {
	// Run starts the app's handlers and runners, or only the explicitly selected runners.
	if err := plugin.Run(testapp.Configure); err != nil {
		logging.DefaultLogger.Error(err.Error())
		os.Exit(1)
	}
}
