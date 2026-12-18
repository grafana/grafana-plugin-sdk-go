package grpcplugin

import (
	"context"
	"errors"
	"fmt"
	"net"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"

	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	pluginproto "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	internal "github.com/grafana/grafana-plugin-sdk-go/v3/internal/grpcplugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/serve"
	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
)

const inProcessBufferSize = 1 << 20

// ServiceOptions configures how a host serves plugin handlers.
type ServiceOptions struct {
	// PluginID is the audience that covers every API group the handlers serve, as a plugin
	// process's ID is.
	PluginID string
	// Authentication verifies the access token on each request and puts the caller in the
	// handler's context, as it does in a plugin process. Requests are rejected without an
	// Authenticator unless InsecureSkipAuthentication is set.
	Authentication auth.Settings
}

// RegisterServices registers the services of handlers on a host's gRPC server, with the
// request checks a plugin process makes: group and version validation, and the token's
// audience and namespace. The server must verify access tokens before them, with the
// interceptors of auth.NewRequestAuthenticator(opts.Authentication) or its own that put
// the verified caller in the context. A request without a resource is answered healthy.
//
// Experimental: Plugin protocol v3 is a work in progress and may change or be removed
// without notice.
func RegisterServices(server *grpc.Server, handlers plugin.Handlers, opts ServiceOptions) error {
	var check func(context.Context, *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error)
	if handlers.CheckHealth != nil {
		check = handlers.CheckHealth.CheckHealth
	}
	services := internal.NewPluginSet(
		handlers.Admission, handlers.Conversion, handlers.CallRoute, handlers.QueryChunkedData,
		internal.NewHealthHandler(check, nil), nil, opts.Authentication, opts.PluginID,
	)
	_, err := serve.RegisterPlugins(server, services)
	return err
}

// NewInProcessClient serves handlers in the host's own process, and returns a client for them
// with the function that stops serving. A host that serves them for the life of the process
// need not call it.
//
// Requests go through an in-memory gRPC connection, so the handlers get what they get in a
// plugin process: the same access token checks, request validation, tracing and panic
// recovery. Request metrics are left to the host, and the host's own metrics are not served.
//
// The client sends no credentials: wrap it with WithAuthentication to exchange tokens for
// the caller.
//
// Experimental: Plugin protocol v3 is a work in progress and may change or be removed
// without notice.
func NewInProcessClient(handlers plugin.Handlers, opts ServiceOptions) (Client, func(), error) {
	server := grpc.NewServer(serve.InProcessServerOptions(opts.Authentication)...)
	if err := RegisterServices(server, handlers, opts); err != nil {
		return nil, nil, err
	}

	lis := bufconn.Listen(inProcessBufferSize)
	go func() {
		// Serve fails only on a listener error, and a bufconn has none until it is closed.
		if err := server.Serve(lis); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			logging.DefaultLogger.Error("The in-process plugin server stopped", "pluginId", opts.PluginID, "error", err)
		}
	}()
	conn, err := grpc.NewClient("passthrough:///in-process",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		server.Stop()
		return nil, nil, fmt.Errorf("connecting to the in-process plugin server: %w", err)
	}
	client, err := NewClientV3FromConn(conn, ClientV3Options{})
	if err != nil {
		_ = conn.Close()
		server.Stop()
		return nil, nil, err
	}
	return client, func() {
		_ = conn.Close()
		server.Stop()
	}, nil
}
