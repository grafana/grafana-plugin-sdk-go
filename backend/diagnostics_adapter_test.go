package backend

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/metadata"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/httpclient"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv2"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/tenant"
)

func TestCollectMetrcis(t *testing.T) {
	adapter := &diagnosticsSDKAdapter{
		metricGatherer: prometheus.DefaultGatherer,
	}
	res, err := adapter.CollectMetrics(context.Background(), &pluginv2.CollectMetricsRequest{})
	require.NoError(t, err)
	require.NotNil(t, res)
	require.NotNil(t, res.Metrics)
	require.NotNil(t, res.Metrics.Prometheus)

	reader := bytes.NewReader(res.Metrics.Prometheus)
	parser := expfmt.NewTextParser(model.UTF8Validation)
	mfs, err := parser.TextToMetricFamilies(reader)
	require.NoError(t, err)
	require.Contains(t, mfs, "go_gc_duration_seconds")
	require.Contains(t, mfs, "go_goroutines")
}

func TestGRPCServeOptsCheckHealth(t *testing.T) {
	for _, tc := range []struct {
		name    string
		handler CheckHealthHandler
		status  pluginv2.CheckHealthResponse_HealthStatus
		message string
	}{
		{
			name:    "no handler",
			status:  pluginv2.CheckHealthResponse_ERROR,
			message: "Health check not implemented by this plugin",
		},
		{
			name: "custom handler",
			handler: CheckHealthHandlerFunc(func(context.Context, *CheckHealthRequest) (*CheckHealthResult, error) {
				return &CheckHealthResult{Status: HealthStatusError}, nil
			}),
			status: pluginv2.CheckHealthResponse_ERROR,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts, err := GRPCServeOpts(ServeOpts{CheckHealthHandler: tc.handler})
			require.NoError(t, err)
			res, err := opts.DiagnosticsServer.CheckHealth(context.Background(), &pluginv2.CheckHealthRequest{
				PluginContext: &pluginv2.PluginContext{},
			})
			require.NoError(t, err)
			require.Equal(t, tc.status, res.Status)
			require.Equal(t, tc.message, res.Message)
		})
	}
}

