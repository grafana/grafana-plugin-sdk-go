package backend_test

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/handlertest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
)

// The lines go to io.Discard at debug, the default plugin level, so this measures their encoding only.
func BenchmarkLoggerMiddlewareQueryData(b *testing.B) {
	handler, err := backend.HandlerFromMiddlewares(handlertest.Handler{
		QueryDataFunc: func(context.Context, *backend.QueryDataRequest) (*backend.QueryDataResponse, error) {
			return backend.NewQueryDataResponse(), nil
		},
	}, backend.NewLoggerMiddleware(nil))
	if err != nil {
		b.Fatal(err)
	}
	logger := logging.NewSLogLogger(logging.NewPluginHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelDebug})).With(
		"pluginId", "example-datasource", "pluginVersion", "1.2.3", "endpoint", "queryData",
		"dsName", "example", "dsUid", "a1b2c3d4e5f6g7", "uname", "user@example.com",
	)
	ctx := logging.Context(context.Background(), logger)
	req := &backend.QueryDataRequest{}

	for b.Loop() {
		if _, err := handler.QueryData(ctx, req); err != nil {
			b.Fatal(err)
		}
	}
}
