package backend

import (
	"context"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/useragent"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/grafanacfg"
)

// Keys of the configuration Grafana passes with each request (GrafanaCfg).
const (
	ConcurrentQueryCount             = grafanacfg.ConcurrentQueryCount
	UserFacingDefaultError           = grafanacfg.UserFacingDefaultError
	SQLRowLimit                      = grafanacfg.SQLRowLimit
	SQLMaxOpenConnsDefault           = grafanacfg.SQLMaxOpenConnsDefault
	SQLMaxIdleConnsDefault           = grafanacfg.SQLMaxIdleConnsDefault
	SQLMaxConnLifetimeSecondsDefault = grafanacfg.SQLMaxConnLifetimeSecondsDefault
	ResponseLimit                    = grafanacfg.ResponseLimit
	LiveClientQueueMaxSize           = grafanacfg.LiveClientQueueMaxSize
)

// GrafanaCfg is the configuration Grafana passes with each request.
type GrafanaCfg = grafanacfg.GrafanaCfg

// SQLConfig is the SQL datasource configuration in GrafanaCfg (GrafanaCfg.SQL).
type SQLConfig = grafanacfg.SQLConfig

// NewGrafanaCfg returns the GrafanaCfg for the key-value pairs in m.
func NewGrafanaCfg(m map[string]string) *GrafanaCfg {
	return grafanacfg.NewGrafanaCfg(m)
}

// GrafanaConfigFromContext returns the GrafanaCfg in ctx, or an empty one.
func GrafanaConfigFromContext(ctx context.Context) *GrafanaCfg {
	return grafanacfg.GrafanaConfigFromContext(ctx)
}

// WithGrafanaConfig returns a copy of ctx that holds cfg.
func WithGrafanaConfig(ctx context.Context, cfg *GrafanaCfg) context.Context {
	return grafanacfg.WithGrafanaConfig(ctx, cfg)
}

// Deprecated: use useragent.FromContext instead.
func UserAgentFromContext(ctx context.Context) *useragent.UserAgent {
	return useragent.FromContext(ctx)
}

// Deprecated: use useragent.WithUserAgent instead.
func WithUserAgent(ctx context.Context, ua *useragent.UserAgent) context.Context {
	return useragent.WithUserAgent(ctx, ua)
}