func TestCheckHealth(t *testing.T) {
	t.Run("When check health handler not set should use default implementation", func(t *testing.T) {
		adapter := &diagnosticsSDKAdapter{}
		res, err := adapter.CheckHealth(context.Background(), &pluginv2.CheckHealthRequest{})
		require.NoError(t, err)
		require.NotNil(t, res)
		require.Equal(t, pluginv2.CheckHealthResponse_OK, res.Status)
		require.Empty(t, res.Message)
		require.Empty(t, res.JsonDetails)
	})

	t.Run("When check health handler set should call that", func(t *testing.T) {
		tcs := []struct {
			status              HealthStatus
			message             string
			jsonDetails         []byte
			errorSource         ErrorSource
			err                 error
			expectedStatus      pluginv2.CheckHealthResponse_HealthStatus
			expectedMessage     string
			expectedJSONDetails []byte
			expectedErrorSource string
			expectedError       bool
		}{
			{
				status:              HealthStatusUnknown,
				message:             "unknown",
				jsonDetails:         []byte("{}"),
				expectedStatus:      pluginv2.CheckHealthResponse_UNKNOWN,
				expectedMessage:     "unknown",
				expectedJSONDetails: []byte("{}"),
			},
			{
				status:              HealthStatusOk,
				message:             "all good",
				jsonDetails:         []byte("{}"),
				expectedStatus:      pluginv2.CheckHealthResponse_OK,
				expectedMessage:     "all good",
				expectedJSONDetails: []byte("{}"),
			},
			{
				status:              HealthStatusError,
				message:             "BOOM",
				jsonDetails:         []byte(`{"error": "boom"}`),
				errorSource:         ErrorSourceDownstream,
				expectedStatus:      pluginv2.CheckHealthResponse_ERROR,
				expectedMessage:     "BOOM",
				expectedJSONDetails: []byte(`{"error": "boom"}`),
				expectedErrorSource: "downstream",
			},
			{
				err:           errors.New("BOOM"),
				expectedError: true,
			},
		}

		for _, tc := range tcs {
			adapter := newDiagnosticsSDKAdapter(nil, &testCheckHealthHandler{
				status:      tc.status,
				message:     tc.message,
				jsonDetails: tc.jsonDetails,
				errorSource: tc.errorSource,
				err:         tc.err,
			})

			req := &pluginv2.CheckHealthRequest{
				PluginContext: &pluginv2.PluginContext{},
			}
			res, err := adapter.CheckHealth(context.Background(), req)
			if tc.expectedError {
				require.Error(t, err)
				require.Nil(t, res)
			} else {
				require.NoError(t, err)
				require.NotNil(t, res)
				require.Equal(t, tc.expectedStatus, res.Status)
				require.Equal(t, tc.expectedMessage, res.Message)
				require.Equal(t, tc.expectedJSONDetails, res.JsonDetails)
				require.Equal(t, tc.expectedErrorSource, res.ErrorSource)
			}
		}
	})

	t.Run("When check health handler returns a sourced error it should preserve the source in gRPC metadata", func(t *testing.T) {
		adapter := newDiagnosticsSDKAdapter(nil, &testCheckHealthHandler{
			err: DownstreamError(errors.New("BOOM")),
		})

		res, err := adapter.CheckHealth(context.Background(), &pluginv2.CheckHealthRequest{PluginContext: &pluginv2.PluginContext{}})
		require.Error(t, err)
		require.Nil(t, res)
		source, ok := ErrorSourceFromGrpcStatusError(initErrorSource(context.Background()), err)
		require.True(t, ok)
		require.Equal(t, ErrorSourceDownstream, source)
	})

	t.Run("When headers are present", func(t *testing.T) {
		handlers := Handlers{
			CheckHealthHandler: &testCheckHealthHandlerWithHeaders{},
		}
		handlerWithMw, err := HandlerFromMiddlewares(handlers, newHeaderMiddleware())
		require.NoError(t, err)
		adapter := newDiagnosticsSDKAdapter(nil, handlerWithMw)
		res, err := adapter.CheckHealth(context.Background(), &pluginv2.CheckHealthRequest{
			Headers: map[string]string{
				"Authorization": "Bearer 123",
			},
			PluginContext: &pluginv2.PluginContext{},
		})
		require.NoError(t, err)
		require.NotNil(t, res)
		require.Equal(t, pluginv2.CheckHealthResponse_OK, res.Status)
	})

	t.Run("When tenant information is attached to incoming context, it is propagated from adapter to handler", func(t *testing.T) {
		tid := "123456"
		handlers := Handlers{
			CheckHealthHandler: CheckHealthHandlerFunc(func(ctx context.Context, _ *CheckHealthRequest) (*CheckHealthResult, error) {
				require.Equal(t, tid, tenant.IDFromContext(ctx))
				return &CheckHealthResult{}, nil
			}),
		}
		handlerWithMw, err := HandlerFromMiddlewares(handlers, newTenantIDMiddleware())
		require.NoError(t, err)
		a := newDiagnosticsSDKAdapter(nil, handlerWithMw)

		ctx := metadata.NewIncomingContext(context.Background(), metadata.New(map[string]string{
			tenant.CtxKey: tid,
		}))
		_, err = a.CheckHealth(ctx, &pluginv2.CheckHealthRequest{
			PluginContext: &pluginv2.PluginContext{},
		})
		require.NoError(t, err)
	})
}

type testCheckHealthHandler struct {
	status      HealthStatus
	message     string
	jsonDetails []byte
	errorSource ErrorSource
	err         error
}

func (h *testCheckHealthHandler) CheckHealth(_ context.Context, _ *CheckHealthRequest) (*CheckHealthResult, error) {
	return &CheckHealthResult{
		Status:      h.status,
		Message:     h.message,
		JSONDetails: h.jsonDetails,
		ErrorSource: h.errorSource,
	}, h.err
}

type testCheckHealthHandlerWithHeaders struct{}

func (h *testCheckHealthHandlerWithHeaders) CheckHealth(ctx context.Context, _ *CheckHealthRequest) (*CheckHealthResult, error) {
	middlewares := httpclient.ContextualMiddlewareFromContext(ctx)
	if len(middlewares) == 0 {
		return &CheckHealthResult{
			Status:  HealthStatusError,
			Message: "no middleware found",
		}, nil
	}
	return &CheckHealthResult{
		Status: HealthStatusOk,
	}, nil
}
