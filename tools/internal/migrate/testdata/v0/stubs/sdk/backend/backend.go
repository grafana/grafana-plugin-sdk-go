// Package backend is a stub of plugin SDK v0's backend package.
package backend

import (
	"context"
	"encoding/json"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/backend/httpclient"
	"github.com/grafana/grafana-plugin-sdk-go/data"
)

// SetupPluginEnvironment sets up the plugin's environment.
func SetupPluginEnvironment(pluginID string) {}

// User is the caller.
type User struct {
	Login, Name, Email, Role string
}

// AppInstanceSettings are an app's settings.
type AppInstanceSettings struct {
	JSONData                json.RawMessage
	DecryptedSecureJSONData map[string]string
	Updated                 time.Time
}

// HTTPClientOptions returns the HTTP options of the app's settings.
func (s *AppInstanceSettings) HTTPClientOptions(context.Context) (httpclient.Options, error) {
	return httpclient.Options{}, nil
}

// DataSourceInstanceSettings are a data source's settings.
type DataSourceInstanceSettings struct {
	UID, Name, URL          string
	JSONData                json.RawMessage
	DecryptedSecureJSONData map[string]string
	Updated                 time.Time
}

// HTTPClientOptions returns the HTTP options of the data source's settings.
func (s *DataSourceInstanceSettings) HTTPClientOptions(context.Context) (httpclient.Options, error) {
	return httpclient.Options{}, nil
}

// PluginContext is a request's plugin context.
type PluginContext struct {
	OrgID                      int64
	PluginID                   string
	User                       *User
	AppInstanceSettings        *AppInstanceSettings
	DataSourceInstanceSettings *DataSourceInstanceSettings
}

// PluginConfigFromContext returns the plugin context of a request.
func PluginConfigFromContext(context.Context) PluginContext { return PluginContext{} }

// CallResourceRequest is a resource call.
type CallResourceRequest struct {
	PluginContext PluginContext
	Path, Method  string
	Body          []byte
}

// GetHTTPHeader returns the first value of a request header.
func (*CallResourceRequest) GetHTTPHeader(string) string { return "" }

// CallResourceResponse is a resource call's response.
type CallResourceResponse struct {
	Status int
	Body   []byte
}

// CallResourceResponseSender sends responses.
type CallResourceResponseSender interface {
	Send(*CallResourceResponse) error
}

// CallResourceHandler handles resource calls.
type CallResourceHandler interface {
	CallResource(ctx context.Context, req *CallResourceRequest, sender CallResourceResponseSender) error
}

// CheckHealthHandler handles health checks.
type CheckHealthHandler interface {
	CheckHealth(ctx context.Context, req *CheckHealthRequest) (*CheckHealthResult, error)
}

// HealthStatus is a health check status.
type HealthStatus int

// The health statuses.
const (
	HealthStatusUnknown HealthStatus = iota
	HealthStatusOk
	HealthStatusError
)

// CheckHealthRequest is a health check.
type CheckHealthRequest struct{ PluginContext PluginContext }

// CheckHealthResult is a health check's result.
type CheckHealthResult struct {
	Status  HealthStatus
	Message string
}

// DataQuery is one query.
type DataQuery struct {
	RefID string
	JSON  json.RawMessage
}

// QueryDataRequest is a data request.
type QueryDataRequest struct {
	PluginContext PluginContext
	Queries       []DataQuery
}

// DataResponse is one query's response.
type DataResponse struct {
	Frames data.Frames
	Error  error
}

// Responses are the responses by query.
type Responses map[string]DataResponse

// QueryDataResponse is a data response.
type QueryDataResponse struct{ Responses Responses }

// NewQueryDataResponse returns an empty response.
func NewQueryDataResponse() *QueryDataResponse { return &QueryDataResponse{Responses: Responses{}} }

// RunStreamRequest starts a stream.
type RunStreamRequest struct {
	PluginContext PluginContext
	Path          string
}

// StreamSender sends stream frames.
type StreamSender struct{}

// SendFrame sends a frame.
func (*StreamSender) SendFrame(*data.Frame) error { return nil }

// GrafanaCfg is the configuration Grafana sends with a request.
type GrafanaCfg struct{}

// GrafanaConfigFromContext returns the configuration Grafana sent with the request.
func GrafanaConfigFromContext(context.Context) *GrafanaCfg { return &GrafanaCfg{} }

// PluginAppClientSecret returns the app's service-account token.
func (*GrafanaCfg) PluginAppClientSecret() (string, error) { return "", nil }

// AppURL returns Grafana's URL.
func (*GrafanaCfg) AppURL() (string, error) { return "", nil }

// FeatureToggles returns Grafana's feature toggles.
func (*GrafanaCfg) FeatureToggles() FeatureToggles { return FeatureToggles{} }

// FeatureToggles are Grafana's feature toggles.
type FeatureToggles struct{}

// IsEnabled reports whether a toggle is enabled.
func (FeatureToggles) IsEnabled(string) bool { return false }
