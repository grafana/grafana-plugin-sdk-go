package grpcplugin

import (
	internal "github.com/grafana/grafana-plugin-sdk-go/v4/internal/grpcplugin"
	plugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"
)

// Client calls admission, conversion, routes, health, metrics and data queries without gRPC call options.
type Client = internal.Client

// AdmissionClient reviews resource admission requests.
type AdmissionClient = internal.AdmissionClient

// ConversionClient converts resources between API versions.
type ConversionClient = internal.ConversionClient

// HealthClient checks resource and process health.
type HealthClient = internal.HealthClient

// MetricsClient collects process metrics for the host.
type MetricsClient = internal.MetricsClient

// RouteClient calls routes and receives their response stream.
type RouteClient = internal.RouteClient

// DataClient calls data queries and receives their response stream.
type DataClient = internal.DataClient

// ClientV3Options configures how host requests to a plugin are authenticated.
type ClientV3Options = internal.ClientV3Options

// ClientPluginSet returns the client registrations for the v3 protocol.
func ClientPluginSet() plugin.PluginSet { return internal.ClientPluginSet() }

// NewClientV3 dispenses clients for all grafana.plugin.v3 services from a
// negotiated go-plugin client connection. With a TokenExchanger, requests are
// authenticated as described by WithAuthentication.
//
// Experimental: Plugin protocol v3 is a work in progress and may change or be
// removed without notice.
func NewClientV3(rpcClient plugin.ClientProtocol, opts ClientV3Options) (Client, error) {
	return internal.NewClientV3(rpcClient, opts)
}

// NewClientV3FromConn returns a client for the grafana.plugin.v3 services on
// conn, for plugins reached without go-plugin, such as a remote plugin host.
// With a TokenExchanger, requests are authenticated as described by
// WithAuthentication.
//
// Experimental: Plugin protocol v3 is a work in progress and may change or be
// removed without notice.
func NewClientV3FromConn(conn grpc.ClientConnInterface, opts ClientV3Options) (Client, error) {
	return internal.NewClientV3FromConn(conn, opts)
}

// WithAuthentication returns a client that sends each request through next with
// an access token exchanged for the caller in the request context's AuthInfo.
// It prefers the caller's signed access token, preserving an existing actor
// chain, and otherwise exchanges the caller's signed ID token. The token is
// scoped to the request's namespace when it has a single one, and otherwise to
// the caller's. See ClientV3Options for the audience and service identities.
//
// Experimental: Plugin protocol v3 is a work in progress and may change or be
// removed without notice.
func WithAuthentication(next Client, opts ClientV3Options) (Client, error) {
	return internal.WithAuthentication(next, opts)
}
