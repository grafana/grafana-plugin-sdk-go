package httpsettings

import (
	"testing"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/httpclient"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/proxy"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/stretchr/testify/require"
)

func settingsResource(jsonData string, secure map[string]string) *pluginproto.ResourceObject {
	return pluginproto.ResourceObject_builder{
		Group:                 new("example.grafana.app"),
		Name:                  new("settings-name"),
		Namespace:             new("tenant-a"),
		Raw:                   []byte(`{"apiVersion":"example.grafana.app/v1","kind":"Settings","metadata":{"name":"settings-name","namespace":"tenant-a"},"spec":{"jsonData":` + jsonData + `}}`),
		DecryptedSecureValues: secure,
	}.Build()
}

func TestOptions(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		for _, obj := range []*pluginproto.ResourceObject{nil, pluginproto.ResourceObject_builder{}.Build(), settingsResource(`{}`, nil)} {
			opts, err := Options(obj)
			require.NoError(t, err)
			require.Nil(t, opts.BasicAuth)
			require.Nil(t, opts.ProxyOptions)
			require.Equal(t, &httpclient.DefaultTimeoutOptions, opts.Timeouts)
			require.Empty(t, JSONData(opts))
			require.Empty(t, SecureJSONData(opts))
		}
	})
	t.Run("HTTP settings and secure values", func(t *testing.T) {
		secure := map[string]string{"basicAuthPassword": "password", "httpHeaderValue1": "secret", "tlsCACert": "ca"}
		opts, err := Options(settingsResource(`{"basicAuth":true,"basicAuthUser":"user","httpHeaderName1":"X-Api-Key","tlsAuthWithCACert":true,"timeout":12,"custom":"value"}`, secure))
		require.NoError(t, err)
		require.Equal(t, &httpclient.BasicAuthOptions{User: "user", Password: "password"}, opts.BasicAuth)
		require.Equal(t, "secret", opts.Header.Get("X-Api-Key"))
		require.Equal(t, 12*time.Second, opts.Timeouts.Timeout)
		require.Equal(t, "ca", opts.TLS.CACertificate)
		require.Equal(t, "value", JSONData(opts)["custom"])
		require.Equal(t, secure, SecureJSONData(opts))
		require.Equal(t, map[string]string{"datasource_name": "settings-name", "datasource_uid": "settings-name", "datasource_type": "example.grafana.app"}, opts.Labels)
	})
	t.Run("raw secure fields are not decrypted values", func(t *testing.T) {
		obj := settingsResource(`{"basicAuth":true,"basicAuthUser":"user","basicAuthPassword":"ignored"}`, nil)
		opts, err := Options(obj)
		require.NoError(t, err)
		require.Empty(t, opts.BasicAuth.Password)
	})
	t.Run("malformed resources", func(t *testing.T) {
		for _, raw := range []string{`{`, `[]`, `{"spec":1}`, `{"spec":{"jsonData":[]}}`, `{"spec":{"jsonData":"bad"}}`} {
			obj := pluginproto.ResourceObject_builder{Raw: []byte(raw)}.Build()
			_, err := Options(obj)
			require.Error(t, err, raw)
			_, err = ProxyOptions(obj)
			require.Error(t, err, raw)
			_, err = ProxyClient(obj)
			require.Error(t, err, raw)
		}
	})
}

func TestProxyOptions(t *testing.T) {
	for _, tc := range []struct {
		name     string
		jsonData string
		expected *proxy.Options
	}{
		{name: "disabled", jsonData: `{"enableSecureSocksProxy":false}`},
		{name: "unspecified", jsonData: `{}`},
		{name: "resource name is default username", jsonData: `{"enableSecureSocksProxy":true}`, expected: &proxy.Options{
			Enabled: true, DatasourceName: "settings-name", DatasourceType: "example.grafana.app",
			Auth: &proxy.AuthOptions{Username: "settings-name", Password: "password"}, Timeouts: &proxy.DefaultTimeoutOptions,
		}},
		{name: "explicit username and timeouts", jsonData: `{"enableSecureSocksProxy":true,"secureSocksProxyUsername":"user","timeout":10,"keepAlive":15}`, expected: &proxy.Options{
			Enabled: true, DatasourceName: "settings-name", DatasourceType: "example.grafana.app",
			Auth: &proxy.AuthOptions{Username: "user", Password: "password"}, Timeouts: &proxy.TimeoutOptions{Timeout: 10 * time.Second, KeepAlive: 15 * time.Second},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			obj := settingsResource(tc.jsonData, map[string]string{"secureSocksProxyPassword": "password"})
			opts, err := ProxyOptions(obj)
			require.NoError(t, err)
			require.Equal(t, tc.expected, opts)
			httpOpts, err := Options(obj)
			require.NoError(t, err)
			require.Equal(t, opts, httpOpts.ProxyOptions)
			client, err := ProxyClient(obj)
			require.NoError(t, err)
			require.NotNil(t, client)
		})
	}
	t.Run("invalid username", func(t *testing.T) {
		_, err := ProxyOptions(settingsResource(`{"enableSecureSocksProxy":true,"secureSocksProxyUsername":1}`, nil))
		require.ErrorContains(t, err, "secureSocksProxyUsername must be a string")
	})
}

func TestCustomOptions(t *testing.T) {
	require.Nil(t, JSONData(httpclient.Options{}))
	require.Nil(t, SecureJSONData(httpclient.Options{}))
}
