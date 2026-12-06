package backend

import (
	"context"
	"strconv"

	"github.com/grafana/authlib/types"

	"github.com/grafana/grafana-plugin-sdk-go/internal/tenant"
)

// newNamespaceTenantMiddleware sets the tenant of each call to the stack its
// PluginContext's namespace names, replacing any the caller sent in gRPC
// metadata. Server mode uses it: there, no Grafana host sets the tenant, and the
// namespace is what the caller's access token was checked against.
func newNamespaceTenantMiddleware() HandlerMiddleware {
	return HandlerMiddlewareFunc(func(next Handler) Handler {
		return &namespaceTenantMiddleware{BaseHandler: NewBaseHandler(next)}
	})
}

type namespaceTenantMiddleware struct {
	BaseHandler
}

func (m *namespaceTenantMiddleware) setup(ctx context.Context, pCtx PluginContext) context.Context {
	ns, err := types.ParseNamespace(pCtx.Namespace)
	if err != nil || ns.StackID < 1 {
		return ctx
	}
	return tenant.WithTenant(ctx, strconv.FormatInt(ns.StackID, 10))
}

func (m *namespaceTenantMiddleware) QueryData(ctx context.Context, req *QueryDataRequest) (*QueryDataResponse, error) {
	if req != nil {
		ctx = m.setup(ctx, req.PluginContext)
	}
	return m.BaseHandler.QueryData(ctx, req)
}

func (m *namespaceTenantMiddleware) QueryChunkedData(ctx context.Context, req *QueryChunkedDataRequest, w ChunkedDataWriter) error {
	if req != nil {
		ctx = m.setup(ctx, req.PluginContext)
	}
	return m.BaseHandler.QueryChunkedData(ctx, req, w)
}

func (m *namespaceTenantMiddleware) CallResource(ctx context.Context, req *CallResourceRequest, sender CallResourceResponseSender) error {
	if req != nil {
		ctx = m.setup(ctx, req.PluginContext)
	}
	return m.BaseHandler.CallResource(ctx, req, sender)
}

func (m *namespaceTenantMiddleware) CheckHealth(ctx context.Context, req *CheckHealthRequest) (*CheckHealthResult, error) {
	if req != nil {
		ctx = m.setup(ctx, req.PluginContext)
	}
	return m.BaseHandler.CheckHealth(ctx, req)
}

func (m *namespaceTenantMiddleware) CollectMetrics(ctx context.Context, req *CollectMetricsRequest) (*CollectMetricsResult, error) {
	if req != nil {
		ctx = m.setup(ctx, req.PluginContext)
	}
	return m.BaseHandler.CollectMetrics(ctx, req)
}

func (m *namespaceTenantMiddleware) SubscribeStream(ctx context.Context, req *SubscribeStreamRequest) (*SubscribeStreamResponse, error) {
	if req != nil {
		ctx = m.setup(ctx, req.PluginContext)
	}
	return m.BaseHandler.SubscribeStream(ctx, req)
}

func (m *namespaceTenantMiddleware) PublishStream(ctx context.Context, req *PublishStreamRequest) (*PublishStreamResponse, error) {
	if req != nil {
		ctx = m.setup(ctx, req.PluginContext)
	}
	return m.BaseHandler.PublishStream(ctx, req)
}

func (m *namespaceTenantMiddleware) RunStream(ctx context.Context, req *RunStreamRequest, sender *StreamSender) error {
	if req != nil {
		ctx = m.setup(ctx, req.PluginContext)
	}
	return m.BaseHandler.RunStream(ctx, req, sender)
}
