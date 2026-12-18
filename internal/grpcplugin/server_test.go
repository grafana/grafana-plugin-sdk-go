package grpcplugin

import (
	"testing"

	"github.com/grafana/authlib/authn"
	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	plugin "github.com/hashicorp/go-plugin"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
)

func TestNewPluginSet(t *testing.T) {
	server := UnimplementedV3Server{}

	tests := []struct {
		name string
		opts testServerOptions
		key  string
	}{
		{name: "admission", opts: testServerOptions{AdmissionServer: server}, key: pluginKeyAdmission},
		{name: "conversion", opts: testServerOptions{ConversionServer: server}, key: pluginKeyConversion},
		{name: "route", opts: testServerOptions{RouteServer: server}, key: pluginKeyRouter},
		{name: "health", opts: testServerOptions{HealthServer: server}, key: "v3-health"},
		{name: "metrics", opts: testServerOptions{MetricsServer: server}, key: "v3-metrics"},
		{name: "data", opts: testServerOptions{DataServer: server}, key: pluginKeyData},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plugins := tt.opts.PluginSet()
			require.Len(t, plugins, 1)
			require.Contains(t, plugins, tt.key)
			grpcServer := grpc.NewServer()
			defer grpcServer.Stop()
			require.NoError(t, plugins[tt.key].(plugin.GRPCPlugin).GRPCServer(nil, grpcServer))
			require.Len(t, grpcServer.GetServiceInfo(), 1)
			if tt.name == "health" {
				require.Contains(t, grpcServer.GetServiceInfo(), "grafana.plugin.v3.HealthService")
			}
			if tt.name == "metrics" {
				require.Contains(t, grpcServer.GetServiceInfo(), "grafana.plugin.v3.MetricsService")
			}
		})
	}
}

func TestNewPluginSetIsEmptyWhenV3IsNotConfigured(t *testing.T) {
	require.Empty(t, (testServerOptions{}).PluginSet())
}

func TestClientPluginSet(t *testing.T) {
	plugins := ClientPluginSet()

	require.Len(t, plugins, 6)
	require.Contains(t, plugins, pluginKeyAdmission)
	require.Contains(t, plugins, pluginKeyConversion)
	require.Contains(t, plugins, pluginKeyRouter)
	require.Contains(t, plugins, pluginKeyHealth)
	require.Contains(t, plugins, pluginKeyMetrics)
	require.Contains(t, plugins, pluginKeyData)
}

type testServerOptions struct {
	AdmissionServer  pluginproto.AdmissionServiceServer
	ConversionServer pluginproto.ConversionServiceServer
	RouteServer      pluginproto.RouteServiceServer
	HealthServer     pluginproto.HealthServiceServer
	MetricsServer    pluginproto.MetricsServiceServer
	DataServer       pluginproto.QueryChunkedDataServer

	Authenticator authn.Authenticator

	PluginID string

	InsecureSkipAuthentication bool
}

func (opts testServerOptions) PluginSet() plugin.PluginSet {
	return NewPluginSet(
		opts.AdmissionServer, opts.ConversionServer, opts.RouteServer, opts.DataServer,
		opts.HealthServer, opts.MetricsServer, auth.Settings{
			Authenticator: opts.Authenticator, InsecureSkipAuthentication: opts.InsecureSkipAuthentication,
		}, opts.PluginID)
}
