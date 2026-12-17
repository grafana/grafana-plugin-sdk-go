package plugin

import (
	"github.com/prometheus/client_golang/prometheus"

	"github.com/grafana/grafana-plugin-sdk-go/v3/metrics"
)

// All runtimes in a process share these collectors. Labels identify resource types,
// never individual resources, namespaces or revisions.
type runtimeMetrics struct {
	cached    *prometheus.GaugeVec
	draining  *prometheus.GaugeVec
	failures  *prometheus.CounterVec
	evictions *prometheus.CounterVec
}

func newRuntimeMetrics() runtimeMetrics {
	return runtimeMetrics{
		cached: metrics.Register(prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "plugins_resource_runtime_cached_entries",
			Help: "Resource runtime entries available for reuse, including construction in progress.",
		}, []string{"group", "resource"})),
		draining: metrics.Register(prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "plugins_resource_runtime_draining_entries",
			Help: "Retired resource runtime entries waiting for requests or construction waiters to release them.",
		}, []string{"group", "resource"})),
		failures: metrics.Register(prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "plugins_resource_runtime_construction_failures_total",
			Help: "Resource runtime factories returning errors, including cancellation and recovered panics.",
		}, []string{"group", "resource"})),
		evictions: metrics.Register(prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "plugins_resource_runtime_evictions_total",
			Help: "Resource runtime entries retired, by reason.",
		}, []string{"group", "resource", "reason"})),
	}
}
