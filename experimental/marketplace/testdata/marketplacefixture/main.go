package main

import (
	"context"
	"os"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/datasource"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/instancemgmt"
	"github.com/grafana/grafana-plugin-sdk-go/v3/experimental/marketplace"
	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
)

type fixtureDataSource struct{}

func (fixtureDataSource) QueryData(_ context.Context, req *backend.QueryDataRequest) (*backend.QueryDataResponse, error) {
	resp := backend.NewQueryDataResponse()
	for _, q := range req.Queries {
		resp.Responses[q.RefID] = backend.DataResponse{}
	}
	return resp, nil
}

func (fixtureDataSource) CheckHealth(context.Context, *backend.CheckHealthRequest) (*backend.CheckHealthResult, error) {
	return &backend.CheckHealthResult{Status: backend.HealthStatusOk, Message: "datasource fixture healthy"}, nil
}

func newDataSource(context.Context, backend.DataSourceInstanceSettings) (instancemgmt.Instance, error) {
	return fixtureDataSource{}, nil
}

func main() {
	if err := datasource.Manage("marketplace-fixture", newDataSource, datasource.ManageOpts{
		Licensing: marketplace.Licensing(marketplace.Opts{}),
	}); err != nil {
		logging.DefaultLogger.Error(err.Error())
		os.Exit(1)
	}
}
