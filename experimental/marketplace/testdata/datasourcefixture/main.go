package main

import (
	"context"
	"os"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/datasource"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/instancemgmt"
	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
)

func newDataSource(context.Context, backend.DataSourceInstanceSettings) (instancemgmt.Instance, error) {
	return struct{}{}, nil
}

func main() {
	if err := datasource.Manage("datasource-fixture", newDataSource, datasource.ManageOpts{}); err != nil {
		logging.DefaultLogger.Error(err.Error())
		os.Exit(1)
	}
}
