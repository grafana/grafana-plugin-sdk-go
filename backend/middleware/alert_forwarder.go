package middleware

import (
	"context"
	"net/http"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/httpclient"
)

// FromAlertHeaderName is the header name used to mark a request as originating
// from the alerting engine. Mirrors ngalertmodels.FromAlertHeaderName in core
// Grafana.
const FromAlertHeaderName = "FromAlert"

// NewAlertForwarder returns a [backend.HandlerMiddleware] that propagates the
// "FromAlert" HTTP header from inbound plugin requests (QueryData, QueryChunkedData, CallResource,
// CheckHealth) to any outbound HTTP requests the plugin makes with an [httpclient] client.
// This lets downstream data sources detect that a query originates from the alerting engine.
func NewAlertForwarder() backend.HandlerMiddleware {
	return backend.HandlerMiddlewareFunc(func(next backend.Handler) backend.Handler {
		return &alertForwarder{
			BaseHandler: backend.NewBaseHandler(next),
		}
	})
}

type alertForwarder struct {
	backend.BaseHandler
}

func (m *alertForwarder) applyHeaders(ctx context.Context, pReq any) context.Context {
	if pReq == nil {
		return ctx
	}

	var alertVal string
	switch t := pReq.(type) {
	case *backend.QueryDataRequest:
		if val, exists := t.Headers[FromAlertHeaderName]; exists {
			alertVal = val
		}
	case *backend.QueryChunkedDataRequest:
		alertVal = t.Headers[FromAlertHeaderName]
	case *backend.CallResourceRequest:
		if vals, exists := t.Headers[FromAlertHeaderName]; exists && len(vals) > 0 {
			alertVal = vals[0]
		}
	case *backend.CheckHealthRequest:
		if val, exists := t.Headers[FromAlertHeaderName]; exists {
			alertVal = val
		}
	}

	// Only register the middleware if the header is actually set.
	if alertVal == "" {
		return ctx
	}

	ctx = httpclient.WithContextualMiddleware(ctx,
		httpclient.MiddlewareFunc(func(opts httpclient.Options, next http.RoundTripper) http.RoundTripper {
			return httpclient.RoundTripperFunc(func(req *http.Request) (*http.Response, error) {
				req.Header.Set(FromAlertHeaderName, alertVal)
				return next.RoundTrip(req)
			})
		}))

	return ctx
}

func (m *alertForwarder) QueryData(ctx context.Context, req *backend.QueryDataRequest) (*backend.QueryDataResponse, error) {
	if req == nil {
		return m.BaseHandler.QueryData(ctx, req)
	}

	ctx = m.applyHeaders(ctx, req)

	return m.BaseHandler.QueryData(ctx, req)
}

func (m *alertForwarder) QueryChunkedData(ctx context.Context, req *backend.QueryChunkedDataRequest, w backend.ChunkedDataWriter) error {
	if req != nil {
		ctx = m.applyHeaders(ctx, req)
	}
	return m.BaseHandler.QueryChunkedData(ctx, req, w)
}

func (m *alertForwarder) CallResource(ctx context.Context, req *backend.CallResourceRequest, sender backend.CallResourceResponseSender) error {
	if req == nil {
		return m.BaseHandler.CallResource(ctx, req, sender)
	}

	ctx = m.applyHeaders(ctx, req)

	return m.BaseHandler.CallResource(ctx, req, sender)
}

func (m *alertForwarder) CheckHealth(ctx context.Context, req *backend.CheckHealthRequest) (*backend.CheckHealthResult, error) {
	if req == nil {
		return m.BaseHandler.CheckHealth(ctx, req)
	}

	ctx = m.applyHeaders(ctx, req)

	return m.BaseHandler.CheckHealth(ctx, req)
}
