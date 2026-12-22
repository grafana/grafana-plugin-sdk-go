package main

import (
	"context"
	"os"

	"example.com/datasource/pkg/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/backend/datasource"
	"github.com/grafana/grafana-plugin-sdk-go/backend/instancemgmt"
	"github.com/grafana/grafana-plugin-sdk-go/backend/log"
)

func main() {
	// Set up the environment before serving.
	backend.SetupPluginEnvironment("example-datasource")

	factory := func(ctx context.Context, settings backend.DataSourceInstanceSettings) (instancemgmt.Instance, error) {
		log.DefaultLogger.Debug("new instance", "uid", settings.UID)
		return plugin.NewDatasource(ctx, settings)
	}
	if err := datasource.Manage("example-legacy-datasource", factory, datasource.ManageOpts{}); err != nil {
		log.DefaultLogger.Error(err.Error())
		os.Exit(1)
	}
}
