package grafanaclient_test

import (
	"context"
	"io"
	"net/http"
	"net/url"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/datasource"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/instancemgmt"
	"github.com/grafana/grafana-plugin-sdk-go/v3/experimental/grafanaclient"
	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
)

// teamsDataSource reads teams using the incoming request's identity.
// Passing ctx preserves the caller and cancellation.
type teamsDataSource struct {
	client *grafanaclient.Client
}

func (d *teamsDataSource) CallResource(ctx context.Context, req *backend.CallResourceRequest, sender backend.CallResourceResponseSender) error {
	path := "/apis/iam.grafana.app/v0alpha1/namespaces/{namespace}/teams/" + url.PathEscape(req.Path)
	request, err := d.client.NewRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	// The request's caller is who the API server sees.
	resp, err := d.client.Do(request)
	if err != nil {
		return sender.Send(&backend.CallResourceResponse{Status: http.StatusBadGateway, Body: []byte(err.Error())})
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	return sender.Send(&backend.CallResourceResponse{Status: resp.StatusCode, Body: body})
}

// Create one client when the plugin starts and share it across instances.
// Each request's audience is the API group in its URL, here iam.grafana.app.
func ExampleNew() {
	client, err := grafanaclient.New()
	if err != nil {
		logging.DefaultLogger.Error("no API access", "error", err)
		return
	}

	err = datasource.Manage("example-datasource", func(context.Context, backend.DataSourceInstanceSettings) (instancemgmt.Instance, error) {
		return &teamsDataSource{client: client}, nil
	}, datasource.ManageOpts{})
	if err != nil {
		logging.DefaultLogger.Error("serve", "error", err)
	}
}

// Background tasks use the same client with their own context. With no caller
// in that context, Grafana sees the plugin's identity. Scope the task to the
// namespace it is working for.
func ExampleClient_NewRequest() {
	client, err := grafanaclient.New()
	if err != nil {
		logging.DefaultLogger.Error("create Grafana client", "error", err)
		return
	}
	ctx, err := auth.WithRequestNamespace(context.Background(), "stacks-1")
	if err != nil {
		logging.DefaultLogger.Error("scope background task", "error", err)
		return
	}
	request, err := client.NewRequest(ctx, http.MethodGet, "/apis/iam.grafana.app/v0alpha1/namespaces/{namespace}/teams", nil)
	if err != nil {
		logging.DefaultLogger.Error("create request", "error", err)
		return
	}
	response, err := client.Do(request)
	if err != nil {
		logging.DefaultLogger.Error("call Grafana", "error", err)
		return
	}
	defer func() { _ = response.Body.Close() }()
	logging.DefaultLogger.Info("list teams", "status", response.StatusCode)
}
