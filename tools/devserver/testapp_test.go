package devserver

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"maps"
	"net"
	"net/http"
	"path/filepath"
	"slices"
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

// The test app's requests and resources directories, and its plugin manifest.
var (
	testAppRequests  = filepath.Join("..", "..", "testapp", DefaultRequestsDir)
	testAppResources = filepath.Join("..", "..", "testapp", DefaultResourcesDir)
	testAppManifest  = filepath.Join("..", "..", "testapp", "pkg", "plugin.api.json")
)

// TestTestAppRequestFiles sends each of the test app's request files to the test app through the
// dev server, with its saved resources, and checks that each call succeeds. The HTTP requests go
// through POST /api/http and /apis. It keeps the files working as examples, and is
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

	s, err := New(listener.Addr().String(), WithRequestsDir(testAppRequests), WithResourcesDir(testAppResources), WithManifestFile(testAppManifest))
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	// The files' optional variables take their defaults, and none is required.
	s.renderer = renderer{environ: func() []string { return nil }}
	hs := newHTTPServer(t, s)

	send := func(t *testing.T, kind string, request, token requestFile) {
		t.Helper()
		body, err := json.Marshal(map[string]jsontext.Value{
			"request":     jsontext.Value(request.Content),
			"accessToken": jsontext.Value(token.Content),
		})
		require.NoError(t, err)
		if kind == "http" {
			events := postStream(t, hs.URL+"/api/http", string(body))
			result := events[len(events)-1].Result
			require.Equal(t, "OK", result.Code, result.Message)
			if events[0].Call.Call == "route" {
				var first routeChunk
				require.NoError(t, unmarshalChunk(events[1], &first))
				require.Less(t, first.Code, int32(400), first.Body)
			}
			return
		}
		code, out := post(t, hs.URL+"/api/"+kind, string(body))
		require.Equal(t, http.StatusOK, code)
		require.Equal(t, "OK", out.Code, out.Message)
	}

	// Each request, with the first token, and each token, with a health check.
	tokens := files.Files["token"]
	// Plugin health and metrics take no request file: the calls have no input.
	for _, call := range []string{"health", "metrics"} {
		t.Run(call, func(t *testing.T) {
			body, err := json.Marshal(map[string]jsontext.Value{"accessToken": jsontext.Value(tokens[0].Content)})
			require.NoError(t, err)
			code, out := post(t, hs.URL+"/api/"+call, string(body))
			require.Equal(t, http.StatusOK, code)
			require.Equal(t, "OK", out.Code, out.Message)
			if call == "metrics" {
				require.Contains(t, out.Text, "testapp_ticker_ticks_total")
			}
		})
	}
	for _, kind := range []string{"http", "admission", "conversion"} {
		for _, f := range files.Files[kind] {
			t.Run(f.Path, func(t *testing.T) {
				t.Parallel()
				send(t, kind, f, tokens[0])
			})
		}
	}
	health := files.Files["http"][slices.IndexFunc(files.Files["http"], func(f requestFile) bool { return f.Name == "default" })]
	for _, token := range tokens {
		t.Run(token.Path, func(t *testing.T) {
			t.Parallel()
			send(t, "http", health, token)
		})
	}

	// /apis answers as Grafana does, with the token in token/default.json.
	t.Run("apis", func(t *testing.T) {
		for _, f := range files.Files["http"] {
			rendered, err := s.renderer.render(jsontext.Value(f.Content))
			require.NoError(t, err)
			var req httpRequest
			require.NoError(t, json.Unmarshal(rendered, &req))
			in, err := req.incoming()
			require.NoError(t, err)
			t.Run(f.Name, func(t *testing.T) {
				t.Parallel()
				r, err := http.NewRequestWithContext(t.Context(), in.method, hs.URL+in.path, bytes.NewReader(in.body))
				require.NoError(t, err)
				maps.Copy(r.Header, in.headers)
				res, err := http.DefaultClient.Do(r)
				require.NoError(t, err)
				defer res.Body.Close() //nolint:errcheck
				out, err := io.ReadAll(res.Body)
				require.NoError(t, err)
				require.Less(t, res.StatusCode, 400, string(out))
			})
		}
	})

	t.Run("health results", func(t *testing.T) {
		var ok healthCheckResult
		getJSON(t, hs.URL+"/apis/testapp-app/v1/namespaces/default/app/instance/health", http.StatusOK, &ok)
		require.Equal(t, "OK", ok.Status, ok.Message)
		require.Equal(t, "testapp is working, called by admin, with an API token", ok.Message, "instance.json has a decrypted apiToken")
		var invalid healthCheckResult
		getJSON(t, hs.URL+"/apis/testapp-app/v1/namespaces/default/app/instance~invalid/health", http.StatusOK, &invalid)
		require.Equal(t, "ERROR", invalid.Status)
		require.Equal(t, "settings: retries must be 0 or more, not -1", invalid.Message)
	})

	t.Run("converted on read", func(t *testing.T) {
		var list struct {
			Kind  string `json:"kind"`
			Items []struct {
				APIVersion string `json:"apiVersion"`
				Spec       struct {
					Size string `json:"size"`
				} `json:"spec"`
			} `json:"items"`
		}
		getJSON(t, hs.URL+"/apis/testapp-app/v1/namespaces/default/widgets", http.StatusOK, &list)
		require.Equal(t, "WidgetList", list.Kind)
		require.Len(t, list.Items, 2)
		for _, item := range list.Items {
			require.Equal(t, "testapp-app/v1", item.APIVersion)
		}
		require.Equal(t, "small", list.Items[1].Spec.Size, "w2 is saved at v1alpha1 with size 5")
	})
}

// getJSON GETs url, checks the status code and decodes the body into v.
func getJSON(t *testing.T, url string, code int, v any) {
	t.Helper()
	res, err := http.Get(url) //nolint:gosec,noctx
	require.NoError(t, err)
	defer res.Body.Close() //nolint:errcheck
	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	require.Equal(t, code, res.StatusCode, string(body))
	require.NoError(t, json.Unmarshal(body, v), string(body))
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
