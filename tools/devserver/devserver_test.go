package devserver

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/grafana/authlib/types"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"

	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
)

// fakeDiagnostics records the identity each health check is called with.
type fakeDiagnostics struct {
	pluginproto.UnimplementedHealthServiceServer
	pluginproto.UnimplementedMetricsServiceServer
	calls chan types.AuthInfo
}

// describeResource describes the resource a health check got: "ok in {namespace}", then the rest.
func describeResource(s *pluginproto.ResourceObject) string {
	return fmt.Sprintf("ok in %s: %s/%s %s %s rv %q, %s", s.GetNamespace(),
		s.GetGroup(), s.GetVersion(), s.GetKind(), s.GetName(), s.GetRv(), s.GetRaw())
}

func (f *fakeDiagnostics) CheckHealth(ctx context.Context, req *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
	info, _ := types.AuthInfoFrom(ctx)
	f.calls <- info
	return pluginproto.CheckHealthResponse_builder{
		Status:      pluginproto.CheckHealthResponse_HEALTH_STATUS_OK.Enum(),
		Message:     new(describeResource(req.GetResource())),
		JsonDetails: []byte(`{"checked":true}`),
	}.Build(), nil
}

const testMetrics = "# HELP up Whether the plugin is up.\n# TYPE up gauge\nup 1\n"

func (f *fakeDiagnostics) CollectMetrics(ctx context.Context, _ *pluginproto.CollectMetricsRequest) (*pluginproto.CollectMetricsResponse, error) {
	info, _ := types.AuthInfoFrom(ctx)
	f.calls <- info
	return pluginproto.CollectMetricsResponse_builder{
		Metrics: []byte(testMetrics),
	}.Build(), nil
}

// startPlugin serves diagnostics the way plugin.Run does in server mode with
// GF_PLUGIN_INSECURE_SKIP_AUTHENTICATION=true, and returns its address.
func startPlugin(t *testing.T, diagnostics *fakeDiagnostics) string {
	t.Helper()
	return startPluginWith(t, plugin.Handlers{}, diagnostics)
}

// startPluginWith serves handlers as startPlugin does.
func startPluginWith(t *testing.T, handlers plugin.Handlers, diagnostics testDiagnosticsServer, opts ...grpc.ServerOption) string {
	t.Helper()
	reqAuth := auth.NewRequestAuthenticator(auth.Settings{InsecureSkipAuthentication: true})
	server := grpc.NewServer(append([]grpc.ServerOption{
		grpc.ChainUnaryInterceptor(reqAuth.UnaryServerInterceptor()),
		grpc.ChainStreamInterceptor(reqAuth.StreamServerInterceptor()),
	}, opts...)...)
	registerTestServices(server, handlers, diagnostics)
	healthServer := health.NewServer()
	healthServer.SetServingStatus(healthService, healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(server, healthServer)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	return listener.Addr().String()
}

func newTestServer(t *testing.T, pluginAddress string) *httptest.Server {
	t.Helper()
	return newTestServerWith(t, pluginAddress)
}

func newTestServerWith(t *testing.T, pluginAddress string, opts ...Option) *httptest.Server {
	t.Helper()
	s, err := New(pluginAddress, opts...)
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	return newHTTPServer(t, s)
}

func newHTTPServer(t *testing.T, s *Server) *httptest.Server {
	t.Helper()
	hs := httptest.NewServer(s.Handler())
	t.Cleanup(hs.Close)
	return hs
}

func get[T any](t *testing.T, url string) T {
	t.Helper()
	res, err := http.Get(url) //nolint:gosec,noctx
	require.NoError(t, err)
	defer res.Body.Close() //nolint:errcheck
	require.Equal(t, http.StatusOK, res.StatusCode)
	var out T
	require.NoError(t, json.UnmarshalRead(res.Body, &out))
	return out
}

func postHealth(t *testing.T, url, body string) (int, callResponse) {
	t.Helper()
	return post(t, url+"/api/health", body)
}

func post(t *testing.T, url, body string) (int, callResponse) {
	t.Helper()
	res, err := http.Post(url, "application/json", strings.NewReader(body)) //nolint:gosec,noctx
	require.NoError(t, err)
	defer res.Body.Close() //nolint:errcheck
	var out callResponse
	if res.StatusCode == http.StatusOK {
		require.NoError(t, json.UnmarshalRead(res.Body, &out))
	}
	return res.StatusCode, out
}

func TestStatus(t *testing.T) {
	t.Run("serving", func(t *testing.T) {
		addr := startPlugin(t, &fakeDiagnostics{calls: make(chan types.AuthInfo, 1)})
		hs := newTestServer(t, addr)
		st := get[statusResponse](t, hs.URL+"/api/status")
		require.Equal(t, "SERVING", st.State)
		require.Equal(t, addr, st.PluginAddress)
	})
	t.Run("not ready", func(t *testing.T) {
		server := grpc.NewServer()
		healthServer := health.NewServer()
		healthServer.SetServingStatus(healthService, healthpb.HealthCheckResponse_NOT_SERVING)
		healthpb.RegisterHealthServer(server, healthServer)
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		go func() { _ = server.Serve(listener) }()
		t.Cleanup(server.Stop)

		admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			require.Equal(t, "/readyz", r.URL.Path)
			http.Error(w, "api-access (example-app): GF_API_ACCESS_CAP_TOKEN is not set", http.StatusServiceUnavailable)
		}))
		t.Cleanup(admin.Close)
		hs := newTestServerWith(t, listener.Addr().String(), WithPluginAdminAddress(strings.TrimPrefix(admin.URL, "http://")))
		st := get[statusResponse](t, hs.URL+"/api/status")
		require.Equal(t, "NOT_READY", st.State)
		require.Equal(t, "api-access (example-app): GF_API_ACCESS_CAP_TOKEN is not set", st.NotReady)

		t.Run("without an admin address", func(t *testing.T) {
			hs := newTestServer(t, listener.Addr().String())
			st := get[statusResponse](t, hs.URL+"/api/status")
			require.Equal(t, "NOT_SERVING", st.State)
			require.Empty(t, st.NotReady)
		})

		_, err = New(listener.Addr().String(), WithPluginAdminAddress("192.168.1.2:7702"))
		require.Error(t, err, "the admin address is a loopback address")
	})

	t.Run("unreachable", func(t *testing.T) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		addr := listener.Addr().String()
		require.NoError(t, listener.Close())
		hs := newTestServer(t, addr)
		st := get[statusResponse](t, hs.URL+"/api/status")
		require.Equal(t, "UNREACHABLE", st.State)
		require.NotEmpty(t, st.Error)
	})
}

