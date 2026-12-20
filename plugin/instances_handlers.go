package plugin

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

// ManageInstances registers instances for one API group and resource across versions.
// Call it once per resource type before serving. Each registration has its own
// factory and cache options. Options override InstanceDefaults. Operator settings
// override code defaults. Set Manifest.ID before registration to use settings
// under [plugin.<id>.instances].
// Duplicate registrations return an error.
// It wraps Handlers and Close, preserving direct handlers and existing cleanup.
// Set direct handlers and custom cleanup before registering instances; do not
// replace them afterward. On error, the config is unchanged.
func (config *RunOpts) ManageInstances(resource schema.GroupResource, factory InstanceFactoryFunc, options ...InstanceOption) error {
	if _, exists := config.managedResources[resource]; exists {
		return fmt.Errorf("instances already registered for resource type %s", resource)
	}
	options = slices.Concat(config.InstanceDefaults, options)
	manager, err := newInstanceManager(config.Manifest.ID, config.Handlers, resource, factory, options...)
	if err != nil {
		return err
	}
	registered := maps.Clone(config.managedResources)
	if registered == nil {
		registered = make(map[schema.GroupResource]struct{})
	}
	registered[resource] = struct{}{}
	previousClose := config.Close
	config.Handlers = manager.config().Handlers
	config.Close = sync.OnceValue(func() error {
		err := manager.close()
		if previousClose != nil {
			err = errors.Join(err, previousClose())
		}
		return err
	})
	config.managedResources = registered
	return nil
}

func (r *instanceManager) config() RunOpts {
	h := r.direct
	h.CallRoute = r.routeHandler()
	h.QueryChunkedData = r.dataQuery()
	h.CheckHealth = r.health()
	return RunOpts{Handlers: h, Close: r.close}
}

// dataQuery returns a service that dispatches queries using their settings parent.
func (r *instanceManager) dataQuery() pluginproto.DataServiceServer {
	return &instanceDataHandler{manager: r}
}

// routeHandler returns a service for routes carrying a parent. Routes without a
// parent use the direct handler, when configured. Parents must include group and
// version, and their namespace must match the request, including an empty namespace.
func (r *instanceManager) routeHandler() pluginproto.RouteServiceServer {
	return &instanceRouteHandler{manager: r}
}

// health returns the resource health handler. Run keeps resource-less health
// checks on the process's Healthy callback without consulting this instance.
func (r *instanceManager) health() pluginproto.HealthServiceServer {
	return CheckHealthHandlerFunc(r.checkHealth)
}

type instanceDataHandler struct {
	pluginproto.UnimplementedDataServiceServer
	manager *instanceManager
}

func (h *instanceDataHandler) QueryChunkedData(req *pluginproto.QueryChunkedDataRequest, stream grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error {
	if !h.manager.matches(req.GetResource()) {
		if h.manager.direct.QueryChunkedData != nil {
			return h.manager.direct.QueryChunkedData.QueryChunkedData(req, stream)
		}
		return unmanagedResourceError(req.GetResource())
	}
	entry, err := h.manager.acquire(stream.Context(), req.GetResource())
	if err != nil {
		return err
	}
	defer h.manager.release(entry)
	if entry.handlers.QueryChunkedData == nil {
		if h.manager.direct.QueryChunkedData != nil {
			return h.manager.direct.QueryChunkedData.QueryChunkedData(req, stream)
		}
		return status.Error(codes.Unimplemented, "instance does not serve data queries")
	}
	return entry.handlers.QueryChunkedData.QueryChunkedData(req, stream)
}

type instanceRouteHandler struct {
	pluginproto.UnimplementedRouteServiceServer
	manager *instanceManager
}

func (h *instanceRouteHandler) CallRoute(req *pluginproto.CallRouteRequest, stream grpc.ServerStreamingServer[pluginproto.CallRouteResponse]) error {
	parent := req.GetResource()
	if parent != nil {
		if parent.GetNamespace() != req.GetNamespace() {
			return status.Error(codes.InvalidArgument, "parent namespace does not match route namespace")
		}
		if parent.GetGroup() != "" && req.GetGroup() != "" && parent.GetGroup() != req.GetGroup() {
			return status.Error(codes.InvalidArgument, "parent group does not match route group")
		}
	}
	if !h.manager.matches(parent) {
		if h.manager.direct.CallRoute != nil {
			return h.manager.direct.CallRoute.CallRoute(req, stream)
		}
		return unmanagedResourceError(parent)
	}
	entry, err := h.manager.acquire(stream.Context(), parent)
	if err != nil {
		return err
	}
	defer h.manager.release(entry)
	if entry.handlers.CallRoute == nil {
		if h.manager.direct.CallRoute != nil {
			return h.manager.direct.CallRoute.CallRoute(req, stream)
		}
		return status.Error(codes.Unimplemented, "instance does not serve routes")
	}
	return entry.handlers.CallRoute.CallRoute(req, stream)
}

func (r *instanceManager) checkHealth(ctx context.Context, req *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
	if !r.matches(req.GetResource()) {
		if r.direct.CheckHealth != nil {
			return r.direct.CheckHealth.CheckHealth(ctx, req)
		}
		return nil, unmanagedResourceError(req.GetResource())
	}
	entry, err := r.acquire(ctx, req.GetResource())
	if err != nil {
		return nil, err
	}
	defer r.release(entry)
	if entry.handlers.CheckHealth == nil {
		if r.direct.CheckHealth != nil {
			return r.direct.CheckHealth.CheckHealth(ctx, req)
		}
		return nil, status.Error(codes.Unimplemented, "instance does not serve resource health")
	}
	return entry.handlers.CheckHealth.CheckHealth(ctx, req)
}

func (r *instanceManager) matches(parent *pluginproto.ResourceObject) bool {
	return parent != nil && parent.GetGroup() == r.resource.Group && parent.GetResource() == r.resource.Resource
}

func unmanagedResourceError(parent *pluginproto.ResourceObject) error {
	if parent == nil {
		return status.Error(codes.InvalidArgument, "managed handler requires a parent resource")
	}
	return status.Error(codes.Unimplemented, "no handler for resource type")
}
