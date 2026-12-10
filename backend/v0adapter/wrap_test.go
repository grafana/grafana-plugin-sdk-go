package v0adapter

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	pluginv3 "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv3"
	"github.com/grafana/grafana-plugin-sdk-go/v3/health"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin/appadapter"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

type baseApp struct {
	routed []string
}

func (*baseApp) HealthChecks() []health.Check                          { return nil }
func (*baseApp) Validate(context.Context, *app.AdmissionRequest) error { return nil }
func (*baseApp) Mutate(context.Context, *app.AdmissionRequest) (*app.MutatingResponse, error) {
	return nil, app.ErrNotImplemented
}
func (*baseApp) Convert(context.Context, app.ConversionRequest) (*app.RawObject, error) {
	return nil, app.ErrNotImplemented
}
func (a *baseApp) CallCustomRoute(_ context.Context, w app.CustomRouteResponseWriter, req *app.CustomRouteRequest) error {
	a.routed = append(a.routed, req.Path)
	w.WriteHeader(http.StatusTeapot)
	return nil
}
func (*baseApp) ManagedKinds() []resource.Kind { return nil }
func (*baseApp) Runner() app.Runnable          { return nil }

type handlerApp struct {
	baseApp
}

func (a *handlerApp) ProvideRouteHandler() (http.Handler, error) {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.routed = append(a.routed, r.URL.Path)
		w.WriteHeader(http.StatusTeapot)
	}), nil
}

const settingsJSON = `{"apiVersion":"my-app/v0alpha1","kind":"Settings","metadata":{"name":"instance","namespace":"stacks-1","resourceVersion":"42"},"spec":{"enabled":true,"jsonData":{"message":"hi"}}}`

func settingsInfo() *resource.RouteRequestInfo {
	info := &resource.RouteRequestInfo{
		ResourceVersion:       "42",
		Parent:                json.RawMessage(settingsJSON),
		DecryptedSecureValues: resource.DecryptedSecureValues{"apiKey": "test-value"},
	}
	info.FullIdentifier = resource.FullIdentifier{Group: "my-app", Version: "v0alpha1", Namespace: "stacks-1", Plural: "app", Name: "instance"}
	return info
}

// echoResources records the request and answers with its path.
type echoResources struct {
	got *CallResourceRequest
}

func (e *echoResources) CallResource(_ context.Context, req *CallResourceRequest, sender CallResourceResponseSender) error {
	e.got = req
	return sender.Send(&CallResourceResponse{Status: http.StatusOK, Headers: map[string][]string{"X-Path": {req.Path}}, Body: []byte("ok:" + req.URL)})
}

func requireSettingsContext(t *testing.T, pc PluginContext) {
	t.Helper()
	require.Equal(t, "my-app", pc.PluginID)
	require.Equal(t, "stacks-1", pc.Namespace)
	require.NotNil(t, pc.AppInstanceSettings)
	require.JSONEq(t, `{"message":"hi"}`, string(pc.AppInstanceSettings.JSONData))
	require.Equal(t, map[string]string{"apiKey": "test-value"}, pc.AppInstanceSettings.DecryptedSecureJSONData)
	require.Equal(t, "my-app/v0alpha1", pc.AppInstanceSettings.APIVersion)
	require.Equal(t, "42", pc.AppInstanceSettings.ResourceVersion)
}

func TestWrapCallCustomRoute(t *testing.T) {
	base := &baseApp{}
	res := &echoResources{}
	a := Wrap(base, Options{CallResourceHandler: res})

	h, err := a.(app.RouteHandlerProvider).ProvideRouteHandler()
	require.NoError(t, err)
	require.Nil(t, h, "without a wrapped handler, routes go through CallCustomRoute")

	info := settingsInfo()
	ctx := resource.WithRouteRequestInfo(context.Background(), info)
	u, _ := url.Parse("/apis/my-app/v0alpha1/namespaces/stacks-1/app/instance/resources/clients?folder=f1")
	rec := httptest.NewRecorder()
	err = a.CallCustomRoute(ctx, rec, &app.CustomRouteRequest{
		ResourceIdentifier: info.FullIdentifier,
		Path:               "resources/clients",
		URL:                u,
		Method:             http.MethodPost,
		Headers:            http.Header{"X-Test": {"yes"}},
		Body:               io.NopCloser(strings.NewReader("payload")),
	})
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "ok:clients?folder=f1", rec.Body.String())
	require.Equal(t, "clients", rec.Header().Get("X-Path"))

	require.Equal(t, "clients", res.got.Path)
	require.Equal(t, http.MethodPost, res.got.Method)
	require.Equal(t, []string{"yes"}, res.got.Headers["X-Test"])
	require.Equal(t, "payload", string(res.got.Body))
	requireSettingsContext(t, res.got.PluginContext)

	// Other routes reach the wrapped app.
	rec = httptest.NewRecorder()
	require.NoError(t, a.CallCustomRoute(ctx, rec, &app.CustomRouteRequest{ResourceIdentifier: info.FullIdentifier, Path: "health"}))
	require.Equal(t, http.StatusTeapot, rec.Code)
	require.Equal(t, []string{"health"}, base.routed)
}

