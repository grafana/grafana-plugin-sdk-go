// Package status is the old home of the error source API, now in package backend.
//
// The signatures below use backend's names, not this package's aliases, so that go fix
// in this repository has nothing to rewrite here.
//
// Deprecated: Use the error source names in [github.com/grafana/grafana-plugin-sdk-go/v3/backend],
// such as [backend.ErrorSource] and [backend.DownstreamError]. go fix -inline ./... moves callers
// to them. IsCancelledError has no replacement. This package is removed in a later alpha release.
package status

import (
	"context"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
)

// Source is [backend.ErrorSource].
//
//go:fix inline
type Source = backend.ErrorSource

// ErrorWithSource is [backend.ErrorWithSource].
//
//go:fix inline
type ErrorWithSource = backend.ErrorWithSource

// SourcePlugin is [backend.ErrorSourcePlugin].
//
//go:fix inline
const SourcePlugin = backend.ErrorSourcePlugin

// SourceDownstream is [backend.ErrorSourceDownstream].
//
//go:fix inline
const SourceDownstream = backend.ErrorSourceDownstream

// NewErrorWithSource calls [backend.NewErrorWithSource].
//
//go:fix inline
func NewErrorWithSource(err error, source backend.ErrorSource) backend.ErrorWithSource {
	return backend.NewErrorWithSource(err, source)
}

// DownstreamError calls [backend.DownstreamError].
//
//go:fix inline
func DownstreamError(err error) error { return backend.DownstreamError(err) }

// DownstreamErrorf calls [backend.DownstreamErrorf].
//
//go:fix inline
func DownstreamErrorf(format string, a ...any) error { return backend.DownstreamErrorf(format, a...) }

// PluginError calls [backend.PluginError].
//
//go:fix inline
func PluginError(err error) error { return backend.PluginError(err) }

// PluginErrorf calls [backend.PluginErrorf].
//
//go:fix inline
func PluginErrorf(format string, a ...any) error { return backend.PluginErrorf(format, a...) }

// IsDownstreamError calls [backend.IsDownstreamError].
//
//go:fix inline
func IsDownstreamError(err error) bool { return backend.IsDownstreamError(err) }

// IsDownstreamHTTPError calls [backend.IsDownstreamHTTPError].
//
//go:fix inline
func IsDownstreamHTTPError(err error) bool { return backend.IsDownstreamHTTPError(err) }

// IsPluginError calls [backend.IsPluginError].
//
//go:fix inline
func IsPluginError(err error) bool { return backend.IsPluginError(err) }

// InitSource calls [backend.InitErrorSource].
//
//go:fix inline
func InitSource(ctx context.Context) context.Context { return backend.InitErrorSource(ctx) }

// WithSource calls [backend.WithErrorSource].
//
//go:fix inline
func WithSource(ctx context.Context, s backend.ErrorSource) error {
	return backend.WithErrorSource(ctx, s)
}

// WithDownstreamSource calls [backend.WithDownstreamErrorSource].
//
//go:fix inline
func WithDownstreamSource(ctx context.Context) error { return backend.WithDownstreamErrorSource(ctx) }

// SourceFromContext calls [backend.ErrorSourceFromContext].
//
//go:fix inline
func SourceFromContext(ctx context.Context) backend.ErrorSource {
	return backend.ErrorSourceFromContext(ctx)
}

// SourceFromHTTPStatus calls [backend.ErrorSourceFromHTTPStatus].
//
//go:fix inline
func SourceFromHTTPStatus(statusCode int) backend.ErrorSource {
	return backend.ErrorSourceFromHTTPStatus(statusCode)
}