func TestCheckHealth(t *testing.T) {
	diagnostics := &fakeDiagnostics{calls: make(chan types.AuthInfo, 1)}
	hs := newTestServer(t, startPlugin(t, diagnostics))
	defaults := get[defaultsResponse](t, hs.URL+"/api/defaults")

	t.Run("default token", func(t *testing.T) {
		code, out := postHealth(t, hs.URL, `{"accessToken":`+string(defaults.AccessToken)+`}`)
		require.Equal(t, http.StatusOK, code)
		require.Equal(t, "OK", out.Code, out.Message)
		require.NotEmpty(t, out.AccessToken)
		require.JSONEq(t, `{"checked":true}`, string(out.Details))
		require.Contains(t, string(out.Response), `"HEALTH_STATUS_OK"`)
		require.Contains(t, string(out.Response), `"ok in : `, "the plugin as a whole: no resource")
		require.NotContains(t, string(out.Response), "null", "unset fields are left out")

		info := <-diagnostics.calls
		require.NotNil(t, info, "the plugin gets the identity the token claims")
		require.Equal(t, "admin", info.GetUsername())
		require.Equal(t, "default", info.GetNamespace())
	})

	t.Run("edited claims", func(t *testing.T) {
		claims := `{"sub":"access-policy:grafana","namespace":"stacks-9","act":{"sub":"user:42","identifier":"42","type":"user","username":"alice"}}`
		_, out := postHealth(t, hs.URL, `{"request":{},"accessToken":`+claims+`}`)
		require.Equal(t, "OK", out.Code, out.Message)
		info := <-diagnostics.calls
		require.Equal(t, "alice", info.GetUsername())
		require.Equal(t, "stacks-9", info.GetNamespace())
	})

	t.Run("no token", func(t *testing.T) {
		_, out := postHealth(t, hs.URL, `{"request":{},"accessToken":null}`)
		require.Equal(t, "OK", out.Code, out.Message)
		require.Empty(t, out.AccessToken)
		require.Nil(t, <-diagnostics.calls, "a request without a token has no identity")
	})

	t.Run("expired token", func(t *testing.T) {
		_, out := postHealth(t, hs.URL, `{"accessToken":{"sub":"user:1","exp":1}}`)
		require.Equal(t, "Unauthenticated", out.Code)
		require.Empty(t, diagnostics.calls, "rejected requests do not reach the plugin's handler")
	})

	t.Run("invalid input", func(t *testing.T) {
		for _, body := range []string{
			`{"accessToken":[1]}`,
			`{"accessToken":"a string"}`,
			`{"request":{"unknownField":1}}`,
			`{"request":{"resource":[1]}}`,
			`{"request":{"resource":{"name":"instance"}}}`,
			`not json`,
		} {
			code, _ := postHealth(t, hs.URL, body)
			require.Equal(t, http.StatusBadRequest, code, body)
		}
	})
}

