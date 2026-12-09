package serve

import (
	"fmt"
	"net/http"
	"net/http/pprof"
	"os"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const (
	// EnvVarServerAddress, when set, runs the plugin in server mode, serving
	// its gRPC on this address, such as ":50051". See backend.ServeServer and Manage.
	//
	// This is EXPERIMENTAL and is subject to change.
	EnvVarServerAddress = "GF_PLUGIN_SERVER_ADDRESS"

	// EnvVarAdminAddress is the address of server mode's admin HTTP server.
	// It defaults to ":9090".
	EnvVarAdminAddress = "GF_PLUGIN_ADMIN_ADDRESS"

	// EnvVarAdminPprof, set to "true", adds /debug/pprof to the admin server.
	EnvVarAdminPprof = "GF_PLUGIN_ADMIN_PPROF"

	// EnvVarServerShutdownTimeout bounds how long server mode lets calls in
	// flight finish on shutdown, as a Go duration such as "30s". It defaults
	// to 10s.
	EnvVarServerShutdownTimeout = "GF_PLUGIN_SERVER_SHUTDOWN_TIMEOUT"

	// DefaultAdminAddress is the admin address when EnvVarAdminAddress is unset.
	DefaultAdminAddress          = ":9090"
	defaultServerShutdownTimeout = 10 * time.Second

	// ServerMaxMessageSize is server mode's default limit on received and
	// sent messages, matching the clients that dial plugins directly.
	ServerMaxMessageSize = 100 * 1024 * 1024
)

// ServerSettings configure server mode. See backend.ServeServer and Manage.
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
// and whether server mode is enabled: it is when EnvVarServerAddress is set.
func ServerSettingsFromEnv() (ServerSettings, bool, error) {
	s := ServerSettings{
		Address:         os.Getenv(EnvVarServerAddress),
		AdminAddress:    os.Getenv(EnvVarAdminAddress),
		Pprof:           os.Getenv(EnvVarAdminPprof) == "true",
		ShutdownTimeout: defaultServerShutdownTimeout,
	}
	if s.Address == "" {
		return s, false, nil
	}
	if s.AdminAddress == "" {
		s.AdminAddress = DefaultAdminAddress
	}
	if v := os.Getenv(EnvVarServerShutdownTimeout); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return s, true, fmt.Errorf("%s: %w", EnvVarServerShutdownTimeout, err)
		}
		s.ShutdownTimeout = d
	}
	return s, true, nil
}

// AdminHandler serves server mode's admin endpoints. They are unauthenticated:
// expose the admin address only to the kubelet and the metrics scraper.
func AdminHandler(ready *atomic.Bool, withPprof bool) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(prometheus.DefaultGatherer, promhttp.HandlerOpts{}))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		if !ready.Load() {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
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
