package proxy_test

import (
	"context"
	"encoding/pem"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/proxy"
	"github.com/grafana/grafana-plugin-sdk-go/v3/config"
)

func TestClientCfgFromGrafanaConfig(t *testing.T) {
	t.Run("GrafanaConfigFromContext", func(t *testing.T) {
		tcs := []struct {
			name                   string
			cfg                    *config.GrafanaCfg
			expectedFeatureToggles config.FeatureToggles
			expectedProxy          *proxy.ClientCfg
		}{
			{
				name:                   "nil config",
				cfg:                    nil,
				expectedFeatureToggles: config.NewGrafanaCfg(nil).FeatureToggles(),
				expectedProxy:          nil,
			},
			{
				name:                   "empty config",
				cfg:                    &config.GrafanaCfg{},
				expectedFeatureToggles: config.NewGrafanaCfg(nil).FeatureToggles(),
				expectedProxy:          nil,
			},
			{
				name:                   "nil config map",
				cfg:                    config.NewGrafanaCfg(nil),
				expectedFeatureToggles: config.NewGrafanaCfg(nil).FeatureToggles(),
				expectedProxy:          nil,
			},
			{
				name:                   "empty config map",
				cfg:                    config.NewGrafanaCfg(make(map[string]string)),
				expectedFeatureToggles: config.NewGrafanaCfg(nil).FeatureToggles(),
				expectedProxy:          nil,
			},
			{
				name: "feature toggles and proxy enabled",
				cfg: config.NewGrafanaCfg(map[string]string{
					config.EnabledFeatures:                   "TestFeature",
					proxy.PluginSecureSocksProxyEnabled:      "true",
					proxy.PluginSecureSocksProxyProxyAddress: "localhost:1234",
					proxy.PluginSecureSocksProxyServerName:   "localhost",
					proxy.PluginSecureSocksProxyClientKey:    "clientKey",
					proxy.PluginSecureSocksProxyClientCert:   "clientCert",
					proxy.PluginSecureSocksProxyRootCAs:      "rootCACert",
				}),
				expectedFeatureToggles: config.NewGrafanaCfg(map[string]string{
					config.EnabledFeatures: "TestFeature",
				}).FeatureToggles(),
				expectedProxy: &proxy.ClientCfg{
					ClientCert:   "clientCert",           // nolint:staticcheck
					ClientKey:    "clientKey",            // nolint:staticcheck
					RootCAs:      []string{"rootCACert"}, // nolint:staticcheck
					ProxyAddress: "localhost:1234",
					ServerName:   "localhost",
				},
			},
			{
				name: "feature toggles enabled and proxy disabled",
				cfg: config.NewGrafanaCfg(map[string]string{
					config.EnabledFeatures:                   "TestFeature",
					proxy.PluginSecureSocksProxyEnabled:      "false",
					proxy.PluginSecureSocksProxyProxyAddress: "localhost:1234",
					proxy.PluginSecureSocksProxyServerName:   "localhost",
					proxy.PluginSecureSocksProxyClientKey:    "clientKey",
					proxy.PluginSecureSocksProxyClientCert:   "clientCert",
					proxy.PluginSecureSocksProxyRootCAs:      "rootCACert",
				}),
				expectedFeatureToggles: config.NewGrafanaCfg(map[string]string{
					config.EnabledFeatures: "TestFeature",
				}).FeatureToggles(),
				expectedProxy: nil,
			},
			{
				name: "feature toggles disabled and proxy enabled",
				cfg: config.NewGrafanaCfg(map[string]string{
					config.EnabledFeatures:                   "",
					proxy.PluginSecureSocksProxyEnabled:      "true",
					proxy.PluginSecureSocksProxyProxyAddress: "localhost:1234",
					proxy.PluginSecureSocksProxyServerName:   "localhost",
					proxy.PluginSecureSocksProxyClientKey:    "clientKey",
					proxy.PluginSecureSocksProxyClientCert:   "clientCert",
					proxy.PluginSecureSocksProxyRootCAs:      "rootCACert",
				}),
				expectedFeatureToggles: config.NewGrafanaCfg(map[string]string{
					config.EnabledFeatures: "",
				}).FeatureToggles(),
				expectedProxy: &proxy.ClientCfg{
					ClientCert:   "clientCert",           // nolint:staticcheck
					ClientKey:    "clientKey",            // nolint:staticcheck
					RootCAs:      []string{"rootCACert"}, // nolint:staticcheck
					ProxyAddress: "localhost:1234",
					ServerName:   "localhost",
				},
			},
			{
				name: "feature toggles disabled and insecure proxy enabled",
				cfg: config.NewGrafanaCfg(map[string]string{
					config.EnabledFeatures:                    "",
					proxy.PluginSecureSocksProxyEnabled:       "true",
					proxy.PluginSecureSocksProxyProxyAddress:  "localhost:1234",
					proxy.PluginSecureSocksProxyServerName:    "localhost",
					proxy.PluginSecureSocksProxyClientKey:     "clientKey",
					proxy.PluginSecureSocksProxyClientCert:    "clientCert",
					proxy.PluginSecureSocksProxyRootCAs:       "rootCACert",
					proxy.PluginSecureSocksProxyAllowInsecure: "true",
				}),
				expectedFeatureToggles: config.NewGrafanaCfg(map[string]string{
					config.EnabledFeatures: "",
				}).FeatureToggles(),
				expectedProxy: &proxy.ClientCfg{
					ClientCert:    "clientCert",           // nolint:staticcheck
					ClientKey:     "clientKey",            // nolint:staticcheck
					RootCAs:       []string{"rootCACert"}, // nolint:staticcheck
					ProxyAddress:  "localhost:1234",
					ServerName:    "localhost",
					AllowInsecure: true,
				},
			},
			{
				name: "feature toggles disabled and secure proxy enabled with file contents",
				cfg: config.NewGrafanaCfg(map[string]string{
					config.EnabledFeatures:                         "",
					proxy.PluginSecureSocksProxyEnabled:            "true",
					proxy.PluginSecureSocksProxyProxyAddress:       "localhost:1234",
					proxy.PluginSecureSocksProxyServerName:         "localhost",
					proxy.PluginSecureSocksProxyClientKey:          "./clientKey",
					proxy.PluginSecureSocksProxyClientCert:         "./clientCert",
					proxy.PluginSecureSocksProxyRootCAs:            "./rootCACert ./rootCACert2",
					proxy.PluginSecureSocksProxyClientKeyContents:  "clientKey",
					proxy.PluginSecureSocksProxyClientCertContents: "clientCert",
					proxy.PluginSecureSocksProxyRootCAsContents:    "rootCACert,rootCACert2",
					proxy.PluginSecureSocksProxyAllowInsecure:      "true",
				}),
				expectedFeatureToggles: config.NewGrafanaCfg(map[string]string{
					config.EnabledFeatures: "",
				}).FeatureToggles(),
				expectedProxy: &proxy.ClientCfg{
					ClientCert:    "./clientCert", // nolint:staticcheck
					ClientCertVal: "clientCert",
					ClientKey:     "./clientKey", // nolint:staticcheck
					ClientKeyVal:  "clientKey",
					RootCAs:       []string{"./rootCACert", "./rootCACert2"}, // nolint:staticcheck
					RootCAsVals:   []string{"rootCACert", "rootCACert2"},
					ProxyAddress:  "localhost:1234",
					ServerName:    "localhost",
					AllowInsecure: true,
				},
			},
		}

		for _, tc := range tcs {
			ctx := config.WithGrafanaConfig(context.Background(), tc.cfg)
			cfg := config.GrafanaConfigFromContext(ctx)

			require.Equal(t, tc.expectedFeatureToggles, cfg.FeatureToggles())
			clientCfg, err := proxy.ClientCfgFromGrafanaConfig(cfg)
			assert.NoError(t, err)

			require.Equal(t, tc.expectedProxy, clientCfg)
		}
	})
}

// config.ProxyHash reads the client key contents under its own copy of the key name.
func TestProxyHashReadsClientKeyContents(t *testing.T) {
	key := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte{1, 2, 3, 4}})
	cfg := config.NewGrafanaCfg(map[string]string{proxy.PluginSecureSocksProxyClientKeyContents: string(key)})
	require.NotEmpty(t, cfg.ProxyHash())
}
