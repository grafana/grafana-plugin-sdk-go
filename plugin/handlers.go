package plugin

import (
	"context"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

// Handlers groups the services registered by a plugin.
type Handlers struct {
	// CallRoute serves custom routes, including settings resources paths.
	// Settings routes receive the settings object as their request parent.
	// Proxy paths are handled by Grafana Router and do not reach this handler.
	CallRoute pluginproto.RouteServiceServer

	// Admission validates and mutates resources before storage. Without it,
	// the admission service is not registered, and hosts allow every request.
	Admission pluginproto.AdmissionServiceServer

	// Conversion converts resources between versions.
	Conversion pluginproto.ConversionServiceServer

	// QueryData answers data queries.
	QueryData pluginproto.DataServiceServer

	// CheckHealth checks the settings resource supplied on a request.
	CheckHealth pluginproto.HealthServiceServer
}

// Instance holds handlers and shared cleanup for one parent resource revision.
// InstanceFactoryFunc constructs it; ManageInstances manages its lifetime.
type Instance struct {
	// CallRoute serves custom routes, including settings resources paths.
	// Settings routes receive the settings object as their request parent.
	// Proxy paths are handled by Grafana Router and do not reach this handler.
	CallRoute pluginproto.RouteServiceServer

	// QueryData answers data queries.
	QueryData pluginproto.DataServiceServer

	// CheckHealth checks the settings resource supplied on a request.
	CheckHealth pluginproto.HealthServiceServer

	// Close releases shared dependencies once, after all requests using this
	// entry finish. It is also called when the factory returns handlers with an error.
	Close func() error
}

// CheckHealthHandlerFunc adapts a function to pluginproto.HealthServiceServer.
type CheckHealthHandlerFunc func(context.Context, *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error)

func (f CheckHealthHandlerFunc) CheckHealth(ctx context.Context, req *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
	return f(ctx, req)
}
