package serve

import (
	"context"
	"fmt"
	"net/http"
	"net/http/pprof"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/grafana/grafana-plugin-sdk-go/v3/config/env"
	processenv "github.com/grafana/grafana-plugin-sdk-go/v3/internal/env"
)

const (
	// DefaultAdminAddress is the admin address when env.AdminAddress is unset.
	DefaultAdminAddress          = ":9090"
	defaultServerShutdownTimeout = 10 * time.Second

	// ServerMaxMessageSize is server mode's default limit on received and
	// sent messages, matching the clients that dial plugins directly.
	ServerMaxMessageSize = 100 * 1024 * 1024
)

// ServerSettings configure server mode. See ServeServer.
//
// This is EXPERIMENTAL and is subject to change.
type ServerSettings struct {
	// Address is the address the plugin's gRPC is served on.
	Address string
	// AdminAddress is the address of the admin HTTP server.
	AdminAddress string
	// Pprof adds /debug/pprof to the admin server.
	Pprof bool
	// ShutdownTimeout bounds how long calls in flight get to finish on
	// shutdown.
	ShutdownTimeout time.Duration
}

// ServerSettingsFromEnv returns the server mode settings in the environment,
// and whether server mode is enabled: it is when env.ServerAddress is set.
func ServerSettingsFromEnv() (ServerSettings, bool, error) {
	s := ServerSettings{
		Address:         processenv.Get(env.ServerAddress),
		AdminAddress:    processenv.Get(env.AdminAddress),
		Pprof:           processenv.Get(env.AdminPprof) == "true",
		ShutdownTimeout: defaultServerShutdownTimeout,
	}
	if s.Address == "" {
		return s, false, nil
	}
	if s.AdminAddress == "" {
		s.AdminAddress = DefaultAdminAddress
	}
	if v := processenv.Get(env.ServerShutdownTimeout); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return s, true, fmt.Errorf("%s: %w", env.ServerShutdownTimeout, err)
		}
		s.ShutdownTimeout = d
	}
	return s, true, nil
}

// AdminHandler serves server mode's admin endpoints. They are unauthenticated:
// expose the admin address only to the kubelet and the metrics scraper.
func AdminHandler(ready *atomic.Bool, withPprof bool, healthyCheck, readyCheck func(context.Context) error) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(prometheus.DefaultGatherer, promhttp.HandlerOpts{}))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if healthyCheck != nil {
			if err := healthyCheck(r.Context()); err != nil {
				http.Error(w, err.Error(), http.StatusServiceUnavailable)
				return
			}
		}
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if !ready.Load() {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		if readyCheck != nil {
			if err := readyCheck(r.Context()); err != nil {
				http.Error(w, err.Error(), http.StatusServiceUnavailable)
				return
			}
		}
		_, _ = w.Write([]byte("ok\n"))
	})
	if withPprof {
		mux.HandleFunc("/debug/pprof/", pprof.Index)
		mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
		mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
		mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
		mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	}
	return mux
}
