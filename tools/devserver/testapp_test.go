package devserver

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/common/expfmt"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"

	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/testapp"
)

// testAppRequests is the test app's requests directory.
var testAppRequests = filepath.Join("..", "..", "testapp", DefaultRequestsDir)

// TestTestAppRequestFiles sends each of the test app's request files to the test app through the
// dev server, and checks that each call succeeds. It keeps the files working as examples, and is
// a first step to running request files as tests.
func TestTestAppRequestFiles(t *testing.T) {
	files, err := readRequestFiles(testAppRequests)
	require.NoError(t, err)
	require.True(t, files.Exists)
	for _, kind := range requestKinds {
		require.NotEmpty(t, files.Files[kind], "the test app has a %s file", kind)
		for _, f := range files.Files[kind] {
			require.Empty(t, f.Error, f.Path)
		}
	}

	setup, err := plugin.ConfigureDefaults(testapp.Configure)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, setup.Close()) })

	reqAuth := auth.NewRequestAuthenticator(auth.Settings{InsecureSkipAuthentication: true})
	server := grpc.NewServer(
		grpc.ChainUnaryInterceptor(reqAuth.UnaryServerInterceptor()),
		grpc.ChainStreamInterceptor(reqAuth.StreamServerInterceptor()),
	)
	registerTestServices(server, setup.Handlers, testAppDiagnostics{health: setup.Handlers.CheckHealth})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)

	s, err := New(listener.Addr().String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	// The files' optional variables take their defaults, and none is required.
	s.renderer = renderer{environ: func() []string { return nil }}
	hs := newHTTPServer(t, s)

	streaming := map[string]bool{"query": true, "route": true}
	send := func(t *testing.T, kind string, request, token requestFile) {
		t.Helper()
		body, err := json.Marshal(map[string]jsontext.Value{
			"request":     jsontext.Value(request.Content),
			"accessToken": jsontext.Value(token.Content),
		})
		require.NoError(t, err)
		if streaming[kind] {
			events := postStream(t, hs.URL+"/api/"+kind, string(body))
			result := events[len(events)-1].Result
			require.Equal(t, "OK", result.Code, result.Message)
			return
		}
		code, out := post(t, hs.URL+"/api/"+kind, string(body))
		require.Equal(t, http.StatusOK, code)
		require.Equal(t, "OK", out.Code, out.Message)
	}

	// Each request, with the first token, and each token, with a health check.
	tokens := files.Files["token"]
	// Metrics take no request file: the call has no input.
	t.Run("metrics", func(t *testing.T) {
		body, err := json.Marshal(map[string]jsontext.Value{"accessToken": jsontext.Value(tokens[0].Content)})
		require.NoError(t, err)
		code, out := post(t, hs.URL+"/api/metrics", string(body))
		require.Equal(t, http.StatusOK, code)
		require.Equal(t, "OK", out.Code, out.Message)
		require.Contains(t, out.Text, "testapp_ticker_ticks_total")
	})
	for _, kind := range []string{"health", "query", "route", "admission", "conversion"} {
		for _, f := range files.Files[kind] {
			t.Run(f.Path, func(t *testing.T) {
				t.Parallel()
				send(t, kind, f, tokens[0])
			})
		}
	}
	for _, token := range tokens {
		t.Run(token.Path, func(t *testing.T) {
			t.Parallel()
			send(t, "health", files.Files["health"][0], token)
		})
	}
}

// testAppDiagnostics serves the test app's health check, and the default Prometheus
// registry as a plugin process does.
type testAppDiagnostics struct {
	pluginproto.UnimplementedHealthServiceServer
	pluginproto.UnimplementedMetricsServiceServer
	health pluginproto.HealthServiceServer
}

func (testAppDiagnostics) CollectMetrics(context.Context, *pluginproto.CollectMetricsRequest) (*pluginproto.CollectMetricsResponse, error) {
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	for _, family := range families {
		if _, err := expfmt.MetricFamilyToText(&buf, family); err != nil {
			return nil, err
		}
	}
	return pluginproto.CollectMetricsResponse_builder{Metrics: buf.Bytes()}.Build(), nil
}

func (d testAppDiagnostics) CheckHealth(ctx context.Context, req *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
	return d.health.CheckHealth(ctx, req)
}
