package backend

import (
	"context"
	"sync/atomic"
	"time"

	plugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

// readinessHealth serves grpc.health.v1 for a plugin with a readiness check:
// the overall status, of the service "", is SERVING while the check passes.
// The go-plugin service, which go-plugin's client pings to see that the
// process is alive, is always SERVING.
type readinessHealth struct {
	*health.Server
	ready atomic.Bool
}

func newReadinessHealth() *readinessHealth {
	h := &readinessHealth{Server: health.NewServer()}
	h.SetServingStatus("", healthpb.HealthCheckResponse_NOT_SERVING)
	h.SetServingStatus(plugin.GRPCServiceName, healthpb.HealthCheckResponse_SERVING)
	return h
}

func (h *readinessHealth) setReady(ok bool) {
	h.ready.Store(ok)
	if ok {
		h.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	} else {
		h.SetServingStatus("", healthpb.HealthCheckResponse_NOT_SERVING)
	}
}

// run runs check (see runReadinessChecks) until ctx is done.
func (h *readinessHealth) run(ctx context.Context, check func(context.Context) error) {
	runReadinessChecks(ctx, check, h.setReady)
}

// serverOptions answers grpc.health.v1 calls from h, in place of the health
// service registered on the server. go-plugin registers its own, which only
// knows that the process is alive, and a server cannot register a service twice.
func (h *readinessHealth) serverOptions() []grpc.ServerOption {
	return []grpc.ServerOption{
		grpc.ChainUnaryInterceptor(func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
			switch info.FullMethod {
			case healthpb.Health_Check_FullMethodName:
				if in, ok := req.(*healthpb.HealthCheckRequest); ok {
					return h.Check(ctx, in)
				}
			case healthpb.Health_List_FullMethodName:
				if in, ok := req.(*healthpb.HealthListRequest); ok {
					return h.List(ctx, in)
				}
			}
			return handler(ctx, req)
		}),
		grpc.ChainStreamInterceptor(func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
			if info.FullMethod != healthpb.Health_Watch_FullMethodName {
				return handler(srv, ss)
			}
			in := &healthpb.HealthCheckRequest{}
			if err := ss.RecvMsg(in); err != nil {
				return err
			}
			return h.Watch(in, healthWatchStream{ss})
		}),
	}
}

type healthWatchStream struct {
	grpc.ServerStream
}

func (s healthWatchStream) Send(m *healthpb.HealthCheckResponse) error {
	return s.SendMsg(m)
}

// runReadinessChecks reports whether the plugin is ready now, and then every
// readinessInterval until ctx is done. With no check, it is ready.
func runReadinessChecks(ctx context.Context, check func(context.Context) error, report func(bool)) {
	run := func() {
		if check == nil {
			report(true)
			return
		}
		checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		err := check(checkCtx)
		if err != nil && ctx.Err() == nil {
			Logger.Debug("Plugin not ready", "error", err)
		}
		report(err == nil)
	}
	run()
	ticker := time.NewTicker(readinessInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}
