// Package metrics holds the shared settings of the SDK's Prometheus metrics.
//
// Every SDK metric is registered with prometheus.DefaultRegisterer, and the plugin's
// CollectMetrics serves prometheus.DefaultGatherer. An app registers its own metrics there too,
// for example with promauto or Register.
package metrics

import (
	"errors"

	"github.com/prometheus/client_golang/prometheus"
)

var (
	// LatencyBuckets is the collection of buckets to use for latency/request duration histograms.
	// If you wish to change this, this should be changed _before_ creating any objects which provide latency histograms,
	// as this variable is used at collector creation time.
	LatencyBuckets = []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 25, 50, 100}
)

// Register registers c with prometheus.DefaultRegisterer and returns it. If a collector with
// the same metrics is already registered, it returns that one instead, so code that creates
// its metrics more than once (such as two clients, or an app created twice in a test) shares them.
// It panics if c conflicts with a registered collector in another way, as
// prometheus.MustRegister does.
func Register[T prometheus.Collector](c T) T {
	err := prometheus.DefaultRegisterer.Register(c)
	if err == nil {
		return c
	}
	if registered, ok := errors.AsType[prometheus.AlreadyRegisteredError](err); ok {
		if existing, ok := registered.ExistingCollector.(T); ok {
			return existing
		}
	}
	panic(err)
}
