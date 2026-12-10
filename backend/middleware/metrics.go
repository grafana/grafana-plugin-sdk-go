package middleware

import (
	"context"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
)

// NewMetrics returns a [backend.HandlerMiddleware] that counts requests in the
// <namespace>_plugin_request_total counter, by endpoint, status and status source, and by
// plugin ID if includePluginID is true. It registers the counter on registerer.
func NewMetrics(registerer prometheus.Registerer, namespace string, includePluginID bool) backend.HandlerMiddleware {
	labelNames := []string{"endpoint", "status", "status_source"}

	if includePluginID {
		labelNames = append(labelNames, "plugin_id")
	}

	requestCounter := prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace,
		Subsystem: "plugin",
		Name:      "request_total",
		Help:      "The total amount of plugin requests",
	}, labelNames)

	registerer.MustRegister(requestCounter)

	return backend.HandlerMiddlewareFunc(func(next backend.Handler) backend.Handler {
		return &metricsMiddleware{
			BaseHandler:     backend.NewBaseHandler(next),
			requestCounter:  requestCounter,
			includePluginID: includePluginID,
		}
	})
}

type metricsMiddleware struct {
	backend.BaseHandler
	requestCounter  *prometheus.CounterVec
	includePluginID bool
}

type handlerWrapperFunc func(ctx context.Context) (backend.RequestStatus, error)

func (m *metricsMiddleware) instrumentRequest(ctx context.Context, pCtx backend.PluginContext, fn handlerWrapperFunc) error {
	status, err := fn(ctx)
	endpoint := backend.EndpointFromContext(ctx)

	labelValues := []string{endpoint.String(), status.String(), string(backend.ErrorSourceFromContext(ctx))}

	if m.includePluginID {
		labelValues = append(labelValues, pCtx.PluginID)
	}

	m.requestCounter.WithLabelValues(labelValues...).Inc()
	return err
}

func (m *metricsMiddleware) QueryData(ctx context.Context, req *backend.QueryDataRequest) (*backend.QueryDataResponse, error) {
	var resp *backend.QueryDataResponse
	err := m.instrumentRequest(ctx, req.PluginContext, func(ctx context.Context) (backend.RequestStatus, error) {
		var innerErr error
		resp, innerErr = m.BaseHandler.QueryData(ctx, req)
		return backend.RequestStatusFromQueryDataResponse(resp, innerErr), innerErr
	})

	return resp, err
}

func (m *metricsMiddleware) QueryChunkedData(ctx context.Context, req *backend.QueryChunkedDataRequest, w backend.ChunkedDataWriter) error {
	observer, writer := recordChunkedErrors(w)
	return m.instrumentRequest(ctx, req.PluginContext, func(ctx context.Context) (backend.RequestStatus, error) {
		err := m.BaseHandler.QueryChunkedData(ctx, req, writer)
		return observer.requestStatus(err), err
	})
}

func (m *metricsMiddleware) CallResource(ctx context.Context, req *backend.CallResourceRequest, sender backend.CallResourceResponseSender) error {
	return m.instrumentRequest(ctx, req.PluginContext, func(ctx context.Context) (backend.RequestStatus, error) {
		innerErr := m.BaseHandler.CallResource(ctx, req, sender)
		return backend.RequestStatusFromError(innerErr), innerErr
	})
}

func (m *metricsMiddleware) CheckHealth(ctx context.Context, req *backend.CheckHealthRequest) (*backend.CheckHealthResult, error) {
	var resp *backend.CheckHealthResult
	err := m.instrumentRequest(ctx, req.PluginContext, func(ctx context.Context) (backend.RequestStatus, error) {
		var innerErr error
		resp, innerErr = m.BaseHandler.CheckHealth(ctx, req)
		return backend.RequestStatusFromError(innerErr), innerErr
	})

	return resp, err
}

func (m *metricsMiddleware) CollectMetrics(ctx context.Context, req *backend.CollectMetricsRequest) (*backend.CollectMetricsResult, error) {
	var resp *backend.CollectMetricsResult
	err := m.instrumentRequest(ctx, req.PluginContext, func(ctx context.Context) (backend.RequestStatus, error) {
		var innerErr error
		resp, innerErr = m.BaseHandler.CollectMetrics(ctx, req)
		return backend.RequestStatusFromError(innerErr), innerErr
	})
	return resp, err
}

func (m *metricsMiddleware) SubscribeStream(ctx context.Context, req *backend.SubscribeStreamRequest) (*backend.SubscribeStreamResponse, error) {
	var resp *backend.SubscribeStreamResponse
	err := m.instrumentRequest(ctx, req.PluginContext, func(ctx context.Context) (backend.RequestStatus, error) {
		var innerErr error
		resp, innerErr = m.BaseHandler.SubscribeStream(ctx, req)
		return backend.RequestStatusFromError(innerErr), innerErr
	})
	return resp, err
}

func (m *metricsMiddleware) PublishStream(ctx context.Context, req *backend.PublishStreamRequest) (*backend.PublishStreamResponse, error) {
	var resp *backend.PublishStreamResponse
	err := m.instrumentRequest(ctx, req.PluginContext, func(ctx context.Context) (backend.RequestStatus, error) {
		var innerErr error
		resp, innerErr = m.BaseHandler.PublishStream(ctx, req)
		return backend.RequestStatusFromError(innerErr), innerErr
	})
	return resp, err
}

func (m *metricsMiddleware) RunStream(ctx context.Context, req *backend.RunStreamRequest, sender *backend.StreamSender) error {
	err := m.instrumentRequest(ctx, req.PluginContext, func(ctx context.Context) (backend.RequestStatus, error) {
		innerErr := m.BaseHandler.RunStream(ctx, req, sender)
		return backend.RequestStatusFromError(innerErr), innerErr
	})
	return err
}

// chunkedErrors keeps the last error written for each query of a chunked response, as
// backend's own chunked middlewares do.
type chunkedErrors struct {
	result backend.QueryDataResponse
}

func recordChunkedErrors(w backend.ChunkedDataWriter) (*chunkedErrors, backend.ChunkedDataWriter) {
	errs := &chunkedErrors{result: backend.QueryDataResponse{Responses: backend.Responses{}}}
	return errs, backend.ObserveChunkedErrors(w, func(refID string, _ backend.Status, err error, _ backend.ErrorSource) {
		errs.result.Responses[refID] = backend.DataResponse{Error: err}
	})
}

// requestStatus reads the result. Call it only after the handler returns and all writes finish.
func (r *chunkedErrors) requestStatus(err error) backend.RequestStatus {
	return backend.RequestStatusFromQueryDataResponse(&r.result, err)
}
