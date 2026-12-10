package httpsettings

import (
	"context"
	"testing"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/httpclient"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/proxy"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAppOptions(t *testing.T) {
	t.Run("options should translate settings as expected", func(t *testing.T) {
		tcs := []struct {
			instanceSettings      *backend.AppInstanceSettings
			expectedClientOptions httpclient.Options
		}{
			{
				instanceSettings:      &backend.AppInstanceSettings{},
				expectedClientOptions: httpclient.Options{},
			},
			{
				instanceSettings: &backend.AppInstanceSettings{
					JSONData: []byte("{ \"key\": \"value\" }"),
					DecryptedSecureJSONData: map[string]string{
						"sKey": "sValue",
					},
				},
				expectedClientOptions: httpclient.Options{
					CustomOptions: map[string]any{
						dataCustomOptionsKey: map[string]any{
							"key": "value",
						},
						secureDataCustomOptionsKey: map[string]string{
							"sKey": "sValue",
						},
					},
				},
			},
		}

		for _, tc := range tcs {
			opts, err := AppOptions(context.Background(), tc.instanceSettings)
			assert.NoError(t, err)
			if tc.expectedClientOptions.BasicAuth != nil {
				assert.Equal(t, tc.expectedClientOptions.BasicAuth, opts.BasicAuth)
			} else {
				assert.Nil(t, opts.BasicAuth)
			}

			if tc.expectedClientOptions.Labels != nil {
				assert.Equal(t, tc.expectedClientOptions.Labels, opts.Labels)
			}

			jsonData := JSONData(opts)
			expectedJSONData := JSONData(tc.expectedClientOptions)
			secureJSONData := SecureJSONData(opts)
			expectedSecureJSONData := SecureJSONData(tc.expectedClientOptions)

			if len(tc.expectedClientOptions.CustomOptions) > 0 {
				assert.Equal(t, tc.expectedClientOptions.CustomOptions, opts.CustomOptions)
				assert.Equal(t, expectedJSONData, jsonData)
				assert.Equal(t, expectedSecureJSONData, secureJSONData)
			} else {
				assert.Empty(t, opts.CustomOptions)
				assert.Empty(t, jsonData)
				assert.Empty(t, secureJSONData)
			}
		}
	})
}

func TestDataSourceOptions(t *testing.T) {
	t.Run("options should translate settings as expected", func(t *testing.T) {
		tcs := []struct {
			instanceSettings      *backend.DataSourceInstanceSettings
			expectedClientOptions httpclient.Options
		}{
			{
				instanceSettings:      &backend.DataSourceInstanceSettings{},
				expectedClientOptions: httpclient.Options{},
			},
			{
				instanceSettings: &backend.DataSourceInstanceSettings{
					Name:             "ds1",
					UID:              "uid1",
					User:             "user",
					Type:             "example-datasource",
					JSONData:         []byte("{}"),
					BasicAuthEnabled: true,
					BasicAuthUser:    "buser",
					DecryptedSecureJSONData: map[string]string{
						"basicAuthPassword": "bpwd",
						"password":          "pwd",
					},
				},
				expectedClientOptions: httpclient.Options{
					BasicAuth: &httpclient.BasicAuthOptions{
						User:     "buser",
						Password: "bpwd",
					},
					Labels: map[string]string{
						"datasource_name": "ds1",
						"datasource_uid":  "uid1",
						"datasource_type": "example-datasource",
					},
					CustomOptions: map[string]any{
						dataCustomOptionsKey: map[string]any{},
						secureDataCustomOptionsKey: map[string]string{
							"basicAuthPassword": "bpwd",
							"password":          "pwd",
						},
					},
				},
			},
			{
				instanceSettings: &backend.DataSourceInstanceSettings{
					Name:             "ds2",
					UID:              "uid2",
					Type:             "example-datasource-2",
					User:             "user",
					JSONData:         []byte("{}"),
					BasicAuthEnabled: false,
					BasicAuthUser:    "buser",
					DecryptedSecureJSONData: map[string]string{
						"basicAuthPassword": "bpwd",
						"password":          "pwd",
					},
				},
				expectedClientOptions: httpclient.Options{
					BasicAuth: &httpclient.BasicAuthOptions{
						User:     "user",
						Password: "pwd",
					},
					Labels: map[string]string{
						"datasource_name": "ds2",
						"datasource_uid":  "uid2",
						"datasource_type": "example-datasource-2",
					},
					CustomOptions: map[string]any{
						dataCustomOptionsKey: map[string]any{},
						secureDataCustomOptionsKey: map[string]string{
							"basicAuthPassword": "bpwd",
							"password":          "pwd",
						},
					},
				},
			},
			{
				instanceSettings: &backend.DataSourceInstanceSettings{
					JSONData: []byte("{ \"key\": \"value\" }"),
					DecryptedSecureJSONData: map[string]string{
						"sKey": "sValue",
					},
				},
				expectedClientOptions: httpclient.Options{
					CustomOptions: map[string]any{
						dataCustomOptionsKey: map[string]any{
							"key": "value",
						},
						secureDataCustomOptionsKey: map[string]string{
							"sKey": "sValue",
						},
					},
				},
			},
			{
				instanceSettings: &backend.DataSourceInstanceSettings{
					UID:                     "uid1",
					JSONData:                []byte("{ \"enableSecureSocksProxy\": true }"),
					DecryptedSecureJSONData: map[string]string{},
				},
				expectedClientOptions: httpclient.Options{
					ProxyOptions: &proxy.Options{
						Enabled: true,
						Auth: &proxy.AuthOptions{
							Username: "uid1",
						},
					},
					CustomOptions: map[string]any{
						dataCustomOptionsKey: map[string]any{
							"enableSecureSocksProxy": true,
						},
						secureDataCustomOptionsKey: map[string]string{},
					},
				},
			},
		}

		for _, tc := range tcs {
			opts, err := DataSourceOptions(context.Background(), tc.instanceSettings)
			assert.NoError(t, err)
			if tc.expectedClientOptions.BasicAuth != nil {
				assert.Equal(t, tc.expectedClientOptions.BasicAuth, opts.BasicAuth)
			} else {
				assert.Nil(t, opts.BasicAuth)
			}

			if tc.expectedClientOptions.Labels != nil {
				assert.Equal(t, tc.expectedClientOptions.Labels, opts.Labels)
			}

			jsonData := JSONData(opts)
			expectedJSONData := JSONData(tc.expectedClientOptions)
			secureJSONData := SecureJSONData(opts)
			expectedSecureJSONData := SecureJSONData(tc.expectedClientOptions)

			if len(tc.expectedClientOptions.CustomOptions) > 0 {
				assert.Equal(t, tc.expectedClientOptions.CustomOptions, opts.CustomOptions)
				assert.Equal(t, expectedJSONData, jsonData)
				assert.Equal(t, expectedSecureJSONData, secureJSONData)
			} else {
				assert.Empty(t, opts.CustomOptions)
				assert.Empty(t, jsonData)
				assert.Empty(t, secureJSONData)
			}
		}
	})
}

func TestCustomOptions(t *testing.T) {
	t.Run("Should be able to extract JSONData and SecureJSONData from custom options", func(t *testing.T) {
		opts := &httpclient.Options{}
		expectedJSONData := map[string]any{
			"key": "value",
		}
		expectedSecureJSONData := map[string]string{
			"sKey": "sValue",
		}
		setCustomOptions(opts, &settings{
			JSONData:       expectedJSONData,
			SecureJSONData: expectedSecureJSONData,
		})

		jsonData := JSONData(*opts)
		secureJSONData := SecureJSONData(*opts)

		require.Equal(t, expectedJSONData, jsonData)
		require.Equal(t, expectedSecureJSONData, secureJSONData)
	})

	t.Run("Should be able to extract JSONData and SecureJSONData from custom options", func(t *testing.T) {
		opts := &httpclient.Options{
			CustomOptions: map[string]any{},
		}
		incorrectJSONData := map[string]string{
			"key": "value",
		}
		incorrectSecureJSONData := map[string]any{
			"sKey": "sValue",
		}
		opts.CustomOptions[dataCustomOptionsKey] = incorrectJSONData
		opts.CustomOptions[secureDataCustomOptionsKey] = incorrectSecureJSONData

		jsonData := JSONData(*opts)
		secureJSONData := SecureJSONData(*opts)

		require.Empty(t, jsonData)
		require.Empty(t, secureJSONData)
	})
}

func TestProxyOptionsWithClientCfg(t *testing.T) {
	t.Run("proxyOptions should translate settings as expected", func(t *testing.T) {
		tcs := []struct {
			instanceSettings      *backend.DataSourceInstanceSettings
			proxyClientCfg        *proxy.ClientCfg
			expectedClientOptions *proxy.Options
		}{
			{
				instanceSettings:      &backend.DataSourceInstanceSettings{},
				expectedClientOptions: nil,
			},
			{
				instanceSettings: &backend.DataSourceInstanceSettings{
					Name:             "ds1",
					UID:              "uid1",
					User:             "user",
					Type:             "example-datasource",
					JSONData:         []byte("{ \"enableSecureSocksProxy\": false }"),
					BasicAuthEnabled: true,
					BasicAuthUser:    "buser",
				},
				expectedClientOptions: nil,
			},
			{
				instanceSettings: &backend.DataSourceInstanceSettings{
					Name:             "ds1",
					UID:              "uid1",
					User:             "user",
					Type:             "example-datasource",
					JSONData:         []byte("{ \"enableSecureSocksProxy\": true }"),
					BasicAuthEnabled: true,
					BasicAuthUser:    "buser",
				},
				expectedClientOptions: &proxy.Options{
					Enabled: true,
					Auth: &proxy.AuthOptions{
						Username: "uid1",
					},
					Timeouts:       &proxy.DefaultTimeoutOptions,
					DatasourceName: "ds1",
					DatasourceType: "example-datasource",
				},
			},
			{
				instanceSettings: &backend.DataSourceInstanceSettings{
					Name:             "ds1",
					UID:              "uid1",
					User:             "user",
					Type:             "example-datasource",
					JSONData:         []byte("{ \"enableSecureSocksProxy\": true, \"secureSocksProxyUsername\": \"username\" }"),
					BasicAuthEnabled: true,
					BasicAuthUser:    "buser",
					DecryptedSecureJSONData: map[string]string{
						"secureSocksProxyPassword": "pswd",
					},
				},
				expectedClientOptions: &proxy.Options{
					Enabled: true,
					Auth: &proxy.AuthOptions{
						Username: "username",
						Password: "pswd",
					},
					Timeouts:       &proxy.DefaultTimeoutOptions,
					DatasourceName: "ds1",
					DatasourceType: "example-datasource",
				},
			},
			{
				instanceSettings: &backend.DataSourceInstanceSettings{
					Name:             "ds1",
					UID:              "uid1",
					User:             "user",
					Type:             "example-datasource",
					JSONData:         []byte("{ \"enableSecureSocksProxy\": true, \"timeout\": 10, \"keepAlive\": 15 }"),
					BasicAuthEnabled: true,
					BasicAuthUser:    "buser",
				},
				expectedClientOptions: &proxy.Options{
					Enabled: true,
					Auth: &proxy.AuthOptions{
						Username: "uid1",
					},
					Timeouts: &proxy.TimeoutOptions{
						KeepAlive: time.Second * 15,
						Timeout:   time.Second * 10,
					},
					DatasourceName: "ds1",
					DatasourceType: "example-datasource",
				},
			},
			{
				instanceSettings: &backend.DataSourceInstanceSettings{
					Name:             "ds1",
					UID:              "uid1",
					User:             "user",
					Type:             "example-datasource",
					JSONData:         []byte("{ \"enableSecureSocksProxy\": true, \"timeout\": 10, \"keepAlive\": 15 }"),
					BasicAuthEnabled: true,
					BasicAuthUser:    "buser",
				},
				proxyClientCfg: &proxy.ClientCfg{
					ClientCert:   "<client-cert>",            // nolint:staticcheck
					ClientKey:    "123abc",                   // nolint:staticcheck
					RootCAs:      []string{"<root-ca-cert>"}, // nolint:staticcheck
					ProxyAddress: "10.1.2.3",
					ServerName:   "grafana-server",
				},
				expectedClientOptions: &proxy.Options{
					Enabled: true,
					Auth: &proxy.AuthOptions{
						Username: "uid1",
					},
					Timeouts: &proxy.TimeoutOptions{
						KeepAlive: time.Second * 15,
						Timeout:   time.Second * 10,
					},
					ClientCfg: &proxy.ClientCfg{
						ClientCert:   "<client-cert>",            // nolint:staticcheck
						ClientKey:    "123abc",                   // nolint:staticcheck
						RootCAs:      []string{"<root-ca-cert>"}, // nolint:staticcheck
						ProxyAddress: "10.1.2.3",
						ServerName:   "grafana-server",
					},
					DatasourceName: "ds1",
					DatasourceType: "example-datasource",
				},
			},
		}

		for _, tc := range tcs {
			opts, err := proxyOptions(tc.instanceSettings, tc.proxyClientCfg)
			assert.NoError(t, err)
			assert.Equal(t, tc.expectedClientOptions, opts)
		}
	})
}

func TestProxyOptions(t *testing.T) {
	tcs := []struct {
		name                  string
		instanceSettings      *backend.DataSourceInstanceSettings
		grafanaCfg            *backend.GrafanaCfg
		expectedClientOptions *proxy.Options
		err                   error
	}{
		{
			name: "Proxy options are configured when enableSecureSocksProxy is true",
			instanceSettings: &backend.DataSourceInstanceSettings{
				Name:                    "ds-name",
				Type:                    "example-datasource",
				JSONData:                []byte("{ \"enableSecureSocksProxy\": true, \"timeout\": 10, \"keepAlive\": 15, \"secureSocksProxyUsername\": \"user\" }"),
				DecryptedSecureJSONData: map[string]string{"secureSocksProxyPassword": "pass"},
			},
			grafanaCfg: backend.NewGrafanaCfg(
				map[string]string{
					proxy.PluginSecureSocksProxyEnabled:            "true",
					proxy.PluginSecureSocksProxyClientCert:         "/path/to/client-cert",
					proxy.PluginSecureSocksProxyClientCertContents: "client-cert-contents",
					proxy.PluginSecureSocksProxyClientKey:          "/path/to/client-key",
					proxy.PluginSecureSocksProxyClientKeyContents:  "client-key-contents",
					proxy.PluginSecureSocksProxyRootCAs:            "/path/to/root-ca",
					proxy.PluginSecureSocksProxyRootCAsContents:    "root-ca-contents",
					proxy.PluginSecureSocksProxyProxyAddress:       "localhost:1234",
					proxy.PluginSecureSocksProxyServerName:         "proxy-server",
					proxy.PluginSecureSocksProxyAllowInsecure:      "true",
				},
			),
			expectedClientOptions: &proxy.Options{
				Enabled:        true,
				DatasourceName: "ds-name",
				DatasourceType: "example-datasource",
				Auth: &proxy.AuthOptions{
					Username: "user",
					Password: "pass",
				},
				Timeouts: &proxy.TimeoutOptions{
					Timeout:   time.Second * 10,
					KeepAlive: time.Second * 15,
				},
				ClientCfg: &proxy.ClientCfg{
					ClientCert:    "/path/to/client-cert",       // nolint:staticcheck
					ClientKey:     "/path/to/client-key",        // nolint:staticcheck
					RootCAs:       []string{"/path/to/root-ca"}, // nolint:staticcheck
					ClientCertVal: "client-cert-contents",
					ClientKeyVal:  "client-key-contents",
					RootCAsVals:   []string{"root-ca-contents"},
					ProxyAddress:  "localhost:1234",
					ServerName:    "proxy-server",
					AllowInsecure: true,
				},
			},
		},
		{
			name: "Datasource UID becomes user name when secureSocksProxyUsername is not set",
			instanceSettings: &backend.DataSourceInstanceSettings{
				Name:                    "ds-name",
				UID:                     "ds-uid",
				Type:                    "example-datasource",
				JSONData:                []byte("{ \"enableSecureSocksProxy\": true, \"timeout\": 10, \"keepAlive\": 15 }"),
				DecryptedSecureJSONData: map[string]string{"secureSocksProxyPassword": "pass"},
			},
			grafanaCfg: backend.NewGrafanaCfg(
				map[string]string{
					proxy.PluginSecureSocksProxyEnabled:            "true",
					proxy.PluginSecureSocksProxyClientCert:         "/path/to/client-cert",
					proxy.PluginSecureSocksProxyClientCertContents: "client-cert-contents",
					proxy.PluginSecureSocksProxyClientKey:          "/path/to/client-key",
					proxy.PluginSecureSocksProxyClientKeyContents:  "client-key-contents",
					proxy.PluginSecureSocksProxyRootCAs:            "/path/to/root-ca",
					proxy.PluginSecureSocksProxyRootCAsContents:    "root-ca-contents",
					proxy.PluginSecureSocksProxyProxyAddress:       "localhost:1234",
					proxy.PluginSecureSocksProxyServerName:         "proxy-server",
					proxy.PluginSecureSocksProxyAllowInsecure:      "true",
				},
			),
			expectedClientOptions: &proxy.Options{
				Enabled:        true,
				DatasourceName: "ds-name",
				DatasourceType: "example-datasource",
				Auth: &proxy.AuthOptions{
					Username: "ds-uid",
					Password: "pass",
				},
				Timeouts: &proxy.TimeoutOptions{
					Timeout:   time.Second * 10,
					KeepAlive: time.Second * 15,
				},
				ClientCfg: &proxy.ClientCfg{
					ClientCert:    "/path/to/client-cert",       // nolint:staticcheck
					ClientKey:     "/path/to/client-key",        // nolint:staticcheck
					RootCAs:       []string{"/path/to/root-ca"}, // nolint:staticcheck
					ClientCertVal: "client-cert-contents",
					ClientKeyVal:  "client-key-contents",
					RootCAsVals:   []string{"root-ca-contents"},
					ProxyAddress:  "localhost:1234",
					ServerName:    "proxy-server",
					AllowInsecure: true,
				},
			},
		},
		{
			name: "Datasource UID becomes user name when secureSocksProxyUsername is not set",
			instanceSettings: &backend.DataSourceInstanceSettings{
				Name:     "ds-name",
				UID:      "ds-uid",
				Type:     "example-datasource",
				JSONData: []byte("{ \"enableSecureSocksProxy\": false }"),
			},
			grafanaCfg: backend.NewGrafanaCfg(
				map[string]string{
					proxy.PluginSecureSocksProxyEnabled:            "true",
					proxy.PluginSecureSocksProxyClientCert:         "/path/to/client-cert",
					proxy.PluginSecureSocksProxyClientCertContents: "client-cert-contents",
					proxy.PluginSecureSocksProxyClientKey:          "/path/to/client-key",
					proxy.PluginSecureSocksProxyClientKeyContents:  "client-key-contents",
					proxy.PluginSecureSocksProxyRootCAs:            "/path/to/root-ca",
					proxy.PluginSecureSocksProxyRootCAsContents:    "root-ca-contents",
					proxy.PluginSecureSocksProxyProxyAddress:       "localhost:1234",
					proxy.PluginSecureSocksProxyServerName:         "proxy-server",
					proxy.PluginSecureSocksProxyAllowInsecure:      "true",
				},
			),
			expectedClientOptions: nil,
		},
		{
			name: "Proxy options client configuration is not set when proxy.PluginSecureSocksProxyEnabled is false",
			instanceSettings: &backend.DataSourceInstanceSettings{
				Name:     "ds-name",
				UID:      "ds-uid",
				Type:     "example-datasource",
				JSONData: []byte("{ \"enableSecureSocksProxy\": true }"),
			},
			grafanaCfg: backend.NewGrafanaCfg(
				map[string]string{
					proxy.PluginSecureSocksProxyEnabled: "false",
				},
			),
			expectedClientOptions: &proxy.Options{
				Enabled:        true,
				DatasourceName: "ds-name",
				DatasourceType: "example-datasource",
				Auth: &proxy.AuthOptions{
					Username: "ds-uid",
				},
				Timeouts: &proxy.TimeoutOptions{
					Timeout:   time.Second * 30,
					KeepAlive: time.Second * 30,
				},
				ClientCfg: nil,
			},
		},
	}

	for _, tc := range tcs {
		ctx := backend.WithGrafanaConfig(context.Background(), tc.grafanaCfg)
		opts, err := ProxyOptions(ctx, tc.instanceSettings)
		if tc.err != nil {
			require.ErrorIs(t, err, tc.err)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, tc.expectedClientOptions, opts)
	}
}
