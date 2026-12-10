package v0adapter

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	pluginv3 "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv3"
)

// PluginContext is the v2-style context of a request, rebuilt from the v3 request.
type PluginContext struct {
	// PluginID is the plugin's ID, which is also the app settings' API group.
	PluginID string
	// Namespace is the tenant the request is for. It replaces v2's OrgID.
	Namespace string
	// AppInstanceSettings are the app's settings, or nil when the request carries none.
	AppInstanceSettings *AppInstanceSettings
}

// AppInstanceSettings are an app plugin's settings, as in plugin-sdk v0.
type AppInstanceSettings struct {
	// JSONData is the settings' spec.jsonData.
	JSONData json.RawMessage
	// DecryptedSecureJSONData holds the decrypted secure values.
	DecryptedSecureJSONData map[string]string
	// Updated is when the settings were last updated, when the host reports it.
	Updated time.Time
	// APIVersion is the settings object's apiVersion.
	APIVersion string
	// ResourceVersion changes whenever the settings change. Use it as a cache key.
	ResourceVersion string
}

// CallResourceRequest is a resource call, as in plugin-sdk v0.
type CallResourceRequest struct {
	PluginContext PluginContext
	// Path is the path below resources/, without a leading slash.
	Path string
	// Method is the HTTP method.
	Method string
	// URL is Path with the query string.
	URL string
	// Headers are the request headers.
	Headers map[string][]string
	// Body is the request body.
	Body []byte
}

// CallResourceResponse is a resource call's response, or one part of a streamed response.
type CallResourceResponse struct {
	// Status is the HTTP status code. Only the first response's status is used.
	Status int
	// Headers are the response headers. Only the first response's headers are used.
	Headers map[string][]string
	// Body is the response body, or the next part of it.
	Body []byte
}

// CallResourceResponseSender sends a resource call's response, in one or more parts.
type CallResourceResponseSender interface {
	Send(*CallResourceResponse) error
}

// CallResourceHandler handles resource calls.
type CallResourceHandler interface {
	CallResource(ctx context.Context, req *CallResourceRequest, sender CallResourceResponseSender) error
}

// CallResourceHandlerFunc is a function that implements [CallResourceHandler].
type CallResourceHandlerFunc func(ctx context.Context, req *CallResourceRequest, sender CallResourceResponseSender) error

// CallResource calls f.
func (f CallResourceHandlerFunc) CallResource(ctx context.Context, req *CallResourceRequest, sender CallResourceResponseSender) error {
	return f(ctx, req, sender)
}

// HealthStatus is the result of a health check, as in plugin-sdk v0.
type HealthStatus int

const (
	// HealthStatusUnknown means the check did not report a result.
	HealthStatusUnknown HealthStatus = iota
	// HealthStatusOk means the check passed.
	HealthStatusOk
	// HealthStatusError means the check failed.
	HealthStatusError
)

// CheckHealthRequest is a health check, as in plugin-sdk v0.
type CheckHealthRequest struct {
	PluginContext PluginContext
	// Headers are the request headers the host forwarded.
	Headers map[string]string
}

// CheckHealthResult is a health check's result, as in plugin-sdk v0.
type CheckHealthResult struct {
	Status      HealthStatus
	Message     string
	JSONDetails []byte
}

// CheckHealthHandler handles health checks.
type CheckHealthHandler interface {
	CheckHealth(ctx context.Context, req *CheckHealthRequest) (*CheckHealthResult, error)
}

// CheckHealthHandlerFunc is a function that implements [CheckHealthHandler].
type CheckHealthHandlerFunc func(ctx context.Context, req *CheckHealthRequest) (*CheckHealthResult, error)

// CheckHealth calls f.
func (f CheckHealthHandlerFunc) CheckHealth(ctx context.Context, req *CheckHealthRequest) (*CheckHealthResult, error) {
	return f(ctx, req)
}

type pluginContextKey struct{}

// PluginContextFromContext returns the PluginContext of a resource call served by
// [HTTPResources], as plugin-sdk v0's httpadapter.PluginConfigFromContext does.
func PluginContextFromContext(ctx context.Context) PluginContext {
	pc, _ := ctx.Value(pluginContextKey{}).(PluginContext)
	return pc
}

func withPluginContext(ctx context.Context, pc PluginContext) context.Context {
	return context.WithValue(ctx, pluginContextKey{}, pc)
}

// headerMap copies h into the v0 header representation.
// flatHeaders converts v3 request headers to the single-valued map v2 handlers
// take. Repeated values are joined with ", ".
func flatHeaders(h map[string]*pluginv3.StringList) map[string]string {
	if len(h) == 0 {
		return nil
	}
	m := make(map[string]string, len(h))
	for k, v := range h {
		m[k] = strings.Join(v.GetValues(), ", ")
	}
	return m
}

func headerMap(h http.Header) map[string][]string {
	m := make(map[string][]string, len(h))
	for k, v := range h {
		m[k] = append([]string(nil), v...)
	}
	return m
}
