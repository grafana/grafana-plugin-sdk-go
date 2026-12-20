package devserver

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/grafana/authlib/types"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	sdkresource "go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.25.0"
	"google.golang.org/grpc"

	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
)

func TestTraces(t *testing.T) {
	traceListener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	// The plugin sends its spans to the dev server over OTLP, as plugin.Run does when
	// GF_INSTANCE_OTLP_ADDRESS is set, and samples only requests that arrive sampled.
	exporter, err := otlptracegrpc.New(t.Context(), otlptracegrpc.WithEndpoint(traceListener.Addr().String()), otlptracegrpc.WithInsecure())
	require.NoError(t, err)
	pluginTP := sdktrace.NewTracerProvider(
		sdktrace.WithSyncer(exporter),
		sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.NeverSample())),
		sdktrace.WithResource(sdkresource.NewSchemaless(semconv.ServiceName("testapp-app"))),
	)
	t.Cleanup(func() { _ = pluginTP.Shutdown(t.Context()) })
	diagnostics := &fakeDiagnostics{calls: make(chan types.AuthInfo, 1)}
	addr := startPluginWith(t, plugin.Handlers{}, diagnostics,
		grpc.StatsHandler(otelgrpc.NewServerHandler(otelgrpc.WithTracerProvider(pluginTP), otelgrpc.WithPropagators(propagation.TraceContext{}))))

	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"testapp-app/namespaces/default/app/instance.json": `{"apiVersion":"testapp-app/v1","kind":"Settings","spec":{"endpoint":"https://example.com"}}`})
	s, err := New(addr, WithManifestFile(testAppManifest), WithResourcesDir(dir))
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	go func() { _ = s.receiveTraces(t.Context(), traceListener) }()
	hs := newHTTPServer(t, s)

	// get returns the response's status code, its trace ID and its body.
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
	<-diagnostics.calls
	require.Len(t, id, 32)

	var spans []traceSpan
	require.Eventually(t, func() bool {
		spans, _ = s.traces.get(id)
		return len(spans) == 3
	}, 5*time.Second, 10*time.Millisecond, "the request, the client call and the plugin's call")
	byService := map[string][]traceSpan{}
	for _, span := range spans {
		byService[span.Service] = append(byService[span.Service], span)
	}
	require.Len(t, byService[devServerService], 2)
	require.Len(t, byService["testapp-app"], 1)
	root, client, server := spans[0], spans[1], byService["testapp-app"][0]
	require.Equal(t, "GET "+settingsPath+"/instance/health", root.Name)
	require.Empty(t, root.ParentSpanID)
	require.Equal(t, "server", root.Kind)
	require.Equal(t, root.SpanID, client.ParentSpanID)
	require.Equal(t, "client", client.Kind)
	require.Equal(t, client.SpanID, server.ParentSpanID, "the plugin's span continues the dev server's call")
	require.Equal(t, "grafana.plugin.v3.HealthService/CheckHealth", server.Name)
	require.Equal(t, "server", server.Kind)

	t.Run("listed, without the status polls", func(t *testing.T) {
		_, statusTrace, _ := get("/api/status")
		require.Empty(t, statusTrace)
		_, _, body := get("/api/traces")
		var list struct {
			Traces []traceSummary `json:"traces"`
		}
		require.NoError(t, json.Unmarshal(body, &list))
		require.Len(t, list.Traces, 1)
		require.Equal(t, id, list.Traces[0].TraceID)
		require.Equal(t, root.Name, list.Traces[0].Name)
		require.Equal(t, 3, list.Traces[0].Spans)
		require.ElementsMatch(t, []string{devServerService, "testapp-app"}, list.Traces[0].Services)

		code, _, body := get("/api/traces/" + id)
		require.Equal(t, http.StatusOK, code)
		require.Contains(t, string(body), `"name":"grafana.plugin.v3.HealthService/CheckHealth"`)
		code, _, _ = get("/api/traces/0123")
		require.Equal(t, http.StatusNotFound, code)
	})

	t.Run("the call event names the trace", func(t *testing.T) {
		events := postStream(t, hs.URL+"/api/http", `{"request":{"method":"GET","path":"`+settingsPath+`/instance/health"}}`)
		<-diagnostics.calls
		require.NotNil(t, events[0].Call)
		require.Len(t, events[0].Call.TraceID, 32)
		spans, ok := s.traces.get(events[0].Call.TraceID)
		require.True(t, ok)
		require.Equal(t, "GET "+settingsPath+"/instance/health", spans[0].Name, "the span is named for the request it sends, not POST /api/http")
	})

	t.Run("a failed call is an error", func(t *testing.T) {
		code, id, body := get(settingsPath + "/missing/health")
		require.Equal(t, http.StatusNotFound, code, string(body))
		spans, _ := s.traces.get(id)
		require.Len(t, spans, 1, "no call to the plugin")
		require.Equal(t, float64(404), toFloat(spans[0].Attributes["http.response.status_code"]))
	})

	t.Run("other traces are dropped", func(t *testing.T) {
		before := len(s.traces.list())
		s.traces.add(traceSpan{TraceID: strings.Repeat("a", 32), SpanID: "1", Name: "background"})
		require.Len(t, s.traces.list(), before)
	})
}

func toFloat(v any) float64 {
	switch n := v.(type) {
	case int64:
		return float64(n)
	case int:
		return float64(n)
	case float64:
		return n
	}
	return -1
}

func TestTraceStoreBound(t *testing.T) {
	store := newTraceStore()
	for i := range maxTraces + 5 {
		store.begin(fmt.Sprintf("%032x", i), "r", time.Now())
	}
	require.Len(t, store.list(), maxTraces)
}
