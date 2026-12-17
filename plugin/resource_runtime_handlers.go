package plugin

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sync"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

// WithResourceRuntime registers runtimes for one API group and resource across versions.
// Call it once per resource type before serving. Each registration has its own
// factory and cache options. Duplicate registrations return an error.
// It wraps Handlers and Close, preserving direct handlers and existing cleanup.
// Set direct handlers and custom cleanup before registering runtimes; do not
// replace them afterward. On error, the config is unchanged.
func (c *Config) WithResourceRuntime(resource schema.GroupResource, factory ResourceRuntimeFactory, options ...ResourceRuntimeOption) error {
	if _, exists := c.resourceRuntimes[resource]; exists {
		return fmt.Errorf("resource runtime already registered for %s", resource)
	}
	runtime, err := newResourceRuntimeManager(c.Handlers, resource, factory, options...)
	if err != nil {
		return err
	}
	registered := maps.Clone(c.resourceRuntimes)
	if registered == nil {
		registered = make(map[schema.GroupResource]struct{})
	}
	registered[resource] = struct{}{}
	previousClose := c.Close
	c.Handlers = runtime.config().Handlers
	c.Close = sync.OnceValue(func() error {
		err := runtime.close()
		if previousClose != nil {
			err = errors.Join(err, previousClose())
		}
		return err
	})
	c.resourceRuntimes = registered
	return nil
}

func (r *resourceRuntimeManager) config() Config {
	h := r.direct
	h.RouteHandler = r.routeHandler()
	h.DataQuery = r.dataQuery()
	h.Health = r.health()
	return Config{Handlers: h, Close: r.close}
}

// dataQuery returns a service that dispatches queries using their settings parent.
func (r *resourceRuntimeManager) dataQuery() pluginproto.DataServiceServer {
	return &runtimeDataHandler{runtime: r}
}

// routeHandler returns a service for routes carrying a parent. Routes without a
// parent use the direct handler, when configured. Parents must include group and
// version, and their namespace must match the request, including an empty namespace.
func (r *resourceRuntimeManager) routeHandler() pluginproto.RouteServiceServer {
	return &runtimeRouteHandler{runtime: r}
}

// health returns the resource health handler. Run keeps resource-less health
// checks on the process's Healthy callback without consulting this runtime.
func (r *resourceRuntimeManager) health() pluginproto.HealthServiceServer {
	return HealthCheckFunc(r.checkHealth)
}

type runtimeDataHandler struct {
	pluginproto.UnimplementedDataServiceServer
	runtime *resourceRuntimeManager
}

func (h *runtimeDataHandler) QueryChunkedData(req *pluginproto.QueryChunkedDataRequest, stream grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error {
	if !h.runtime.matches(req.GetResource()) {
		if h.runtime.direct.DataQuery != nil {
			return h.runtime.direct.DataQuery.QueryChunkedData(req, stream)
		}
		return unmanagedResourceError(req.GetResource())
	}
	entry, err := h.runtime.acquire(stream.Context(), req.GetResource())
	if err != nil {
		return err
	}
	defer h.runtime.release(entry)
	if entry.handlers.DataQuery == nil {
		if h.runtime.direct.DataQuery != nil {
			return h.runtime.direct.DataQuery.QueryChunkedData(req, stream)
		}
		return status.Error(codes.Unimplemented, "resource runtime does not serve data queries")
	}
	return entry.handlers.DataQuery.QueryChunkedData(req, stream)
}

type runtimeRouteHandler struct {
	pluginproto.UnimplementedRouteServiceServer
	runtime *resourceRuntimeManager
}

func (h *runtimeRouteHandler) CallRoute(req *pluginproto.CallRouteRequest, stream grpc.ServerStreamingServer[pluginproto.CallRouteResponse]) error {
	parent := req.GetResource()
	if parent != nil {
		if parent.GetNamespace() != req.GetNamespace() {
			return status.Error(codes.InvalidArgument, "parent namespace does not match route namespace")
		}
		if parent.GetGroup() != "" && req.GetGroup() != "" && parent.GetGroup() != req.GetGroup() {
			return status.Error(codes.InvalidArgument, "parent group does not match route group")
		}
	}
	if !h.runtime.matches(parent) {
		if h.runtime.direct.RouteHandler != nil {
			return h.runtime.direct.RouteHandler.CallRoute(req, stream)
		}
		return unmanagedResourceError(parent)
	}
	entry, err := h.runtime.acquire(stream.Context(), parent)
	if err != nil {
		return err
	}
	defer h.runtime.release(entry)
	if entry.handlers.RouteHandler == nil {
		if h.runtime.direct.RouteHandler != nil {
			return h.runtime.direct.RouteHandler.CallRoute(req, stream)
		}
		return status.Error(codes.Unimplemented, "resource runtime does not serve routes")
	}
	return entry.handlers.RouteHandler.CallRoute(req, stream)
}

func (r *resourceRuntimeManager) checkHealth(ctx context.Context, req *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
	if !r.matches(req.GetResource()) {
		if r.direct.Health != nil {
			return r.direct.Health.CheckHealth(ctx, req)
		}
		return nil, unmanagedResourceError(req.GetResource())
	}
	entry, err := r.acquire(ctx, req.GetResource())
	if err != nil {
		return nil, err
	}
	defer r.release(entry)
	if entry.handlers.Health == nil {
		if r.direct.Health != nil {
			return r.direct.Health.CheckHealth(ctx, req)
		}
		return nil, status.Error(codes.Unimplemented, "resource runtime does not serve resource health")
	}
	return entry.handlers.Health.CheckHealth(ctx, req)
}

func (r *resourceRuntimeManager) matches(parent *pluginproto.ResourceObject) bool {
	return parent != nil && parent.GetGroup() == r.resource.Group && parent.GetResource() == r.resource.Resource
}

func unmanagedResourceError(parent *pluginproto.ResourceObject) error {
	if parent == nil {
		return status.Error(codes.InvalidArgument, "managed handler requires a parent resource")
	}
	return status.Error(codes.Unimplemented, "no handler for resource type")
}