func TestWrapRouteHandler(t *testing.T) {
	base := &handlerApp{}
	res := &echoResources{}
	h, err := Wrap(base, Options{CallResourceHandler: res}).(app.RouteHandlerProvider).ProvideRouteHandler()
	require.NoError(t, err)
	require.NotNil(t, h)

	ctx := resource.WithRouteRequestInfo(context.Background(), settingsInfo())
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/apis/my-app/v0alpha1/namespaces/stacks-1/app/instance/resources?x=1", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "ok:?x=1", rec.Body.String())
	require.Empty(t, res.got.Path)
	requireSettingsContext(t, res.got.PluginContext)

	req = httptest.NewRequestWithContext(ctx, http.MethodGet, "/apis/my-app/v0alpha1/namespaces/stacks-1/things", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Equal(t, http.StatusTeapot, rec.Code)
	require.Equal(t, []string{"/apis/my-app/v0alpha1/namespaces/stacks-1/things"}, base.routed)
}

func TestHTTPResources(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /clients", func(w http.ResponseWriter, r *http.Request) {
		pc := PluginContextFromContext(r.Context())
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]string{"ns": pc.Namespace, "folder": r.URL.Query().Get("folder")})
	})
	a := Wrap(&baseApp{}, Options{CallResourceHandler: HTTPResources(mux)})
	info := settingsInfo()
	ctx := resource.WithRouteRequestInfo(context.Background(), info)
	u, _ := url.Parse("/apis/my-app/v0alpha1/namespaces/stacks-1/app/instance/resources/clients?folder=f1")
	rec := httptest.NewRecorder()
	require.NoError(t, a.CallCustomRoute(ctx, rec, &app.CustomRouteRequest{ResourceIdentifier: info.FullIdentifier, Path: "resources/clients", URL: u, Method: http.MethodGet}))
	require.Equal(t, http.StatusCreated, rec.Code)
	require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	require.JSONEq(t, `{"ns":"stacks-1","folder":"f1"}`, rec.Body.String())
}

func TestWrapCallResourceError(t *testing.T) {
	a := Wrap(&baseApp{}, Options{CallResourceHandler: CallResourceHandlerFunc(func(context.Context, *CallResourceRequest, CallResourceResponseSender) error {
		return errors.New("boom")
	})})
	info := settingsInfo()
	rec := httptest.NewRecorder()
	require.NoError(t, a.CallCustomRoute(resource.WithRouteRequestInfo(context.Background(), info), rec,
		&app.CustomRouteRequest{ResourceIdentifier: info.FullIdentifier, Path: "resources/x"}))
	require.Equal(t, http.StatusInternalServerError, rec.Code)
}

func TestWrapCheckHealth(t *testing.T) {
	var got *CheckHealthRequest
	a := Wrap(&baseApp{}, Options{CheckHealthHandler: CheckHealthHandlerFunc(func(_ context.Context, req *CheckHealthRequest) (*CheckHealthResult, error) {
		got = req
		return &CheckHealthResult{Status: HealthStatusError, Message: "bad settings"}, nil
	})})
	res, err := a.(appadapter.CheckHealthHandler).CheckHealth(context.Background(), pluginv3.CheckHealthRequest_builder{
		Headers: map[string]*pluginv3.StringList{"X-Test": pluginv3.StringList_builder{Values: []string{"yes", "again"}}.Build()},
		Resource: pluginv3.ResourceObject_builder{
			Group: new("my-app"), Version: new("v0alpha1"), Kind: new("Settings"),
			Namespace: new("stacks-1"), Name: new("instance"), Rv: new("42"), Raw: []byte(settingsJSON),
		}.Build(),
	}.Build())
	require.NoError(t, err)
	require.Equal(t, pluginv3.CheckHealthResponse_HEALTH_STATUS_ERROR, res.GetStatus())
	require.Equal(t, "bad settings", res.GetMessage())
	require.Equal(t, "yes, again", got.Headers["X-Test"])
	// The settings object carries no decrypted secure values.
	pc := got.PluginContext
	require.Equal(t, "my-app", pc.PluginID)
	require.Equal(t, "stacks-1", pc.Namespace)
	require.NotNil(t, pc.AppInstanceSettings)
	require.JSONEq(t, `{"message":"hi"}`, string(pc.AppInstanceSettings.JSONData))
	require.Empty(t, pc.AppInstanceSettings.DecryptedSecureJSONData)
	require.Equal(t, "42", pc.AppInstanceSettings.ResourceVersion)

	// Without a handler, a health check passes.
	res, err = Wrap(&baseApp{}, Options{}).(appadapter.CheckHealthHandler).CheckHealth(context.Background(), &pluginv3.CheckHealthRequest{})
	require.NoError(t, err)
	require.Equal(t, pluginv3.CheckHealthResponse_HEALTH_STATUS_OK, res.GetStatus())
}
