package auth

import (
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/grafana/grafana-plugin-sdk-go/v3/metrics"
)

// Bind the bounded label sets once, rather than looking them up on each request.
var authenticationMetrics = sync.OnceValue(func() authMetrics {
	duration := metrics.Register(prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "plugins_authentication_duration_seconds",
		Help:    "Time checking an access token, including any wait for signing keys. Excludes handler execution and request authorization.",
		Buckets: []float64{.00001, .000025, .00005, .0001, .00025, .0005, .001, .005, .01, .05, .1, .5, 1, 5, 10},
	}, []string{"outcome"}))
	return authMetrics{
		success:  duration.WithLabelValues("success"),
		rejected: duration.WithLabelValues("rejected"),
		canceled: duration.WithLabelValues("canceled"),
		failed:   duration.WithLabelValues("error"),
	}
})

type authMetrics struct {
	success, rejected, canceled, failed prometheus.Observer
}

func (m authMetrics) observe(start time.Time, err error) {
	observer := m.success
	switch status.Code(err) {
	case codes.OK:
	case codes.Unauthenticated, codes.PermissionDenied:
		observer = m.rejected
	case codes.Canceled, codes.DeadlineExceeded:
		observer = m.canceled
	default:
		observer = m.failed
	}
	observer.Observe(time.Since(start).Seconds())
}

var signingKeyMetrics = sync.OnceValue(func() keyMetrics {
	lookups := metrics.Register(prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "plugins_jwks_lookups_total",
		Help: "Signing key lookups by cache decision. Background refresh and wait decisions can share one fetch.",
	}, []string{"result"}))
	fetches := metrics.Register(prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "plugins_jwks_fetch_duration_seconds",
		Help:    "Time fetching and decoding remote signing keys, once per actual fetch.",
		Buckets: []float64{.001, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10},
	}, []string{"outcome"}))
	return keyMetrics{
		hit:        lookups.WithLabelValues("hit"),
		rejected:   lookups.WithLabelValues("rejected"),
		background: lookups.WithLabelValues("background_refresh"),
		wait:       lookups.WithLabelValues("wait"),
		success:    fetches.WithLabelValues("success"),
		failed:     fetches.WithLabelValues("error"),
	}
})

type keyMetrics struct {
	hit, rejected, background, wait prometheus.Counter
	success, failed                 prometheus.Observer
}
