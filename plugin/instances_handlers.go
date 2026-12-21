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
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/grpcplugin"
)

// ManageInstances registers instances for one API group and resource across versions.
// Call it once per resource type before serving. Each registration has its own
// factory and cache. Shared, plugin and resource settings override InstanceDefaults.
// Set Manifest.ID before registration to use [plugin.<id>.instances].
// Duplicate registrations return an error.
// It wraps Handlers and Close, preserving direct handlers and existing cleanup.
// Set direct handlers and custom cleanup before registering instances; do not
// replace them afterward. On error, the config is unchanged.
func (config *RunOpts) ManageInstances(resource schema.GroupResource, factory InstanceFactoryFunc) error {
	if _, exists := config.managedResources[resource]; exists {
		return fmt.Errorf("instances already registered for resource type %s", resource)
	}
	manager, err := newInstanceManager(config.Manifest.ID, config.Handlers, resource, factory, config.InstanceDefaults)
	if err != nil {
		return err
	}
	registered := maps.Clone(config.managedResources)
	if registered == nil {
		registered = make(map[schema.GroupResource]struct{})
	}
	registered[resource] = struct{}{}
	previousClose := config.Close
	config.Handlers = manager.handlers()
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

func (r *instanceManager) handlers() Handlers {
	h := r.direct
	h.CallRoute = r
	h.QueryChunkedData = r
	h.CheckHealth = r
	return h
}

func (r *instanceManager) QueryChunkedData(req *pluginproto.QueryChunkedDataRequest, stream grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error {
	if !r.matches(req.GetResource()) {
		if r.direct.QueryChunkedData != nil {
			return r.direct.QueryChunkedData.QueryChunkedData(req, stream)
		}
		return unmanagedResourceError(req.GetResource())
	}
	entry, err := r.acquire(stream.Context(), req.GetResource())
	if err != nil {
		return err
	}
	defer r.release(entry)
	if entry.handlers.QueryChunkedData == nil {
		if r.direct.QueryChunkedData != nil {
			return r.direct.QueryChunkedData.QueryChunkedData(req, stream)
		}
		return status.Error(codes.Unimplemented, "instance does not serve data queries")
	}
	return entry.handlers.QueryChunkedData.QueryChunkedData(req, stream)
}

func (r *instanceManager) CallRoute(req *pluginproto.CallRouteRequest, stream grpc.ServerStreamingServer[pluginproto.CallRouteResponse]) error {
	if err := grpcplugin.ValidateRouteScope(req); err != nil {
		return err
	}
	req = grpcplugin.WithRouteNamespace(req)
	parent := req.GetResource()
	if !r.matches(parent) {
		if r.direct.CallRoute != nil {
			return r.direct.CallRoute.CallRoute(req, stream)
		}
		return unmanagedResourceError(parent)
	}
	entry, err := r.acquire(stream.Context(), parent)
	if err != nil {
		return err
	}
	defer r.release(entry)
	if entry.handlers.CallRoute == nil {
		if r.direct.CallRoute != nil {
			return r.direct.CallRoute.CallRoute(req, stream)
		}
		return status.Error(codes.Unimplemented, "instance does not serve routes")
	}
	return entry.handlers.CallRoute.CallRoute(req, stream)
}

func (r *instanceManager) CheckHealth(ctx context.Context, req *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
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