func TestCollectMetrics(t *testing.T) {
	diagnostics := &fakeDiagnostics{calls: make(chan types.AuthInfo, 1)}
	hs := newTestServer(t, startPlugin(t, diagnostics))

	t.Run("with a token", func(t *testing.T) {
		claims := `{"sub":"access-policy:grafana","namespace":"*","act":{"sub":"user:1","identifier":"1","type":"user","username":"admin"}}`
		code, out := post(t, hs.URL+"/api/metrics", `{"accessToken":`+claims+`}`)
		require.Equal(t, http.StatusOK, code)
		require.Equal(t, "OK", out.Code, out.Message)
		require.Equal(t, testMetrics, out.Text)
		require.Empty(t, out.Response, "the metrics are in text, not base64 in the response")
		require.NotEmpty(t, out.AccessToken)
		info := <-diagnostics.calls
		require.NotNil(t, info)
		require.Equal(t, "admin", info.GetUsername())
	})

	t.Run("no token", func(t *testing.T) {
		_, out := post(t, hs.URL+"/api/metrics", `{}`)
		require.Equal(t, "OK", out.Code, out.Message)
		require.Equal(t, testMetrics, out.Text)
		require.Nil(t, <-diagnostics.calls)
	})

	t.Run("invalid token", func(t *testing.T) {
		code, _ := post(t, hs.URL+"/api/metrics", `{"accessToken":[]}`)
		require.Equal(t, http.StatusBadRequest, code)
	})
}

func TestUnreachableCallReportsStatus(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := listener.Addr().String()
	require.NoError(t, listener.Close())
	hs := newTestServer(t, addr)
	code, out := postHealth(t, hs.URL, `{}`)
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, "Unavailable", out.Code)
}

func TestServesUI(t *testing.T) {
	hs := newTestServer(t, "localhost:1")
	res, err := http.Get(hs.URL + "/") //nolint:noctx
	require.NoError(t, err)
	defer res.Body.Close() //nolint:errcheck
	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, res.StatusCode)
	require.Contains(t, string(body), `<div id="root">`)
}

func TestCheckLoopback(t *testing.T) {
	for _, addr := range []string{"localhost:7700", "127.0.0.1:7700", "[::1]:7700"} {
		require.NoError(t, CheckLoopback(addr), addr)
	}
	for _, addr := range []string{":7700", "0.0.0.0:7700", "192.168.1.2:7700", "example.com:7700", "localhost"} {
		require.Error(t, CheckLoopback(addr), addr)
	}
	_, err := New("0.0.0.0:7701")
	require.Error(t, err)
}

func TestNoCache(t *testing.T) {
	hs := newTestServer(t, startPlugin(t, &fakeDiagnostics{calls: make(chan types.AuthInfo, 1)}))
	for _, path := range []string{"/", "/assets/index.js", "/api/files", "/api/defaults"} {
		res, err := http.Get(hs.URL + path) //nolint:noctx
		require.NoError(t, err)
		_ = res.Body.Close()
		require.Equal(t, http.StatusOK, res.StatusCode, path)
		require.Equal(t, "no-store", res.Header.Get("Cache-Control"), path)
	}
}

// registerTestServices registers fixtures directly against the generated protocol.
func registerTestServices(server *grpc.Server, handlers plugin.Handlers, diagnostics testDiagnosticsServer) {
	if handlers.Admission != nil {
		pluginproto.RegisterAdmissionServiceServer(server, handlers.Admission)
	}
	if handlers.Conversion != nil {
		pluginproto.RegisterConversionServiceServer(server, handlers.Conversion)
	}
	if handlers.CallRoute != nil {
		pluginproto.RegisterRouteServiceServer(server, handlers.CallRoute)
	}
	if handlers.QueryChunkedData != nil {
		pluginproto.RegisterDataServiceServer(server, handlers.QueryChunkedData)
	}
	if diagnostics != nil {
		pluginproto.RegisterHealthServiceServer(server, diagnostics)
		pluginproto.RegisterMetricsServiceServer(server, diagnostics)
	}
}

type testDiagnosticsServer interface {
	pluginproto.HealthServiceServer
	pluginproto.MetricsServiceServer
}
