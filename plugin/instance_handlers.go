package plugin

import (
	"context"
	"fmt"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

// ManagedService selects a service to dispatch through the instance cache.
type ManagedService int

const (
	ManagedRoutes ManagedService = iota
	ManagedData
	ManagedHealth
)

// Config returns the direct handlers with selected managed services and the
// manager's Close callback. Set plugin identity, runners and probes on the result
// before passing it to RunConfig or returning it from a Run constructor.
// Invalid selections return an error and a config with Close for cleanup.
func (m *InstanceManager) Config(services ...ManagedService) (Config, error) {
	config := Config{Close: m.Close}
	h := m.direct
	for _, service := range services {
		switch service {
		case ManagedRoutes:
			h.RouteHandler = m.RouteHandler()
		case ManagedData:
			h.DataQuery = m.DataQuery()
		case ManagedHealth:
			h.Health = m.Health()
		default:
			return config, fmt.Errorf("unknown managed service %d", service)
		}
	}
	config.Handlers = h
	return config, nil
}

// DataQuery returns a service that dispatches queries using their settings parent.
// Use Config for standard setup; this adapter supports custom composition.
func (m *InstanceManager) DataQuery() pluginproto.DataServiceServer {
	return &instanceDataHandler{manager: m}
}

// RouteHandler returns a service for routes carrying a parent. Routes without a
// parent use the direct handler, when configured. Parents must include group and
// version, and their namespace must match the request, including an empty namespace.
func (m *InstanceManager) RouteHandler() pluginproto.RouteServiceServer {
	return &instanceRouteHandler{manager: m}
}

// Health returns the resource health handler. Run keeps resource-less health
// checks on the process's Healthy callback without consulting this manager.
func (m *InstanceManager) Health() pluginproto.HealthServiceServer {
	return HealthCheckFunc(m.checkHealth)
}

type instanceDataHandler struct {
	pluginproto.UnimplementedDataServiceServer
	manager *InstanceManager
}

func (h *instanceDataHandler) QueryChunkedData(req *pluginproto.QueryChunkedDataRequest, stream grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error {
	if req.GetResource() == nil && h.manager.direct.DataQuery != nil {
		return h.manager.direct.DataQuery.QueryChunkedData(req, stream)
	}
	entry, err := h.manager.acquire(stream.Context(), req.GetResource())
	if err != nil {
		return err
	}
	defer h.manager.release(entry)
	if entry.instance.DataQuery == nil {
		if h.manager.direct.DataQuery != nil {
			return h.manager.direct.DataQuery.QueryChunkedData(req, stream)
		}
		return status.Error(codes.Unimplemented, "managed instance does not serve data queries")
	}
	return entry.instance.DataQuery.QueryChunkedData(req, stream)
}

type instanceRouteHandler struct {
	pluginproto.UnimplementedRouteServiceServer
	manager *InstanceManager
}

func (h *instanceRouteHandler) CallRoute(req *pluginproto.CallRouteRequest, stream grpc.ServerStreamingServer[pluginproto.CallRouteResponse]) error {
	if req.GetResource() == nil && h.manager.direct.RouteHandler != nil {
		return h.manager.direct.RouteHandler.CallRoute(req, stream)
	}
	parent := req.GetResource()
	if parent != nil {
		if parent.GetNamespace() != req.GetNamespace() {
			return status.Error(codes.InvalidArgument, "parent namespace does not match route namespace")
		}
		if parent.GetGroup() != "" && req.GetGroup() != "" && parent.GetGroup() != req.GetGroup() {
			return status.Error(codes.InvalidArgument, "parent group does not match route group")
		}
	}
	entry, err := h.manager.acquire(stream.Context(), parent)
	if err != nil {
		return err
	}
	defer h.manager.release(entry)
	if entry.instance.RouteHandler == nil {
		if h.manager.direct.RouteHandler != nil {
			return h.manager.direct.RouteHandler.CallRoute(req, stream)
		}
		return status.Error(codes.Unimplemented, "managed instance does not serve routes")
	}
	return entry.instance.RouteHandler.CallRoute(req, stream)
}

func (m *InstanceManager) checkHealth(ctx context.Context, req *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
	if req.GetResource() == nil && m.direct.Health != nil {
		return m.direct.Health.CheckHealth(ctx, req)
	}
	entry, err := m.acquire(ctx, req.GetResource())
	if err != nil {
		return nil, err
	}
	defer m.release(entry)
	if entry.instance.Health == nil {
		if m.direct.Health != nil {
			return m.direct.Health.CheckHealth(ctx, req)
		}
		return nil, status.Error(codes.Unimplemented, "managed instance does not serve resource health")
	}
	return entry.instance.Health.CheckHealth(ctx, req)
}
