package testapp

import (
	"github.com/prometheus/client_golang/prometheus"

	"github.com/grafana/grafana-plugin-sdk-go/v3/metrics"
)

// The app's metrics. metrics.Register adds them to the default Prometheus registry, which
// CollectMetrics and server mode's /metrics serve along with the SDK's own.
var (
	widgetsAdmitted = metrics.Register(prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "testapp",
		Name:      "widget_admissions_total",
		Help:      "Widgets mutated or validated, by step and operation.",
	}, []string{"step", "operation"}))

	routeCalls = metrics.Register(prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "testapp",
		Name:      "route_calls_total",
		Help:      "Calls to the app's routes, by route.",
	}, []string{"route"}))

	queries = metrics.Register(prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "testapp",
		Name:      "queries_total",
		Help:      "Data queries answered, by query type.",
	}, []string{"query_type"}))

	tickerTicks = metrics.Register(prometheus.NewCounter(prometheus.CounterOpts{
		Namespace: "testapp",
		Name:      "ticker_ticks_total",
		Help:      "Ticks of the sample background tasks.",
	}))
)
