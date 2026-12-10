package grpcplugin

import (
	"context"

	"github.com/grafana/authlib/authn"
	plugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"

	pluginv3 "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv3"
)

// ServeOpts contains options for serving plugins. When at least one service is
// configured, PluginSet registers all v3 service names and uses unimplemented
// stubs for omitted services so clients can negotiate the v3 protocol as a
// unit.
//
// Experimental: Plugin protocol v3 is a work in progress and may change or be
// removed without notice.
type ServeOpts struct {
	AdmissionServer  pluginv3.AdmissionServiceServer
	ConversionServer pluginv3.ConversionServiceServer
	RouteServer      pluginv3.RouteServiceServer
	// DiagnosticsServer answers health checks and metrics collection.
	DiagnosticsServer pluginv3.DiagnosticsServiceServer
	// DataServer answers data queries.
	DataServer pluginv3.DataServiceServer

	// Authenticator is the authenticator the plugin SDK verifies each request's
	// access token with (backend.ServeOpts.Authentication, which plugin.Run
	// sets): its server rejects a request without a single access token, or
	// with a separate ID token, before it reaches a service. The wrappers then
	// check the requested group and namespaces against the caller's AuthInfo.
	// Handlers remain responsible for resource authorization and object
	// validation. If nil, every request is rejected unless
	// InsecureSkipAuthentication is set.
	Authenticator authn.Authenticator

	// PluginID, when set, is accepted as an access token audience covering every
	// API group the plugin serves. Otherwise a token's audiences must include
	// the request's API group. Namespace checks apply either way.
	PluginID string

	// InsecureSkipAuthentication serves requests without verifying them when
	// Authenticator is nil. A request's access token is parsed without checking
	// its signature, or the request's audience and namespaces, so handlers get
	// the identity the token claims. Requests without a token are served with no
	// identity, and their outbound requests act as the plugin itself.
	// Use it only for local development.
	InsecureSkipAuthentication bool
}

const (
	pluginKeyAdmission  = "v3-admit"
	pluginKeyConversion = "v3-convert"
	pluginKeyRouter     = "v3-route"
	// pluginKeyDiagnostics is new in plugin-sdk v3: hosts built on app-sdk's
	// client do not dispense it, and plugins built on app-sdk do not serve it.
	pluginKeyDiagnostics = "v3-diagnostics"
	// pluginKeyData is new in plugin-sdk v3, like pluginKeyDiagnostics.
	pluginKeyData = "v3-data"
)

// PluginSet returns the go-plugin server registrations configured in opts.
//
// Experimental: Plugin protocol v3 is a work in progress and may change or be
// removed without notice.
func (opts ServeOpts) PluginSet() plugin.PluginSet {
	pSet := make(plugin.PluginSet)
	if opts.AdmissionServer == nil && opts.ConversionServer == nil && opts.RouteServer == nil && opts.DiagnosticsServer == nil && opts.DataServer == nil {
		return pSet
	}

	fallback := &UnimplementedV3Server{}
	admissionServer := opts.AdmissionServer
	if admissionServer == nil {
		admissionServer = fallback
	}
	conversionServer := opts.ConversionServer
	if conversionServer == nil {
		conversionServer = fallback
	}
	routeServer := opts.RouteServer
	if routeServer == nil {
		routeServer = fallback
	}
	diagnosticsServer := opts.DiagnosticsServer
	if diagnosticsServer == nil {
		diagnosticsServer = fallback
	}
	dataServer := opts.DataServer
	if dataServer == nil {
		dataServer = fallback
	}

	// A nil Authenticator rejects requests unless authentication is explicitly skipped.
	auth := serverAuth{
		verifies: opts.Authenticator != nil,
		pluginID: opts.PluginID,
		insecure: opts.Authenticator == nil && opts.InsecureSkipAuthentication,
	}
	admissionServer = &authenticatedAdmissionServer{admissionServer, auth}
	conversionServer = &authenticatedConversionServer{conversionServer, auth}
	routeServer = &authenticatedRouteServer{routeServer, auth}
	diagnosticsServer = &authenticatedDiagnosticsServer{diagnosticsServer, auth}
	dataServer = &authenticatedDataServer{dataServer, auth}

	pSet[pluginKeyAdmission] = &admissionGRPCPlugin{server: admissionServer}
	pSet[pluginKeyConversion] = &conversionGRPCPlugin{server: conversionServer}
	pSet[pluginKeyRouter] = &routeGRPCPlugin{server: routeServer}
	pSet[pluginKeyDiagnostics] = &diagnosticsGRPCPlugin{server: diagnosticsServer}
	pSet[pluginKeyData] = &dataGRPCPlugin{server: dataServer}

	return pSet
}

// ClientPluginSet returns the client-side go-plugin registrations needed to
// negotiate and dispense all grafana.plugin.v3 services.
//
// Experimental: Plugin protocol v3 is a work in progress and may change or be
// removed without notice.
func ClientPluginSet() plugin.PluginSet {
	return plugin.PluginSet{
		pluginKeyAdmission:   &admissionGRPCPlugin{},
		pluginKeyConversion:  &conversionGRPCPlugin{},
		pluginKeyRouter:      &routeGRPCPlugin{},
		pluginKeyDiagnostics: &diagnosticsGRPCPlugin{},
		pluginKeyData:        &dataGRPCPlugin{},
	}
}

