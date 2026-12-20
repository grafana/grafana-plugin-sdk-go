package serve

import (
	"context"
	"fmt"
	"net/http"
	"net/http/pprof"
	"runtime"
	"strconv"
	"time"

	pyroscopepprof "github.com/grafana/pyroscope-go/godeltaprof/http/pprof"
	"go.opentelemetry.io/otel/attribute"
	semconv "go.opentelemetry.io/otel/semconv/v1.25.0"

	"github.com/grafana/grafana-plugin-sdk-go/v3/buildinfo"
	"github.com/grafana/grafana-plugin-sdk-go/v3/env"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginconfig/settings"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/tracerprovider"
	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
)

const (
	// defaultRemoteSamplerServiceName is the default service name passed to the remote sampler when it cannot be
	// determined from the build info.
	defaultRemoteSamplerServiceName = "grafana-plugin"
)

// SetupPluginEnvironment will read the environment variables and apply the
// standard environment behavior.
//
// As the SDK evolves, this will likely change.
//
// Currently, this function enables and configures profiling with pprof.
func SetupPluginEnvironment(pluginID string) {
	setupProfiler(pluginID)
}

func setupProfiler(pluginID string) {
	// Enable profiler
	profilerEnabled := false
	if value, ok := settings.Lookup(env.ProfilerDeprecated); ok {
		// compare value to plugin name
		if value == pluginID {
			profilerEnabled = true
			logging.DefaultLogger.Warn("Use of GF_PLUGINS_PROFILER environment variable is deprecated and won't be supported in the future. Please use GF_PLUGIN_PROFILING_ENABLED instead.")
		}
	} else if value, ok = settings.Lookup(settings.ProfilingEnabled); ok {
		if value == "true" {
			profilerEnabled = true
		}
	}

	if profilerEnabled {
		profilerPort := "6060"
		for _, name := range []string{env.ProfilerPortDeprecated, settings.ProfilingPort} {
			if value, ok := settings.Lookup(name); ok {
				profilerPort = value

				if name == env.ProfilerPortDeprecated {
					logging.DefaultLogger.Warn("Use of GF_PLUGINS_PROFILER_PORT environment variable is deprecated and won't be supported in the future. Please use GF_PLUGIN_PROFILING_PORT instead.")
				}

				break
			}
		}

		blockProfileRate := 0
		if value, ok := settings.Lookup(settings.ProfilingBlockRate); ok {
			if value != "" {
				var innerErr error
				blockProfileRate, innerErr = strconv.Atoi(value)
				if innerErr != nil {
					logging.DefaultLogger.Error("Failed to parse environment variable as integer", "envVar", settings.ProfilingBlockRate, "error", innerErr)
				}
			}
		}

		mutexProfileRate := 0
		if value, ok := settings.Lookup(settings.ProfilingMutexRate); ok {
			if value != "" {
				var innerErr error
				mutexProfileRate, innerErr = strconv.Atoi(value)
				if innerErr != nil {
					logging.DefaultLogger.Error("Failed to parse environment variable as integer", "envVar", settings.ProfilingMutexRate, "error", innerErr)
				}
			}
		}

		logging.DefaultLogger.Info("Profiling enabled", "port", profilerPort, "blockProfileRate", blockProfileRate, "mutexProfileRate", mutexProfileRate)
		portConfig := fmt.Sprintf(":%s", profilerPort)

		runtime.SetBlockProfileRate(blockProfileRate)
		runtime.SetMutexProfileFraction(mutexProfileRate)

		r := http.NewServeMux()
		r.HandleFunc("/debug/pprof/", pprof.Index)
		r.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
		r.HandleFunc("/debug/pprof/profile", pprof.Profile)
		r.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
		r.HandleFunc("/debug/pprof/trace", pprof.Trace)

		// Register godeltaprof endpoints which are more suitable for continuous profiling,
		// see https://github.com/grafana/pyroscope-go/tree/main/godeltaprof.
		r.HandleFunc("/debug/pprof/delta_heap", pyroscopepprof.Heap)
		r.HandleFunc("/debug/pprof/delta_block", pyroscopepprof.Block)
		r.HandleFunc("/debug/pprof/delta_mutex", pyroscopepprof.Mutex)

		go func() {
			//nolint:gosec
			if err := http.ListenAndServe(portConfig, r); err != nil {
				logging.DefaultLogger.Error("Error Running profiler", "error", err)
			}
		}()
	}
}

func getTracerCustomAttributes(pluginID string) []attribute.KeyValue {
	var customAttributes []attribute.KeyValue
	// Add plugin id and version to custom attributes
	// Try to get plugin version from build info
	// If not available, fallback to environment variable
	var pluginVersion string
	buildInfo, err := buildinfo.GetBuildInfo()
	if err != nil {
		logging.DefaultLogger.Debug("Failed to get build info", "error", err)
	} else {
		pluginVersion = buildInfo.Version
	}
	if pluginVersion == "" {
		if pv, ok := settings.Lookup(env.PluginVersion); ok {
			pluginVersion = pv
		}
	}
	customAttributes = []attribute.KeyValue{
		semconv.ServiceNameKey.String(pluginID),
		semconv.ServiceVersionKey.String(pluginVersion),
	}
	return customAttributes
}

