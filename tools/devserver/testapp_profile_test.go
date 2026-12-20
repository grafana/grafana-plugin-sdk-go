package devserver

import (
	"encoding/json/v2"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/pprof"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	otelpyroscope "github.com/grafana/otel-profiling-go"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	sdkresource "go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.25.0"
	"google.golang.org/grpc"

	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/testapp"
)

// TestTestAppTraceAndProfile sends the test app's default request, its settings' health check,
// through the dev server, with the plugin set up as plugin.Run sets it up under dev: spans sent
// over OTLP from the global tracer provider, which labels CPU samples with the trace, and pprof
// on the admin address. The trace has the test app's steps, and the profile its functions.
func TestTestAppTraceAndProfile(t *testing.T) {
	traceListener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	exporter, err := otlptracegrpc.New(t.Context(), otlptracegrpc.WithEndpoint(traceListener.Addr().String()), otlptracegrpc.WithInsecure())
	require.NoError(t, err)
	sdkTP := sdktrace.NewTracerProvider(
		sdktrace.WithSyncer(exporter),
		sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.NeverSample())),
		sdktrace.WithResource(sdkresource.NewSchemaless(semconv.ServiceName("testapp-app"))),
	)
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(otelpyroscope.NewTracerProvider(sdkTP))
	t.Cleanup(func() {
		otel.SetTracerProvider(previous)
		_ = sdkTP.Shutdown(t.Context())
	})

	setup, err := plugin.ConfigureDefaults(testapp.Configure)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, setup.Close()) })
	addr := startPluginWith(t, setup.Handlers, testAppDiagnostics{health: setup.Handlers.CheckHealth},
		grpc.StatsHandler(otelgrpc.NewServerHandler(otelgrpc.WithPropagators(propagation.TraceContext{}))))
	admin := http.NewServeMux()
	admin.HandleFunc("/debug/pprof/profile", pprof.Profile)
	adminServer := httptest.NewServer(admin)
	t.Cleanup(adminServer.Close)

	s, err := New(addr, WithRequestsDir(testAppRequests), WithResourcesDir(testAppResources), WithManifestFile(testAppManifest),
		WithPluginAdminAddress(strings.TrimPrefix(adminServer.URL, "http://")))
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	s.renderer = renderer{environ: func() []string { return nil }}
	go func() { _ = s.receiveTraces(t.Context(), traceListener) }()
	hs := newHTTPServer(t, s)

	get := func(path string) (int, string, []byte) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, hs.URL+path, nil)
		require.NoError(t, err)
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer res.Body.Close() //nolint:errcheck
		body, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		return res.StatusCode, res.Header.Get(traceIDHeader), body
	}

	code, id, body := get(settingsPath + "/instance/health")
	require.Equal(t, http.StatusOK, code, string(body))
	require.Contains(t, string(body), `"status":"OK"`)

	names := func() []string {
		spans, _ := s.traces.get(id)
		var out []string
		for _, span := range spans {
			out = append(out, span.Name)
		}
		return out
	}
	require.Eventually(t, func() bool { return len(names()) >= 7 }, 5*time.Second, 20*time.Millisecond)
	require.Subset(t, names(), []string{"grafana.plugin.v3.HealthService/CheckHealth", "read settings", "self test", "checksum", "spectrum"})

	var view profileView
	require.Eventually(t, func() bool {
		_, _, body := get("/api/traces/" + id + "/profile")
		view = profileView{}
		require.NoError(t, json.Unmarshal(body, &view))
		return view.State != "pending"
	}, 10*time.Second, 50*time.Millisecond)
	require.Equal(t, "ready", view.State, view.Message)
	require.True(t, view.Filtered)
	functions := flameNames(view.Root)
	require.True(t, containsSuffix(functions, "testapp.checksum"), "the profile has the self test's checksum")
	require.True(t, containsSuffix(functions, "testapp.spectrum"), "and its spectrum")

	t.Run("each request", func(t *testing.T) {
		for i := range 4 {
			code, id, body := get(settingsPath + "/instance/health")
			require.Equal(t, http.StatusOK, code, string(body))
			var view profileView
			require.Eventually(t, func() bool {
				_, _, body := get("/api/traces/" + id + "/profile")
				view = profileView{}
				require.NoError(t, json.Unmarshal(body, &view))
				return view.State != "pending"
			}, 10*time.Second, 50*time.Millisecond)
			t.Logf("request %d: %s filtered=%v samples=%d cpu=%dms %s", i, view.State, view.Filtered, view.Samples, view.CPUNS/1e6, view.Message)
			require.True(t, view.Filtered, "request %d: %s", i, view.Message)
		}
	})

	t.Run("a request that uses little CPU", func(t *testing.T) {
		// Other work in the plugin uses CPU while the request runs.
		var stop atomic.Bool
		defer stop.Store(true)
		go func() {
			for !stop.Load() {
				spendCPUInBackground(10 * time.Millisecond)
			}
		}()
		code, id, body := get(settingsPath + "/instance/resources/test")
		require.Equal(t, http.StatusOK, code, string(body))
		// The plugin's spans arrive soon after the call; the profile after the second that covers it.
		require.Eventually(t, func() bool { return s.traces.profiled(id) }, 5*time.Second, 20*time.Millisecond)
		var view profileView
		require.Eventually(t, func() bool {
			_, _, body := get("/api/traces/" + id + "/profile")
			view = profileView{}
			require.NoError(t, json.Unmarshal(body, &view))
			return view.State != "pending"
		}, 10*time.Second, 50*time.Millisecond)
		require.Equal(t, "ready", view.State, view.Message)
		require.True(t, view.Filtered, "only its own samples, if any, not all of the plugin's: %s", view.Message)
		require.False(t, containsSuffix(flameNames(view.Root), ".spendCPUInBackground"), "not the plugin's other work")
	})
}
