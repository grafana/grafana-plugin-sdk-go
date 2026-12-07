//go:build grafana_no_jaeger_remote

package tracerprovider

import (
	"fmt"

	tracesdk "go.opentelemetry.io/otel/sdk/trace"
)

// RemoteSamplerEnabled reports whether this build includes Jaeger remote sampling.
const RemoteSamplerEnabled = false

func newRemoteSampler(_ SamplerOptions) (tracesdk.Sampler, error) {
	return nil, fmt.Errorf("remote sampling is disabled by the grafana_no_jaeger_remote build tag; rebuild without this tag or configure a const, probabilistic, or rateLimiting sampler")
}
