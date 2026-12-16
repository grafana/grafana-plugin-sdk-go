package grpcplugin

import (
	"github.com/grafana/authlib/authn"
	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	pluginv3 "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv3"
	"github.com/grafana/grafana-plugin-sdk-go/v3/service"
	plugin "github.com/hashicorp/go-plugin"
	"testing"

	"github.com/stretchr/testify/require"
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
		{name: "diagnostics", opts: testServerOptions{DiagnosticsServer: server}, key: pluginKeyDiagnostics},
		{name: "data", opts: testServerOptions{DataServer: server}, key: pluginKeyData},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plugins := tt.opts.PluginSet()
			require.Len(t, plugins, 5)
			require.Contains(t, plugins, tt.key)
			require.Contains(t, plugins, pluginKeyAdmission)
			require.Contains(t, plugins, pluginKeyConversion)
			require.Contains(t, plugins, pluginKeyRouter)
			require.Contains(t, plugins, pluginKeyDiagnostics)
			require.Contains(t, plugins, pluginKeyData)
		})
	}
}

func TestNewPluginSetIsEmptyWhenV3IsNotConfigured(t *testing.T) {
	require.Empty(t, (testServerOptions{}).PluginSet())
}

func TestClientPluginSet(t *testing.T) {
	plugins := ClientPluginSet()

	require.Len(t, plugins, 5)
	require.Contains(t, plugins, pluginKeyAdmission)
	require.Contains(t, plugins, pluginKeyConversion)
	require.Contains(t, plugins, pluginKeyRouter)
	require.Contains(t, plugins, pluginKeyDiagnostics)
	require.Contains(t, plugins, pluginKeyData)
}

type testServerOptions struct {
	AdmissionServer   pluginv3.AdmissionServiceServer
	ConversionServer  pluginv3.ConversionServiceServer
	RouteServer       pluginv3.RouteServiceServer
	DiagnosticsServer pluginv3.DiagnosticsServiceServer
	DataServer        pluginv3.DataServiceServer

	Authenticator authn.Authenticator

	PluginID string

	InsecureSkipAuthentication bool
}

func (opts testServerOptions) PluginSet() plugin.PluginSet {
	return NewPluginSet(service.Handlers{
		Admission: opts.AdmissionServer, Conversion: opts.ConversionServer,
		RouteHandler: opts.RouteServer, DataQuery: opts.DataServer,
	}, opts.DiagnosticsServer, auth.Settings{
		Authenticator: opts.Authenticator, InsecureSkipAuthentication: opts.InsecureSkipAuthentication,
	}, opts.PluginID)
}
