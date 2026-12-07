//go:build !grafana_no_jaeger_remote

package tracerprovider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	tracesdk "go.opentelemetry.io/otel/sdk/trace"
)

func TestRemoteSampler(t *testing.T) {
	services := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case services <- r.URL.Query().Get("service"):
		default:
		}
		_, _ = w.Write([]byte(`{"strategyType":0,"probabilisticSampling":{"samplingRate":0}}`))
	}))
	t.Cleanup(server.Close)

	sampler, err := newOtelSampler(SamplerOptions{
		SamplerType: SamplerTypeRemote,
		Param:       1,
		Remote: RemoteSamplerOptions{
			URL:         server.URL,
			ServiceName: "test-plugin",
		},
	})
	require.NoError(t, err)
	t.Cleanup(sampler.(interface{ Close() }).Close)
	require.Equal(t, "JaegerRemoteSampler{}", sampler.Description())

	select {
	case service := <-services:
		require.Equal(t, "test-plugin", service)
	case <-time.After(5 * time.Second):
		t.Fatal("remote sampler did not request a sampling strategy")
	}
	require.Eventually(t, func() bool {
		return sampler.ShouldSample(tracesdk.SamplingParameters{ParentContext: context.Background()}).Decision == tracesdk.Drop
	}, 5*time.Second, 10*time.Millisecond, "remote strategy must replace the initial always-sample decision")
}
