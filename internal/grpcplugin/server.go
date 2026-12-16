package grpcplugin

import (
	"context"

	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	plugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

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

// NewPluginSet returns the go-plugin registrations for the supplied handlers.
// Only configured services are registered.
//
// Experimental: Plugin protocol v3 is a work in progress and may change or be
// removed without notice.
func NewPluginSet(
	admission pluginproto.AdmissionServiceServer,
	conversion pluginproto.ConversionServiceServer,
	route pluginproto.RouteServiceServer,
	data pluginproto.DataServiceServer,
	diagnostics pluginproto.DiagnosticsServiceServer,
	authentication auth.Settings,
	pluginID string,
) plugin.PluginSet {
	pSet := make(plugin.PluginSet)
	// A nil Authenticator rejects requests unless authentication is explicitly skipped.
	auth := serverAuth{
		verifies: authentication.Authenticator != nil,
		pluginID: pluginID,
		insecure: authentication.Authenticator == nil && authentication.InsecureSkipAuthentication,
	}

	if admission != nil {
		pSet[pluginKeyAdmission] = &admissionGRPCPlugin{server: &authenticatedAdmissionServer{admission, auth}}
	}
	if conversion != nil {
		pSet[pluginKeyConversion] = &conversionGRPCPlugin{server: &authenticatedConversionServer{conversion, auth}}
	}
	if route != nil {
		pSet[pluginKeyRouter] = &routeGRPCPlugin{server: &authenticatedRouteServer{route, auth}}
	}
	if diagnostics != nil {
		pSet[pluginKeyDiagnostics] = &diagnosticsGRPCPlugin{server: &authenticatedDiagnosticsServer{diagnostics, auth}}
	}
	if data != nil {
		pSet[pluginKeyData] = &dataGRPCPlugin{server: &authenticatedDataServer{data, auth}}
	}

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
	pluginproto.AdmissionServiceServer
	pluginproto.ConversionServiceServer
	pluginproto.RouteServiceServer
	pluginproto.DiagnosticsServiceServer
	pluginproto.DataServiceServer
}

// UnimplementedV3Server is the stub that plugin authors embed to implement the
// grafana.plugin.v3 API. Embedding it makes the V3 opt-in explicit and supplies
// default (gRPC "Unimplemented") handlers for every V3 RPC, so a plugin only
// needs to override the RPCs it actually serves.
//
// Experimental: Plugin protocol v3 is a work in progress and may change or be
// removed without notice.
type UnimplementedV3Server struct {
	pluginproto.UnimplementedAdmissionServiceServer
	pluginproto.UnimplementedConversionServiceServer
	pluginproto.UnimplementedRouteServiceServer
	pluginproto.UnimplementedDiagnosticsServiceServer
	pluginproto.UnimplementedDataServiceServer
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
	server pluginproto.AdmissionServiceServer
}

func (p *admissionGRPCPlugin) GRPCServer(_ *plugin.GRPCBroker, s *grpc.Server) error {
	pluginproto.RegisterAdmissionServiceServer(s, p.server)
	return nil
}

func (*admissionGRPCPlugin) GRPCClient(_ context.Context, _ *plugin.GRPCBroker, c *grpc.ClientConn) (any, error) {
	return pluginproto.NewAdmissionServiceClient(c), nil
}

type conversionGRPCPlugin struct {
	plugin.NetRPCUnsupportedPlugin
	plugin.GRPCPlugin
	server pluginproto.ConversionServiceServer
}

func (p *conversionGRPCPlugin) GRPCServer(_ *plugin.GRPCBroker, s *grpc.Server) error {
	pluginproto.RegisterConversionServiceServer(s, p.server)
	return nil
}

func (*conversionGRPCPlugin) GRPCClient(_ context.Context, _ *plugin.GRPCBroker, c *grpc.ClientConn) (any, error) {
	return pluginproto.NewConversionServiceClient(c), nil
}

type routeGRPCPlugin struct {
	plugin.NetRPCUnsupportedPlugin
	plugin.GRPCPlugin
	server pluginproto.RouteServiceServer
}

func (p *routeGRPCPlugin) GRPCServer(_ *plugin.GRPCBroker, s *grpc.Server) error {
	pluginproto.RegisterRouteServiceServer(s, p.server)
	return nil
}

func (*routeGRPCPlugin) GRPCClient(_ context.Context, _ *plugin.GRPCBroker, c *grpc.ClientConn) (any, error) {
	return pluginproto.NewRouteServiceClient(c), nil
}

type diagnosticsGRPCPlugin struct {
	plugin.NetRPCUnsupportedPlugin
	plugin.GRPCPlugin
	server pluginproto.DiagnosticsServiceServer
}

func (p *diagnosticsGRPCPlugin) GRPCServer(_ *plugin.GRPCBroker, s *grpc.Server) error {
	pluginproto.RegisterDiagnosticsServiceServer(s, p.server)
	return nil
}

func (*diagnosticsGRPCPlugin) GRPCClient(_ context.Context, _ *plugin.GRPCBroker, c *grpc.ClientConn) (any, error) {
	return pluginproto.NewDiagnosticsServiceClient(c), nil
}

type dataGRPCPlugin struct {
	plugin.NetRPCUnsupportedPlugin
	plugin.GRPCPlugin
	server pluginproto.DataServiceServer
}

func (p *dataGRPCPlugin) GRPCServer(_ *plugin.GRPCBroker, s *grpc.Server) error {
	pluginproto.RegisterDataServiceServer(s, p.server)
	return nil
}

func (*dataGRPCPlugin) GRPCClient(_ context.Context, _ *plugin.GRPCBroker, c *grpc.ClientConn) (any, error) {
	return pluginproto.NewDataServiceClient(c), nil
}
