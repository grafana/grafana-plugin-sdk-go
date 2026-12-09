package v0adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	pluginv3 "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv3"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin/appadapter"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

const (
	// settingsResource and settingsName name the app settings object, the parent of the
	// resources subresource: /apis/<pluginID>/<version>/namespaces/<ns>/app/instance/resources/...
	settingsResource = "app"
	settingsName     = "instance"
	resourcesPath    = "resources"
)

// Options are the v2-style handlers Wrap serves. Either may be nil.
type Options struct {
	// CallResourceHandler serves the app settings' resources subresource.
	CallResourceHandler CallResourceHandler
	// CheckHealthHandler answers health checks. It runs after the App's HealthChecks pass.
	CheckHealthHandler CheckHealthHandler
}

// Wrap returns a serving a's routes and health checks, plus the v2-style handlers in opts.
// Use it in the app.Provider's NewApp:
//
//	a, err := simple.NewApp(cfg)
//	...
//	return v0adapter.Wrap(a, v0adapter.Options{CallResourceHandler: httpadapter}), nil
//
// The returned App keeps a's route handler (app.RouteHandlerProvider), named runners
// (app.NamedRunnerProvider) and health check handler (appadapter.CheckHealthHandler).
func Wrap(a app.App, opts Options) app.App {
	return &wrapped{App: a, resources: opts.CallResourceHandler, health: opts.CheckHealthHandler}
}

type wrapped struct {
	app.App
	resources CallResourceHandler
	health    CheckHealthHandler
}

var (
	_ app.RouteHandlerProvider      = (*wrapped)(nil)
	_ app.NamedRunnerProvider       = (*wrapped)(nil)
	_ appadapter.CheckHealthHandler = (*wrapped)(nil)
)

// ProvideRouteHandler implements app.RouteHandlerProvider. Without a handler from the
// wrapped App it returns nil, so routes go through CallCustomRoute.
func (w *wrapped) ProvideRouteHandler() (http.Handler, error) {
	p, ok := w.App.(app.RouteHandlerProvider)
	if !ok {
		return nil, nil
	}
	next, err := p.ProvideRouteHandler()
	if err != nil || next == nil {
		return next, err
	}
	return http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		info := resource.RouteRequestInfoFrom(req.Context())
		path, ok := resourcesSubpath(info, req.URL.Path)
		if !ok || w.resources == nil {
			next.ServeHTTP(rw, req)
			return
		}
		body, err := io.ReadAll(req.Body)
		if err != nil {
			http.Error(rw, err.Error(), http.StatusBadRequest)
			return
		}
		w.serveResource(req.Context(), rw, info, path, req.URL.RawQuery, req.Method, req.Header, body)
	}), nil
}

// CallCustomRoute implements app.App, serving the resources subresource with the
// CallResourceHandler and every other route with the wrapped App.
func (w *wrapped) CallCustomRoute(ctx context.Context, rw app.CustomRouteResponseWriter, req *app.CustomRouteRequest) error {
	info := resource.RouteRequestInfoFrom(ctx)
	if w.resources == nil || !isSettings(req.ResourceIdentifier.Plural, req.ResourceIdentifier.Name) {
		return w.App.CallCustomRoute(ctx, rw, req)
	}
	path, ok := trimResources(req.Path)
	if !ok {
		return w.App.CallCustomRoute(ctx, rw, req)
	}
	var body []byte
	if req.Body != nil {
		b, err := io.ReadAll(req.Body)
		if err != nil {
			return err
		}
		body = b
	}
	query := ""
	if req.URL != nil {
		query = req.URL.RawQuery
	}
	if info == nil {
		info = &resource.RouteRequestInfo{FullIdentifier: req.ResourceIdentifier}
	}
	w.serveResource(ctx, rw, info, path, query, req.Method, req.Headers, body)
	return nil
}

// NamedRunners implements app.NamedRunnerProvider.
func (w *wrapped) NamedRunners() map[string]app.Runnable {
	if p, ok := w.App.(app.NamedRunnerProvider); ok {
		return p.NamedRunners()
	}
	return nil
}

// CheckHealth implements appadapter.CheckHealthHandler, converting the v3 request to the
// v2-style one, with the settings from the request's parent.
func (w *wrapped) CheckHealth(ctx context.Context, req *pluginv3.CheckHealthRequest) (*pluginv3.CheckHealthResponse, error) {
	if w.health == nil {
		if h, ok := w.App.(appadapter.CheckHealthHandler); ok {
			return h.CheckHealth(ctx, req)
		}
		return healthResponse(pluginv3.CheckHealthResponse_HEALTH_STATUS_OK, "OK", nil), nil
	}
	info := &resource.RouteRequestInfo{}
	info.Namespace = req.GetNamespace()
	if p := req.GetParent(); p != nil {
		info.Plural = p.GetResource()
		info.Name = p.GetName()
		info.ResourceVersion = p.GetRv()
		info.Parent = p.GetRaw()
		if values := p.GetDecryptedSecureValues(); len(values) > 0 {
			info.DecryptedSecureValues = make(resource.DecryptedSecureValues, len(values))
			for k, v := range values {
				info.DecryptedSecureValues[k] = resource.RawSecureValue(v)
			}
		}
	}
	pc, err := pluginContext(info)
	if err != nil {
		return healthResponse(pluginv3.CheckHealthResponse_HEALTH_STATUS_ERROR, err.Error(), nil), nil
	}
	res, err := w.health.CheckHealth(ctx, &CheckHealthRequest{PluginContext: pc, Headers: req.GetHeaders()})
	if err != nil || res == nil {
		return nil, err
	}
	status := pluginv3.CheckHealthResponse_HEALTH_STATUS_UNSPECIFIED
	switch res.Status {
	case HealthStatusOk:
		status = pluginv3.CheckHealthResponse_HEALTH_STATUS_OK
	case HealthStatusError:
		status = pluginv3.CheckHealthResponse_HEALTH_STATUS_ERROR
	case HealthStatusUnknown:
	}
	return healthResponse(status, res.Message, res.JSONDetails), nil
}

