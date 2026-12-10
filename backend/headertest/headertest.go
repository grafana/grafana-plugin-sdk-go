// Package headertest provides a conformance suite for plugins that forward
// HTTP headers received from Grafana to their upstream service.
//
// The suite runs the real header forwarding handler middlewares used by Serve
// and Manage (backend.NewHeaderMiddleware and backend.NewAlertForwarderMiddleware)
// in front of the plugin's own data source, sends requests to an httptest
// upstream, and asserts on the headers that actually reach the wire.
//
// A plugin only needs to provide its instance factory, a function driving a
// query through the instance, and the jsonData that turns forwarding on:
//
//	func TestHeaderForwarding(t *testing.T) {
//		headertest.Run(t, headertest.Config{
//			Factory: NewDatasource,
//			Query: func(ctx context.Context, inst instancemgmt.Instance, req *backend.QueryDataRequest) error {
//				_, err := inst.(*Datasource).QueryData(ctx, req)
//				return err
//			},
//			OAuthPassThruJSONData: json.RawMessage(`{"oauthPassThru":true}`),
//			StripsAcceptEncoding:  true,
//			KeepCookiesJSONData:   json.RawMessage(`{"keepCookies":["session"]}`),
//			SupportsBasicAuth:     true,
//		})
//	}
//
// Cases that depend on how a plugin is built are opt-in, see
// StripsAcceptEncoding, GatesForwardingOnJSONData and SupportsBasicAuth.
package headertest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/backend/datasource"
	"github.com/grafana/grafana-plugin-sdk-go/backend/instancemgmt"
)

const (
	forwardedAuthorization = "Bearer forwarded-access-token"
	forwardedIDToken       = "forwarded-id-token"
	forwardedCookie        = "session=forwarded-session"
	basicAuthUser          = "basic-user"
	basicAuthPassword      = "basic-password"
)

// QueryDriver sends a query through the plugin instance created by Config.Factory.
// The request carries the PluginContext and the forwarded headers set by the suite.
// The plugin is expected to issue its upstream request with the context it is given.
//
// An error returned by the driver is not a test failure by itself, since the
// upstream used by the suite only answers with an empty JSON object. The suite
// asserts on the request the upstream received. The error is only reported
// when the upstream got no request at all.
type QueryDriver func(ctx context.Context, instance instancemgmt.Instance, req *backend.QueryDataRequest) error

// ResourceDriver sends a resource call through the plugin instance created by Config.Factory.
// See QueryDriver for how errors are treated.
type ResourceDriver func(ctx context.Context, instance instancemgmt.Instance, req *backend.CallResourceRequest, sender backend.CallResourceResponseSender) error

// Config configures Run.
type Config struct {
	// Factory creates the plugin instance, for example the plugin's NewDatasource.
	// The URL of the httptest upstream is set as DataSourceInstanceSettings.URL.
	Factory datasource.InstanceFactoryFunc

	// Query drives a query through the instance. Required.
	Query QueryDriver

	// Resource drives a resource call through the instance. If nil, the
	// CallResource case is skipped.
	Resource ResourceDriver

	// OAuthPassThruJSONData is the jsonData that makes the plugin forward the
	// Authorization header (the access token), for example
	// {"oauthPassThru":true}. The suite only checks the access token. It does
	// not require a plugin to forward X-Id-Token, and a plugin that does not
	// forward it passes.
	// If empty, the cases that need it are skipped.
	//
	OAuthPassThruJSONData json.RawMessage

	// StripsAcceptEncoding opts in to the Accept-Encoding case. Set it when the
	// plugin removes a forwarded Accept-Encoding header itself, for example with
	// an httpclient middleware that drops the header. The SDK does not strip an
	// unsupported Accept-Encoding, so a plugin that forwards headers must do it.
	// The case also needs OAuthPassThruJSONData, since that is what turns
	// forwarding on. If false, the case is skipped.
	StripsAcceptEncoding bool

	// KeepCookiesJSONData is the jsonData that makes the plugin forward the
	// Cookie header, for example {"keepCookies":["session"]}.
	// If empty, the Cookie case is skipped.
	KeepCookiesJSONData json.RawMessage

	// GatesForwardingOnJSONData opts in to the case that checks nothing is
	// forwarded when forwarding is off. Set it when the plugin itself turns
	// httpclient.Options.ForwardHTTPHeaders on or off from its jsonData.
	//
	// In Grafana it is the server that decides, from oauthPassThru and
	// keepCookies, whether Authorization, X-Id-Token and Cookie are sent to the
	// plugin at all. A plugin that always sets ForwardHTTPHeaders and relies on
	// that is correct, and should leave this false. If false, the case is skipped.
	GatesForwardingOnJSONData bool

	// DisabledJSONData is the jsonData with forwarding turned off. It is used by
	// the forwarding off case and by the FromAlert case. Defaults to {}.
	DisabledJSONData json.RawMessage

	// SupportsBasicAuth opts in to the cases that need the plugin to apply basic
	// auth from DataSourceInstanceSettings.BasicAuthUser and the
	// basicAuthPassword secure field. Leave it false for a data source that
	// authenticates some other way, for example with an API key. If false, the
	// basic auth precedence case and the alert basic auth case are skipped.
	SupportsBasicAuth bool

	// BasicAuthWins makes the suite expect that configured basic auth beats a
	// forwarded Authorization header. This is the behavior of an httpclient
	// built with the default middleware order. By default the suite expects the
	// forwarded header to win, which is what a plugin gets when it sets
	// httpclient.Options.ConfigureMiddleware to
	// httpclient.ConfigureBasicAuthAfterContextualMiddleware.
	// It needs SupportsBasicAuth.
	BasicAuthWins bool
}

