package devserver

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/pprof"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/pprof/profile"
	otelpyroscope "github.com/grafana/otel-profiling-go"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"google.golang.org/grpc"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
)

// busyHealth spends CPU in each health check.
type busyHealth struct {
	pluginproto.UnimplementedHealthServiceServer
	pluginproto.UnimplementedMetricsServiceServer
}

func (busyHealth) CheckHealth(context.Context, *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
	spendCPUInHealth(300 * time.Millisecond)
	return pluginproto.CheckHealthResponse_builder{Status: pluginproto.CheckHealthResponse_HEALTH_STATUS_OK.Enum()}.Build(), nil
}

//go:noinline
func spendCPUInHealth(d time.Duration) { spendCPU(d) }

//go:noinline
func spendCPUInBackground(d time.Duration) { spendCPU(d) }

func spendCPU(d time.Duration) {
	sum := sha256.Sum256(nil)
	for end := time.Now().Add(d); time.Now().Before(end); {
		sum = sha256.Sum256(sum[:])
	}
}

func TestProfiles(t *testing.T) {
	// The plugin labels the goroutines of traced calls with their trace ID, as plugin.Run's
	// tracer provider does, and serves /debug/pprof on its admin address.
	pluginTP := otelpyroscope.NewTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.NeverSample()))))
	addr := startPluginWith(t, plugin.Handlers{}, busyHealth{},
		grpc.StatsHandler(otelgrpc.NewServerHandler(otelgrpc.WithTracerProvider(pluginTP), otelgrpc.WithPropagators(propagation.TraceContext{}))))
	admin := http.NewServeMux()
	admin.HandleFunc("/debug/pprof/profile", func(w http.ResponseWriter, r *http.Request) {
		if seconds := r.URL.Query().Get("seconds"); seconds != "1" {
			t.Errorf("expected a one-second CPU profile, got seconds=%q", seconds)
			http.Error(w, "unexpected profile duration", http.StatusBadRequest)
			return
		}
		pprof.Profile(w, r)
	})
	adminServer := httptest.NewServer(admin)
	t.Cleanup(adminServer.Close)

	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"testapp-app/namespaces/default/app/instance.json": `{"apiVersion":"testapp-app/v1","kind":"Settings","spec":{"endpoint":"https://example.com"}}`})
	s, err := New(addr, WithManifestFile(testAppManifest), WithResourcesDir(dir), WithPluginAdminAddress(strings.TrimPrefix(adminServer.URL, "http://")))
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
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

	// Other work in the plugin, not for the request, runs at the same time.
	var stop atomic.Bool
	t.Cleanup(func() { stop.Store(true) })
	go func() {
		for !stop.Load() {
			spendCPUInBackground(10 * time.Millisecond)
		}
	}()

	code, id, body := get(settingsPath + "/instance/health")
	require.Equal(t, http.StatusOK, code, string(body))

	var view profileView
	require.Eventually(t, func() bool {
		_, _, body := get("/api/traces/" + id + "/profile")
		view = profileView{}
		require.NoError(t, json.Unmarshal(body, &view))
		return view.State != "pending"
	}, 10*time.Second, 50*time.Millisecond)
	require.Equal(t, "ready", view.State, view.Message)
	require.True(t, view.Filtered, "the samples are those of the request's trace")
	require.Positive(t, view.Samples)
	// The health check runs for 300 ms of wall time. CPU time depends on scheduling.
	require.Positive(t, view.CPUNS)
	names := flameNames(view.Root)
	require.True(t, containsSuffix(names, ".spendCPUInHealth"), "the request's work is in the profile")
	require.False(t, containsSuffix(names, ".spendCPUInBackground"), "other work is not")

	t.Run("listed with the trace, once made", func(t *testing.T) {
		_, _, body := get("/api/traces")
		var list struct {
			Traces []traceSummary `json:"traces"`
		}
		require.NoError(t, json.Unmarshal(body, &list))
		require.Len(t, list.Traces, 1)
		summary := list.Traces[0].Profile
		require.NotNil(t, summary)
		require.Equal(t, "ready", summary.State)
		require.True(t, summary.Filtered)
		require.Equal(t, view.CPUNS, summary.CPUNS)
		require.Nil(t, summary.Root, "the list leaves out the flame graph")
		cached, ok := s.traces.cachedProfile(id)
		require.True(t, ok)
		require.Equal(t, view.CPUNS, cached.view.CPUNS)
	})

	t.Run("pprof", func(t *testing.T) {
		code, _, body := get("/api/traces/" + id + "/pprof")
		require.Equal(t, http.StatusOK, code)
		p, err := profile.Parse(bytes.NewReader(body))
		require.NoError(t, err)
		require.NotEmpty(t, p.Sample)
		// The recorded duration can differ from the requested interval.
		require.Positive(t, p.DurationNanos)
		require.InDelta(t, float64(p.DurationNanos)/1e6, view.ProfiledMS, 0.000001)
		index := cpuIndex(p)
		var cpuNS int64
		for _, sample := range p.Sample {
			cpuNS += sample.Value[index]
			require.Equal(t, []string{id}, sample.Label[traceIDLabel])
		}
		require.Equal(t, cpuNS, view.CPUNS)
	})

	t.Run("unknown trace", func(t *testing.T) {
		code, _, _ := get("/api/traces/0123/profile")
		require.Equal(t, http.StatusNotFound, code)
	})

	t.Run("without pprof", func(t *testing.T) {
		noPprof := httptest.NewServer(http.NotFoundHandler())
		t.Cleanup(noPprof.Close)
		s, err := New(addr, WithManifestFile(testAppManifest), WithResourcesDir(dir), WithPluginAdminAddress(strings.TrimPrefix(noPprof.URL, "http://")))
		require.NoError(t, err)
		t.Cleanup(func() { _ = s.Close() })
		hs := newHTTPServer(t, s)
		res, err := http.Get(hs.URL + settingsPath + "/instance/health") //nolint:noctx
		require.NoError(t, err)
		_ = res.Body.Close()
		id := res.Header.Get(traceIDHeader)
		require.Eventually(t, func() bool {
			res, err := http.Get(hs.URL + "/api/traces/" + id + "/profile") //nolint:noctx
			require.NoError(t, err)
			defer res.Body.Close() //nolint:errcheck
			view = profileView{}
			require.NoError(t, json.UnmarshalRead(res.Body, &view))
			return view.State != "pending"
		}, 5*time.Second, 20*time.Millisecond)
		require.Equal(t, "unavailable", view.State)
		require.Contains(t, view.Message, "GF_PLUGIN_ADMIN_PPROF=true")
	})
}