func healthResponse(status pluginv3.CheckHealthResponse_HealthStatus, message string, details []byte) *pluginv3.CheckHealthResponse {
	return pluginv3.CheckHealthResponse_builder{Status: &status, Message: &message, JsonDetails: details}.Build()
}

func (w *wrapped) serveResource(ctx context.Context, rw http.ResponseWriter, info *resource.RouteRequestInfo, path, query, method string, header http.Header, body []byte) {
	pc, err := pluginContext(info)
	if err != nil {
		http.Error(rw, err.Error(), http.StatusBadRequest)
		return
	}
	u := path
	if query != "" {
		u += "?" + query
	}
	sender := &responseSender{rw: rw}
	err = w.resources.CallResource(ctx, &CallResourceRequest{
		PluginContext: pc,
		Path:          path,
		Method:        method,
		URL:           u,
		Headers:       headerMap(header),
		Body:          body,
	}, sender)
	if err != nil && !sender.sent {
		http.Error(rw, err.Error(), http.StatusInternalServerError)
	}
}

// pluginContext rebuilds the v2 PluginContext from a route's request info, whose parent is the
// app settings object ({"apiVersion", "metadata", "spec": {"enabled", "jsonData"}, "secure"}).
func pluginContext(info *resource.RouteRequestInfo) (PluginContext, error) {
	if info == nil {
		return PluginContext{}, nil
	}
	pc := PluginContext{PluginID: info.Group, Namespace: info.Namespace}
	if len(info.Parent) == 0 {
		return pc, nil
	}
	var settings struct {
		APIVersion string `json:"apiVersion"`
		Metadata   struct {
			ResourceVersion string `json:"resourceVersion"`
		} `json:"metadata"`
		Spec struct {
			JSONData json.RawMessage `json:"jsonData"`
		} `json:"spec"`
	}
	if err := json.Unmarshal(info.Parent, &settings); err != nil {
		return pc, fmt.Errorf("decode app settings: %w", err)
	}
	if pc.PluginID == "" {
		if group, _, ok := strings.Cut(settings.APIVersion, "/"); ok {
			pc.PluginID = group
		}
	}
	rv := info.ResourceVersion
	if rv == "" {
		rv = settings.Metadata.ResourceVersion
	}
	pc.AppInstanceSettings = &AppInstanceSettings{
		JSONData:                settings.Spec.JSONData,
		DecryptedSecureJSONData: make(map[string]string, len(info.DecryptedSecureValues)),
		APIVersion:              settings.APIVersion,
		ResourceVersion:         rv,
	}
	if len(pc.AppInstanceSettings.JSONData) == 0 {
		pc.AppInstanceSettings.JSONData = json.RawMessage("{}")
	}
	for k, v := range info.DecryptedSecureValues {
		pc.AppInstanceSettings.DecryptedSecureJSONData[k] = string(v)
	}
	return pc, nil
}

func isSettings(plural, name string) bool {
	return plural == settingsResource && name == settingsName
}

// resourcesSubpath returns the path below /app/instance/resources/ of a full route URL.
func resourcesSubpath(info *resource.RouteRequestInfo, urlPath string) (string, bool) {
	if info == nil || !isSettings(info.Plural, info.Name) {
		return "", false
	}
	const marker = "/" + settingsResource + "/" + settingsName + "/"
	_, rest, ok := strings.Cut(urlPath, marker)
	if !ok {
		return "", false
	}
	return trimResources(rest)
}

// trimResources strips the resources subresource from a route path.
func trimResources(p string) (string, bool) {
	p = strings.TrimPrefix(p, "/")
	if p == resourcesPath {
		return "", true
	}
	rest, ok := strings.CutPrefix(p, resourcesPath+"/")
	return rest, ok
}

// responseSender writes CallResourceResponses to an http.ResponseWriter.
type responseSender struct {
	rw   http.ResponseWriter
	sent bool
}

func (s *responseSender) Send(res *CallResourceResponse) error {
	if res == nil {
		return nil
	}
	if !s.sent {
		for k, v := range res.Headers {
			for _, value := range v {
				s.rw.Header().Add(k, value)
			}
		}
		status := res.Status
		if status == 0 {
			status = http.StatusOK
		}
		s.rw.WriteHeader(status)
		s.sent = true
	}
	if len(res.Body) > 0 {
		if _, err := io.Copy(s.rw, bytes.NewReader(res.Body)); err != nil {
			return err
		}
	}
	if f, ok := s.rw.(http.Flusher); ok {
		f.Flush()
	}
	return nil
}
