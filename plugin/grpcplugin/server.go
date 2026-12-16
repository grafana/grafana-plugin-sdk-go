package grpcplugin

import (
	"context"

	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/service"
	plugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"

	pluginv3 "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv3"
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
// When any service is configured, omitted services use unimplemented stubs.
//
// Experimental: Plugin protocol v3 is a work in progress and may change or be
// removed without notice.
func NewPluginSet(handlers service.Handlers, diagnostics service.DiagnosticsService, authentication auth.Settings, pluginID string) plugin.PluginSet {
	pSet := make(plugin.PluginSet)
	if handlers.Admission == nil && handlers.Conversion == nil && handlers.RouteHandler == nil && diagnostics == nil && handlers.DataQuery == nil {
		return pSet
	}

	fallback := &UnimplementedV3Server{}
	admissionServer := handlers.Admission
	if admissionServer == nil {
		admissionServer = fallback
	}
	conversionServer := handlers.Conversion
	if conversionServer == nil {
		conversionServer = fallback
	}
	routeServer := handlers.RouteHandler
	if routeServer == nil {
		routeServer = fallback
	}
	diagnosticsServer := diagnostics
	if diagnosticsServer == nil {
		diagnosticsServer = fallback
	}
	dataServer := handlers.DataQuery
	if dataServer == nil {
		dataServer = fallback
	}

	// A nil Authenticator rejects requests unless authentication is explicitly skipped.
	auth := serverAuth{
		verifies: authentication.Authenticator != nil,
		pluginID: pluginID,
		insecure: authentication.Authenticator == nil && authentication.InsecureSkipAuthentication,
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