// reporter is the subset of *testing.T used by the suite.
type reporter interface {
	assert.TestingT
	require.TestingT
	Helper()
	Cleanup(func())
	Skipf(format string, args ...any)
}

type testCase struct {
	name string
	run  func(t reporter, cfg Config)
}

// Run runs the header forwarding conformance suite as subtests of t.
func Run(t *testing.T, cfg Config) {
	t.Helper()
	checkConfig(t, cfg)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.run(t, cfg)
		})
	}
}

func checkConfig(t reporter, cfg Config) {
	t.Helper()
	require.NotNil(t, cfg.Factory, "headertest: Config.Factory is required")
	require.NotNil(t, cfg.Query, "headertest: Config.Query is required")
	require.False(t, cfg.BasicAuthWins && !cfg.SupportsBasicAuth, "headertest: Config.BasicAuthWins needs Config.SupportsBasicAuth")
}

var cases = []testCase{
	{"Authorization is forwarded with oauthPassThru", func(t reporter, cfg Config) {
		skipIfEmpty(t, cfg.OAuthPassThruJSONData, "OAuthPassThruJSONData")
		s := newScenario(t, cfg, cfg.OAuthPassThruJSONData, false)
		s.query(forwardedHeaders())

		got := s.lastRequest()
		assert.Equal(t, forwardedAuthorization, got.Get("Authorization"))
	}},
	{"Cookie is forwarded with keepCookies", func(t reporter, cfg Config) {
		skipIfEmpty(t, cfg.KeepCookiesJSONData, "KeepCookiesJSONData")
		s := newScenario(t, cfg, cfg.KeepCookiesJSONData, false)
		s.query(forwardedHeaders())

		assert.Equal(t, forwardedCookie, s.lastRequest().Get("Cookie"))
	}},
	{"Content-Type is forwarded on CallResource", func(t reporter, cfg Config) {
		if cfg.Resource == nil {
			t.Skipf("headertest: Config.Resource is not set")
		}
		skipIfEmpty(t, cfg.OAuthPassThruJSONData, "OAuthPassThruJSONData")
		s := newScenario(t, cfg, cfg.OAuthPassThruJSONData, false)
		s.callResource(map[string][]string{
			"Content-Type":  {"application/json"},
			"Authorization": {forwardedAuthorization},
		})

		got := s.lastRequest()
		assert.Equal(t, "application/json", got.Get("Content-Type"))
		assert.Equal(t, forwardedAuthorization, got.Get("Authorization"))
	}},
	// This case assumes the plugin turns forwarding on and off from jsonData,
	// see Config.GatesForwardingOnJSONData.
	{"nothing is forwarded when forwarding is off", func(t reporter, cfg Config) {
		if !cfg.GatesForwardingOnJSONData {
			t.Skipf("headertest: Config.GatesForwardingOnJSONData is not set")
		}
		s := newScenario(t, cfg, disabledJSONData(cfg), false)
		s.query(forwardedHeaders())

		got := s.lastRequest()
		assert.Empty(t, got.Get("Authorization"))
		assert.Empty(t, got.Get("X-Id-Token"))
		assert.Empty(t, got.Get("Cookie"))
	}},
	// The FromAlert marker is added by NewAlertForwarderMiddleware whether or not
	// the plugin forwards HTTP headers, so this case runs for every plugin.
	{"FromAlert marker is forwarded", func(t reporter, cfg Config) {
		s := newScenario(t, cfg, disabledJSONData(cfg), false)
		s.query(map[string]string{backend.FromAlertHeaderName: "true"})

		assert.Equal(t, "true", s.lastRequest().Get(backend.FromAlertHeaderName))
	}},
	{"forwarded Authorization versus configured basic auth", func(t reporter, cfg Config) {
		skipIfNoBasicAuth(t, cfg)
		skipIfEmpty(t, cfg.OAuthPassThruJSONData, "OAuthPassThruJSONData")
		s := newScenario(t, cfg, cfg.OAuthPassThruJSONData, true)
		s.query(forwardedHeaders())

		got := s.lastRequest()
		if cfg.BasicAuthWins {
			assertBasicAuth(t, got)
			return
		}
		assert.Equal(t, forwardedAuthorization, got.Get("Authorization"))
	}},
	// This case only checks that configured basic auth is still applied to an
	// alert request that carries no Authorization header, with forwarding on.
	// Precedence between a forwarded bearer and basic auth is covered by the
	// case above, and the FromAlert marker by its own case.
	{"alert request keeps basic auth", func(t reporter, cfg Config) {
		skipIfNoBasicAuth(t, cfg)
		skipIfEmpty(t, cfg.OAuthPassThruJSONData, "OAuthPassThruJSONData")
		s := newScenario(t, cfg, cfg.OAuthPassThruJSONData, true)
		s.query(map[string]string{backend.FromAlertHeaderName: "true"})

		assertBasicAuth(t, s.lastRequest())
	}},
	{"Accept-Encoding is not forwarded on QueryData", func(t reporter, cfg Config) {
		if !cfg.StripsAcceptEncoding {
			t.Skipf("headertest: Config.StripsAcceptEncoding is not set")
		}
		skipIfEmpty(t, cfg.OAuthPassThruJSONData, "OAuthPassThruJSONData")
		s := newScenario(t, cfg, cfg.OAuthPassThruJSONData, false)
		headers := forwardedHeaders()
		// The Go transport only decodes gzip, so an encoding that is forwarded
		// as is would leave the plugin with a body it cannot read.
		headers["Accept-Encoding"] = "br"
		s.query(headers)

		got := s.lastRequest()
		assert.NotContains(t, strings.ToLower(got.Get("Accept-Encoding")), "br")
	}},
}

