package plugin

import (
	"context"
	"errors"
	"net/http"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/backend/app"
	"github.com/grafana/grafana-plugin-sdk-go/backend/instancemgmt"
	"github.com/grafana/grafana-plugin-sdk-go/backend/resource/httpadapter"
)

// The app's handlers move to v3's interfaces: migrate rewrites these assertions.
var (
	_ backend.CallResourceHandler = (*App)(nil)
	_ backend.CheckHealthHandler  = (*App)(nil)
)

// Settings holds the settings the last instance was made with.
type Settings struct{ last backend.AppInstanceSettings }

// WithSettings returns a factory that records the settings, then makes the instance with next.
// Both factory types become plugin.InstanceFactoryFunc.
func WithSettings(s *Settings, next app.InstanceFactoryFunc) app.InstanceFactoryFunc {
	return func(ctx context.Context, settings backend.AppInstanceSettings) (instancemgmt.Instance, error) {
		s.last = settings
		return next(ctx, settings)
	}
}

// NewProxyFactory returns a factory whose result type is the factory's function type.
func NewProxyFactory(target string) func(context.Context, backend.AppInstanceSettings) (instancemgmt.Instance, error) {
	return func(context.Context, backend.AppInstanceSettings) (instancemgmt.Instance, error) {
		if target == "" {
			return nil, errors.New("no target")
		}
		return &proxy{target: target, handler: httpadapter.New(http.NotFoundHandler())}, nil
	}
}

// NewSettingsProxy returns what a constructor returns, which is not an instance: the return
// becomes a plugin.Instance with the proxy's handlers.
func NewSettingsProxy(_ context.Context, settings backend.AppInstanceSettings) (instancemgmt.Instance, error) {
	return newProxy(settings)
}

// ProxyFactory returns a factory literal that returns what newProxy returns. The literal's err
// shadows the function's.
func ProxyFactory() (app.InstanceFactoryFunc, error) {
	var err error
	return func(_ context.Context, settings backend.AppInstanceSettings) (instancemgmt.Instance, error) {
		return newProxy(settings)
	}, err
}

// newProxy makes a proxy to the target in the settings.
func newProxy(settings backend.AppInstanceSettings) (*proxy, error) {
	if len(settings.JSONData) == 0 {
		return nil, errors.New("no target")
	}
	return &proxy{target: string(settings.JSONData), handler: httpadapter.New(http.NotFoundHandler())}, nil
}

// proxy calls its handler's CallResource, so the handler stays v0's, marked.
type proxy struct {
	target  string
	handler backend.CallResourceHandler
}

// CallResource serves the proxy's resources.
func (p *proxy) CallResource(ctx context.Context, req *backend.CallResourceRequest, sender backend.CallResourceResponseSender) error {
	return p.handler.CallResource(ctx, req, sender)
}

// CheckHealth sets the status from a variable, so it stays v0's, marked.
func (p *proxy) CheckHealth(_ context.Context, _ *backend.CheckHealthRequest) (*backend.CheckHealthResult, error) {
	status := backend.HealthStatusOk
	if p.target == "" {
		status = backend.HealthStatusError
	}
	return &backend.CheckHealthResult{Status: status}, nil
}