// V3Server is implemented by plugins that serve the grafana.plugin.v3 API — the
// successor to the pluginv2 contract (proto/backend.proto on main).
//
// Unlike the legacy services (Data, Resource, Diagnostics, ...), the V3 service
// contracts are the generated gRPC interfaces themselves: there is
// intentionally no hand-written Go wrapper translating between the protobuf
// types and an SDK-native type. Implementations embed UnimplementedV3Server and
// override the RPCs they support.
//
// Experimental: Plugin protocol v3 is a work in progress and may change or be
// removed without notice.
type V3Server interface {
	pluginv3.AdmissionServiceServer
	pluginv3.ConversionServiceServer
	pluginv3.RouteServiceServer
	pluginv3.DiagnosticsServiceServer
	pluginv3.DataServiceServer
}

// UnimplementedV3Server is the stub that plugin authors embed to implement the
// grafana.plugin.v3 API. Embedding it makes the V3 opt-in explicit and supplies
// default (gRPC "Unimplemented") handlers for every V3 RPC, so a plugin only
// needs to override the RPCs it actually serves.
//
// Experimental: Plugin protocol v3 is a work in progress and may change or be
// removed without notice.
type UnimplementedV3Server struct {
	pluginv3.UnimplementedAdmissionServiceServer
	pluginv3.UnimplementedConversionServiceServer
	pluginv3.UnimplementedRouteServiceServer
	pluginv3.UnimplementedDiagnosticsServiceServer
	pluginv3.UnimplementedDataServiceServer
}

// Compile-time assurance that the stub satisfies the V3 contract.
var _ V3Server = UnimplementedV3Server{}

// The types below are thin go-plugin adapters. go-plugin dispenses plugins by
// name and requires each to implement plugin.GRPCPlugin; the generated code
// only provides Register*Server / New*Client. Each adapter registers the
// generated gRPC service with authentication wrappers when configured.

type admissionGRPCPlugin struct {
	plugin.NetRPCUnsupportedPlugin
	plugin.GRPCPlugin
	server pluginv3.AdmissionServiceServer
}

func (p *admissionGRPCPlugin) GRPCServer(_ *plugin.GRPCBroker, s *grpc.Server) error {
	pluginv3.RegisterAdmissionServiceServer(s, p.server)
	return nil
}

func (*admissionGRPCPlugin) GRPCClient(_ context.Context, _ *plugin.GRPCBroker, c *grpc.ClientConn) (any, error) {
	return pluginv3.NewAdmissionServiceClient(c), nil
}

type conversionGRPCPlugin struct {
	plugin.NetRPCUnsupportedPlugin
	plugin.GRPCPlugin
	server pluginv3.ConversionServiceServer
}

func (p *conversionGRPCPlugin) GRPCServer(_ *plugin.GRPCBroker, s *grpc.Server) error {
	pluginv3.RegisterConversionServiceServer(s, p.server)
	return nil
}

func (*conversionGRPCPlugin) GRPCClient(_ context.Context, _ *plugin.GRPCBroker, c *grpc.ClientConn) (any, error) {
	return pluginv3.NewConversionServiceClient(c), nil
}

type routeGRPCPlugin struct {
	plugin.NetRPCUnsupportedPlugin
	plugin.GRPCPlugin
	server pluginv3.RouteServiceServer
}

func (p *routeGRPCPlugin) GRPCServer(_ *plugin.GRPCBroker, s *grpc.Server) error {
	pluginv3.RegisterRouteServiceServer(s, p.server)
	return nil
}

func (*routeGRPCPlugin) GRPCClient(_ context.Context, _ *plugin.GRPCBroker, c *grpc.ClientConn) (any, error) {
	return pluginv3.NewRouteServiceClient(c), nil
}

type diagnosticsGRPCPlugin struct {
	plugin.NetRPCUnsupportedPlugin
	plugin.GRPCPlugin
	server pluginv3.DiagnosticsServiceServer
}

func (p *diagnosticsGRPCPlugin) GRPCServer(_ *plugin.GRPCBroker, s *grpc.Server) error {
	pluginv3.RegisterDiagnosticsServiceServer(s, p.server)
	return nil
}

func (*diagnosticsGRPCPlugin) GRPCClient(_ context.Context, _ *plugin.GRPCBroker, c *grpc.ClientConn) (any, error) {
	return pluginv3.NewDiagnosticsServiceClient(c), nil
}

type dataGRPCPlugin struct {
	plugin.NetRPCUnsupportedPlugin
	plugin.GRPCPlugin
	server pluginv3.DataServiceServer
}

func (p *dataGRPCPlugin) GRPCServer(_ *plugin.GRPCBroker, s *grpc.Server) error {
	pluginv3.RegisterDataServiceServer(s, p.server)
	return nil
}

func (*dataGRPCPlugin) GRPCClient(_ context.Context, _ *plugin.GRPCBroker, c *grpc.ClientConn) (any, error) {
	return pluginv3.NewDataServiceClient(c), nil
}