func skipIfEmpty(t reporter, data json.RawMessage, name string) {
	t.Helper()
	if len(data) == 0 {
		t.Skipf("headertest: Config.%s is not set", name)
	}
}

func skipIfNoBasicAuth(t reporter, cfg Config) {
	t.Helper()
	if !cfg.SupportsBasicAuth {
		t.Skipf("headertest: Config.SupportsBasicAuth is not set")
	}
}

func disabledJSONData(cfg Config) json.RawMessage {
	if len(cfg.DisabledJSONData) == 0 {
		return json.RawMessage(`{}`)
	}
	return cfg.DisabledJSONData
}

func forwardedHeaders() map[string]string {
	return map[string]string{
		"Authorization": forwardedAuthorization,
		"X-Id-Token":    forwardedIDToken,
		"Cookie":        forwardedCookie,
	}
}

func assertBasicAuth(t reporter, got http.Header) {
	t.Helper()
	user, password, ok := (&http.Request{Header: got}).BasicAuth()
	require.True(t, ok, "expected basic auth, got Authorization %q", got.Get("Authorization"))
	assert.Equal(t, basicAuthUser, user)
	assert.Equal(t, basicAuthPassword, password)
}

// scenario is one plugin instance behind the real middleware chain and an upstream
// recording what it receives.
type scenario struct {
	t        reporter
	handler  backend.Handler
	pluginCx backend.PluginContext

	mu       sync.Mutex
	received []http.Header
	driveErr error
}

