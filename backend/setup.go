package backend

import (
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/tracing"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/serve"
)

const (
	// PluginProfilerEnvDeprecated is a deprecated constant for the GF_PLUGINS_PROFILER environment variable used to enable pprof.
	PluginProfilerEnvDeprecated = serve.PluginProfilerEnvDeprecated
	// PluginProfilingEnabledEnv is a constant for the GF_PLUGIN_PROFILING_ENABLED environment variable used to enable pprof.
	PluginProfilingEnabledEnv = serve.PluginProfilingEnabledEnv

	// PluginProfilerPortEnvDeprecated is a constant for the GF_PLUGINS_PROFILER_PORT environment variable used to specify a pprof port (default 6060).
	PluginProfilerPortEnvDeprecated = serve.PluginProfilerPortEnvDeprecated
	// PluginProfilingPortEnv is a constant for the GF_PLUGIN_PROFILING_PORT environment variable used to specify a pprof port (default 6060).
	PluginProfilingPortEnv = serve.PluginProfilingPortEnv

	// PluginProfilingBlockRateEnv is a constant for the GF_PLUGIN_PROFILING_BLOCK_RATE environment
	// variable used to control the fraction of goroutine blocking events that are reported in the
	// blocking profile, default `0` (i.e. track no events). Using `5` would report 20% of all events.
	PluginProfilingBlockRateEnv = serve.PluginProfilingBlockRateEnv

	// PluginProfilingMutexRateEnv is a constant for the GF_PLUGIN_PROFILING_MUTEX_RATE environment
	// variable used to Controls the fraction of mutex contention events that are reported in the
	// mutex profile, default `0` (i.e. track no events). Using `5` would report 20% of all events.
	PluginProfilingMutexRateEnv = serve.PluginProfilingMutexRateEnv

	// PluginTracingOpenTelemetryOTLPAddressEnv is a constant for the GF_INSTANCE_OTLP_ADDRESS
	// environment variable used to specify the OTLP address.
	PluginTracingOpenTelemetryOTLPAddressEnv = serve.PluginTracingOpenTelemetryOTLPAddressEnv
	// PluginTracingOpenTelemetryOTLPPropagationEnv is a constant for the GF_INSTANCE_OTLP_PROPAGATION
	// environment variable used to specify the OTLP propagation format.
	PluginTracingOpenTelemetryOTLPPropagationEnv = serve.PluginTracingOpenTelemetryOTLPPropagationEnv

	// PluginTracingSamplerTypeEnv is a constant for the GF_INSTANCE_OTLP_SAMPLER_TYPE
	// environment variable used to specify the OTLP sampler type.
	PluginTracingSamplerTypeEnv = serve.PluginTracingSamplerTypeEnv

	// PluginTracingSamplerParamEnv is a constant for the GF_INSTANCE_OTLP_SAMPLER_PARAM
	// environment variable used to specify an additional float parameter used by the OTLP sampler,
	// depending on the type.
	PluginTracingSamplerParamEnv = serve.PluginTracingSamplerParamEnv

	// PluginTracingSamplerRemoteURL is a constant for the GF_INSTANCE_OTLP_SAMPLER_REMOTE_URL
	// environment variable used to specify the remote url for the sampler type. This is relevant
	// only when GF_INSTANCE_OTLP_SAMPLER_TYPE is "remote".
	PluginTracingSamplerRemoteURL = serve.PluginTracingSamplerRemoteURL

	// PluginVersionEnv is a constant for the GF_PLUGIN_VERSION environment variable containing the plugin's version.
	//
	// Deprecated: Use build.GetBuildInfo().Version instead.
	PluginVersionEnv = serve.PluginVersionEnv //nolint:staticcheck // deprecated alias kept for compatibility
)

// SetupPluginEnvironment will read the environment variables and apply the
// standard environment behavior.
//
// As the SDK evolves, this will likely change.
//
// Currently, this function enables and configures profiling with pprof.
func SetupPluginEnvironment(pluginID string) {
	serve.SetupPluginEnvironment(pluginID)
}

// SetupTracer sets up the global OTEL trace provider and tracer.
func SetupTracer(pluginID string, tracingOpts tracing.Opts) error {
	return serve.SetupTracer(pluginID, tracingOpts)
}
