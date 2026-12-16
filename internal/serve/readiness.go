package serve

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/hashicorp/go-plugin"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

const readinessInterval = time.Second
const readinessTimeout = 5 * time.Second

// serverReadiness keeps HTTP probes and gRPC Check/Watch on the same result.
type serverReadiness struct {
	mu  sync.RWMutex
	err error
}

func (r *serverReadiness) check(context.Context) error {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.err
}

func (r *serverReadiness) run(ctx context.Context, healthServer *health.Server, check func(context.Context) error) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(readinessInterval)
		defer ticker.Stop()
		for {
			probeCtx, stop := context.WithTimeout(ctx, readinessTimeout)
			var err error
			if check != nil {
				err = check(probeCtx)
			}
			if probeCtx.Err() != nil {
				err = probeCtx.Err()
			}
			stop()
			if ctx.Err() != nil {
				return
			}
			r.mu.Lock()
			r.err = err
			r.mu.Unlock()
			serving := healthpb.HealthCheckResponse_SERVING
			if err != nil {
				serving = healthpb.HealthCheckResponse_NOT_SERVING
			}
			healthServer.SetServingStatus("", serving)
			healthServer.SetServingStatus(plugin.GRPCServiceName, serving)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() { cancel(); <-done }
}

func newServerReadiness() *serverReadiness {
	return &serverReadiness{err: errors.New("readiness checks have not completed")}
}
