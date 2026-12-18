package plugin

import (
	"github.com/prometheus/client_golang/prometheus"

	"github.com/grafana/grafana-plugin-sdk-go/v3/metrics"
)

// All instances in a process share these collectors. Labels identify resource types,
// never individual resources, namespaces or revisions.
type instanceMetrics struct {
	cached    *prometheus.GaugeVec
	draining  *prometheus.GaugeVec
	failures  *prometheus.CounterVec
	evictions *prometheus.CounterVec
}

func newInstanceMetrics() instanceMetrics {
	return instanceMetrics{
		cached: metrics.Register(prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "plugins_instance_cached_entries",
			Help: "Instance entries available for reuse, including construction in progress.",
		}, []string{"group", "resource"})),
		draining: metrics.Register(prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "plugins_instance_draining_entries",
			Help: "Retired instance entries waiting for requests or construction waiters to release them.",
		}, []string{"group", "resource"})),
		failures: metrics.Register(prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "plugins_instance_construction_failures_total",
			Help: "Instance factories returning errors, including cancellation and recovered panics.",
		}, []string{"group", "resource"})),
		evictions: metrics.Register(prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "plugins_instance_evictions_total",
			Help: "Instance entries retired, by reason.",
		}, []string{"group", "resource", "reason"})),
	}
}
