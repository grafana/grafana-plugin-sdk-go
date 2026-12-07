//go:build !grafana_no_jaeger_remote

package tracerprovider

import (
	"go.opentelemetry.io/contrib/samplers/jaegerremote"
	tracesdk "go.opentelemetry.io/otel/sdk/trace"
)

// RemoteSamplerEnabled reports whether this build includes Jaeger remote sampling.
const RemoteSamplerEnabled = true

func newRemoteSampler(opts SamplerOptions) (tracesdk.Sampler, error) {
	return jaegerremote.New(opts.Remote.ServiceName,
		jaegerremote.WithSamplingServerURL(opts.Remote.URL),
		jaegerremote.WithInitialSampler(tracesdk.TraceIDRatioBased(opts.Param)),
	), nil
}