func flameNames(n *flameNode) []string {
	if n == nil {
		return nil
	}
	names := []string{n.Name}
	for _, c := range n.Children {
		names = append(names, flameNames(c)...)
	}
	return names
}

func containsSuffix(names []string, suffix string) bool {
	for _, n := range names {
		if strings.HasSuffix(n, suffix) {
			return true
		}
	}
	return false
}

func TestFlameGraph(t *testing.T) {
	fn := func(name string) *profile.Function { return &profile.Function{Name: name} }
	loc := func(names ...string) *profile.Location {
		l := &profile.Location{}
		for _, n := range names {
			l.Line = append(l.Line, profile.Line{Function: fn(n)})
		}
		return l
	}
	p := &profile.Profile{
		SampleType: []*profile.ValueType{{Type: "samples", Unit: "count"}, {Type: "cpu", Unit: "nanoseconds"}},
		Sample: []*profile.Sample{
			// Leaf first, as pprof stores stacks; the leaf location has an inlined call.
			{Location: []*profile.Location{loc("inlined", "leaf"), loc("main")}, Value: []int64{1, 30}},
			{Location: []*profile.Location{loc("other"), loc("main")}, Value: []int64{1, 10}},
		},
	}
	root := flameGraph(p, cpuIndex(p))
	require.Equal(t, int64(40), root.Total)
	require.Len(t, root.Children, 1)
	main := root.Children[0]
	require.Equal(t, "main", main.Name)
	require.Equal(t, []string{"leaf", "other"}, []string{main.Children[0].Name, main.Children[1].Name}, "largest first")
	require.Equal(t, "inlined", main.Children[0].Children[0].Name)
	require.Equal(t, int64(30), main.Children[0].Children[0].Self)
}