// SetupTracer installs the global trace provider and returns its cleanup function.
// The caller must defer cleanup immediately after successful setup.
func SetupTracer(pluginID string) (func(), error) {
	var tp tracerprovider.TracerProvider
	// Set up tracing
	tracingCfg := getTracingConfig(buildinfo.GetBuildInfo)
	format := string(tracerprovider.PropagatorFormatW3C)
	if tracingCfg.isEnabled() {
		format = tracingCfg.propagation
	}
	pf, err := tracerprovider.NewTextMapPropagator(format)
	if err != nil {
		return nil, fmt.Errorf("new propagator format: %w", err)
	}
	if tracingCfg.isEnabled() {
		tp, err = tracerprovider.NewTracerProvider(tracingCfg.address, tracingCfg.sampler, getTracerCustomAttributes(pluginID)...)
		if err != nil {
			return nil, fmt.Errorf("new trace provider: %w", err)
		}
	} else {
		tp = tracerprovider.NewNoOpTracerProvider()
	}
	tracerprovider.InitGlobalTracerProvider(tp, pf)

	enabled := tracingCfg.isEnabled()
	if enabled {
		logging.DefaultLogger.Info("Tracing enabled")
		logging.DefaultLogger.Debug(
			"Tracing configuration",
			"propagation", tracingCfg.propagation,
			"samplerType", tracingCfg.sampler.SamplerType,
			"samplerParam", tracingCfg.sampler.Param,
			"samplerRemoteURL", tracingCfg.sampler.Remote.URL,
			"samplerRemoteServiceName", tracingCfg.sampler.Remote.ServiceName,
		)
	}
	return func() { shutdownTracer(tp) }, nil
}

// tracingConfig contains the configuration for OTEL tracing.
type tracingConfig struct {
	address     string
	propagation string

	sampler tracerprovider.SamplerOptions
}

// isEnabled returns true if OTEL tracing is enabled.
func (c tracingConfig) isEnabled() bool {
	return c.address != ""
}

// getTracingConfig returns a new tracingConfig based on the current environment variables.
func getTracingConfig(buildInfoGetter buildinfo.Getter) tracingConfig {
	var otelAddr, otelPropagation, samplerRemoteURL, samplerParamString string
	var samplerType tracerprovider.SamplerType
	var samplerParam float64
	otelAddr, ok := settings.Lookup(settings.OTLPAddress)
	if ok {
		// Additional OTEL config
		otelPropagation = settings.Get(settings.OTLPPropagation)

		// Sampling config
		samplerType = tracerprovider.SamplerType(settings.Get(settings.OTLPSamplerType))
		samplerRemoteURL = settings.Get(settings.OTLPSamplerRemoteURL)
		samplerParamString = settings.Get(settings.OTLPSamplerParam)
		var err error
		samplerParam, err = strconv.ParseFloat(samplerParamString, 64)
		if err != nil {
			// Default value if invalid float is provided is 1.0 (AlwaysSample)
			logging.DefaultLogger.Warn(
				"Could not parse sampler param to float, defaulting to 1.0",
				"samplerParam", samplerParamString, "error", err,
			)
			samplerParam = 1.0
		}
	}
	var serviceName string
	if samplerType == tracerprovider.SamplerTypeRemote {
		serviceName = remoteSamplerServiceName(buildInfoGetter)
	}
	return tracingConfig{
		address:     otelAddr,
		propagation: otelPropagation,
		sampler: tracerprovider.SamplerOptions{
			SamplerType: samplerType,
			Param:       samplerParam,
			Remote: tracerprovider.RemoteSamplerOptions{
				URL:         samplerRemoteURL,
				ServiceName: serviceName,
			},
		},
	}
}

// remoteSamplerServiceName returns the service name for the remote tracing sampler.
// It attempts to get it from the provided buildinfo getter. If unsuccessful or empty,
// defaultRemoteSamplerServiceName is returned instead.
func remoteSamplerServiceName(buildInfoGetter buildinfo.Getter) string {
	// Use plugin id as service name, if possible. Otherwise, use a generic default value.
	bi, err := buildInfoGetter.GetInfo()
	if err != nil {
		logging.DefaultLogger.Warn("Could not get build info for remote sampler service name", "error", err)
		return defaultRemoteSamplerServiceName
	}
	if bi.PluginID == "" {
		return defaultRemoteSamplerServiceName
	}
	return bi.PluginID
}

// shutdownTracer flushes the tracer provider that SetupTracer installed, if any.
func shutdownTracer(tp tracerprovider.TracerProvider) {
	logging.DefaultLogger.Debug("Closing tracing")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := tp.Shutdown(ctx); err != nil {
		logging.DefaultLogger.Error("error while shutting down tracer", "error", err)
	}
}