func newScenario(t reporter, cfg Config, jsonData json.RawMessage, basicAuth bool) *scenario {
	t.Helper()

	s := &scenario{t: t}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.received = append(s.received, r.Header.Clone())
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(upstream.Close)

	settings := backend.DataSourceInstanceSettings{
		ID:                      1,
		UID:                     "headertest",
		Name:                    "headertest",
		Type:                    "headertest",
		URL:                     upstream.URL,
		JSONData:                jsonData,
		DecryptedSecureJSONData: map[string]string{},
	}
	if basicAuth {
		settings.BasicAuthEnabled = true
		settings.BasicAuthUser = basicAuthUser
		settings.DecryptedSecureJSONData["basicAuthPassword"] = basicAuthPassword
	}
	s.pluginCx = backend.PluginContext{
		PluginID:                   "headertest",
		DataSourceInstanceSettings: &settings,
	}

	im := datasource.NewInstanceManager(cfg.Factory)
	final := backend.Handlers{
		QueryDataHandler: backend.QueryDataHandlerFunc(func(ctx context.Context, req *backend.QueryDataRequest) (*backend.QueryDataResponse, error) {
			inst, err := im.Get(ctx, req.PluginContext)
			if err != nil {
				return nil, err
			}
			s.setDriveErr(cfg.Query(ctx, inst, req))
			return backend.NewQueryDataResponse(), nil
		}),
		CallResourceHandler: backend.CallResourceHandlerFunc(func(ctx context.Context, req *backend.CallResourceRequest, sender backend.CallResourceResponseSender) error {
			inst, err := im.Get(ctx, req.PluginContext)
			if err != nil {
				return err
			}
			s.setDriveErr(cfg.Resource(ctx, inst, req, sender))
			return nil
		}),
	}
	h, err := backend.HandlerFromMiddlewares(final, backend.NewHeaderMiddleware(), backend.NewAlertForwarderMiddleware())
	require.NoError(t, err)
	s.handler = h

	return s
}

func (s *scenario) setDriveErr(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.driveErr = err
}

func (s *scenario) query(headers map[string]string) {
	s.t.Helper()
	req := &backend.QueryDataRequest{
		PluginContext: s.pluginCx,
		Queries:       []backend.DataQuery{{RefID: "A", QueryType: "test"}},
	}
	req.Headers = map[string]string{}
	for k, v := range headers {
		switch k {
		case backend.OAuthIdentityTokenHeaderName, backend.OAuthIdentityIDTokenHeaderName, backend.CookiesHeaderName, backend.FromAlertHeaderName:
			// Grafana sends these under their own names.
			req.Headers[k] = v
		default:
			req.SetHTTPHeader(k, v)
		}
	}
	_, err := s.handler.QueryData(context.Background(), req)
	require.NoError(s.t, err)
}

func (s *scenario) callResource(headers map[string][]string) {
	s.t.Helper()
	req := &backend.CallResourceRequest{
		PluginContext: s.pluginCx,
		Method:        http.MethodPost,
		Path:          "resource",
		URL:           "resource",
		Headers:       headers,
		Body:          []byte(`{}`),
	}
	err := s.handler.CallResource(context.Background(), req, backend.CallResourceResponseSenderFunc(func(*backend.CallResourceResponse) error {
		return nil
	}))
	require.NoError(s.t, err)
}

// lastRequest returns the headers of the last request the upstream received.
func (s *scenario) lastRequest() http.Header {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.received) == 0 && s.driveErr != nil {
		require.NotEmpty(s.t, s.received, "the plugin did not send a request to the upstream URL in DataSourceInstanceSettings.URL, the driver returned: %v", s.driveErr)
	}
	require.NotEmpty(s.t, s.received, "the plugin did not send a request to the upstream URL in DataSourceInstanceSettings.URL")
	return s.received[len(s.received)-1]
}
