// Package plugin is the example data source's backend.
package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/backend/httpclient"
	"github.com/grafana/grafana-plugin-sdk-go/backend/instancemgmt"
	"github.com/grafana/grafana-plugin-sdk-go/data"
)

type settings struct {
	Region string `json:"region"`
}

// Datasource answers the example data source's queries.
type Datasource struct {
	settings settings
	apiKey   string
	client   *http.Client
}

// NewDatasource makes a data source instance from its settings.
func NewDatasource(ctx context.Context, is backend.DataSourceInstanceSettings) (instancemgmt.Instance, error) {
	s, err := parseSettings(&is)
	if err != nil {
		return nil, err
	}
	opts, err := is.HTTPClientOptions(ctx)
	if err != nil {
		return nil, fmt.Errorf("http client options: %w", err)
	}
	client, err := httpclient.New(opts)
	if err != nil {
		return nil, err
	}
	return &Datasource{settings: s, apiKey: is.DecryptedSecureJSONData["apiKey"], client: client}, nil
}

// parseSettings reads the data source's jsonData. It takes the settings object after the
// rewrite, and the factory passes the object in place of its address.
func parseSettings(is *backend.DataSourceInstanceSettings) (settings, error) {
	if is.JSONData == nil {
		// A write of JSONData stays v0's, marked.
		is.JSONData = json.RawMessage(`{}`)
	}
	var s settings
	if len(is.JSONData) > 0 {
		if err := json.Unmarshal(is.JSONData, &s); err != nil {
			return s, fmt.Errorf("parsing settings: %w", err)
		}
	}
	return s, nil
}

// QueryData answers each query with one frame.
func (d *Datasource) QueryData(_ context.Context, req *backend.QueryDataRequest) (*backend.QueryDataResponse, error) {
	resp := backend.NewQueryDataResponse()
	for _, q := range req.Queries {
		frame := data.NewFrame("response", data.NewField("region", nil, []string{d.settings.Region}))
		resp.Responses[q.RefID] = backend.DataResponse{Frames: data.Frames{frame}}
	}
	return resp, nil
}

// CheckHealth reports whether the data source has an API key.
func (d *Datasource) CheckHealth(_ context.Context, _ *backend.CheckHealthRequest) (*backend.CheckHealthResult, error) {
	if d.apiKey == "" {
		return &backend.CheckHealthResult{Status: backend.HealthStatusError, Message: "no API key"}, nil
	}
	return &backend.CheckHealthResult{Status: backend.HealthStatusOk}, nil
}

// RunStream sends the region once.
func (d *Datasource) RunStream(_ context.Context, _ *backend.RunStreamRequest, sender *backend.StreamSender) error {
	return sender.SendFrame(data.NewFrame("region", data.NewField("region", nil, []string{d.settings.Region})))
}

// exploreLink links to Grafana's Explore page, which needs Grafana's URL.
func exploreLink(ctx context.Context) (string, error) {
	u, err := backend.GrafanaConfigFromContext(ctx).AppURL()
	return u + "/explore", err
}
