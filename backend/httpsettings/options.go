package httpsettings

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/httpclient"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/proxy"
	"github.com/grafana/grafana-plugin-sdk-go/v3/config"
)

const (
	dataCustomOptionsKey       = "grafanaData"
	secureDataCustomOptionsKey = "grafanaSecureData"
)

// AppOptions returns the [httpclient.Options] for an app instance's settings.
//
// If the Grafana configuration in ctx enables [config.PluginsForceTLS13], the client uses TLS 1.3 only.
func AppOptions(ctx context.Context, s *backend.AppInstanceSettings) (httpclient.Options, error) {
	httpSettings, err := parse(s.JSONData, s.DecryptedSecureJSONData)
	if err != nil {
		return httpclient.Options{}, err
	}

	opts := httpSettings.options()
	setCustomOptions(&opts, httpSettings)
	forceTLS13(ctx, &opts)

	return opts, nil
}

// DataSourceOptions returns the [httpclient.Options] for a data source instance's settings,
// including its secure socks proxy, if the data source enables one.
//
// If the Grafana configuration in ctx enables [config.PluginsForceTLS13], the client uses TLS 1.3 only.
func DataSourceOptions(ctx context.Context, s *backend.DataSourceInstanceSettings) (httpclient.Options, error) {
	httpSettings, err := parse(s.JSONData, s.DecryptedSecureJSONData)
	if err != nil {
		return httpclient.Options{}, err
	}

	if s.BasicAuthEnabled {
		httpSettings.BasicAuthEnabled = s.BasicAuthEnabled
		httpSettings.BasicAuthUser = s.BasicAuthUser
		httpSettings.BasicAuthPassword = s.DecryptedSecureJSONData["basicAuthPassword"]
	} else if s.User != "" {
		httpSettings.BasicAuthEnabled = true
		httpSettings.BasicAuthUser = s.User
		httpSettings.BasicAuthPassword = s.DecryptedSecureJSONData["password"]
	}

	opts := httpSettings.options()
	opts.Labels["datasource_name"] = s.Name
	opts.Labels["datasource_uid"] = s.UID
	opts.Labels["datasource_type"] = s.Type

	setCustomOptions(&opts, httpSettings)
	forceTLS13(ctx, &opts)

	opts.ProxyOptions, err = ProxyOptions(ctx, s)
	if err != nil {
		return opts, err
	}

	return opts, nil
}

func forceTLS13(ctx context.Context, opts *httpclient.Options) {
	if !config.GrafanaConfigFromContext(ctx).FeatureToggles().IsEnabled(config.PluginsForceTLS13) {
		return
	}
	if opts.TLS == nil {
		opts.TLS = &httpclient.TLSOptions{}
	}
	opts.TLS.MinVersion = tls.VersionTLS13
	opts.TLS.MaxVersion = tls.VersionTLS13
}

func setCustomOptions(opts *httpclient.Options, httpSettings *settings) {
	opts.CustomOptions = map[string]any{}

	if httpSettings.JSONData != nil {
		opts.CustomOptions[dataCustomOptionsKey] = httpSettings.JSONData
	}

	if httpSettings.SecureJSONData != nil {
		opts.CustomOptions[secureDataCustomOptionsKey] = httpSettings.SecureJSONData
	}
}

// JSONData returns the instance's decoded jsonData from options built by [AppOptions] or
// [DataSourceOptions], or nil.
func JSONData(opts httpclient.Options) map[string]any {
	jsonData, _ := opts.CustomOptions[dataCustomOptionsKey].(map[string]any)
	return jsonData
}

// SecureJSONData returns the instance's decrypted secureJSONData from options built by
// [AppOptions] or [DataSourceOptions], or nil.
func SecureJSONData(opts httpclient.Options) map[string]string {
	secureJSONData, _ := opts.CustomOptions[secureDataCustomOptionsKey].(map[string]string)
	return secureJSONData
}

// ProxyOptions returns the secure socks proxy options for a data source instance, or nil if the
// data source does not enable the proxy. The proxy client configuration comes from the Grafana
// configuration in ctx.
func ProxyOptions(ctx context.Context, s *backend.DataSourceInstanceSettings) (*proxy.Options, error) {
	clientCfg, err := proxy.ClientCfgFromGrafanaConfig(config.GrafanaConfigFromContext(ctx))
	if err != nil {
		return nil, err
	}
	return proxyOptions(s, clientCfg)
}

// ProxyClient returns a secure socks proxy client for a data source instance, for connections
// that do not go through an HTTP client built from [DataSourceOptions].
func ProxyClient(ctx context.Context, s *backend.DataSourceInstanceSettings) (proxy.Client, error) {
	proxyOpts, err := ProxyOptions(ctx, s)
	if err != nil {
		return nil, err
	}

	return proxy.New(proxyOpts), nil
}

func proxyOptions(s *backend.DataSourceInstanceSettings, clientCfg *proxy.ClientCfg) (*proxy.Options, error) {
	opts := &proxy.Options{}

	var dat map[string]any
	if s.JSONData != nil {
		if err := json.Unmarshal(s.JSONData, &dat); err != nil {
			return nil, err
		}
	}

	opts.Enabled = proxy.SecureSocksProxyEnabledOnDS(dat)
	if !opts.Enabled {
		return nil, nil
	}

	opts.DatasourceName = s.Name
	opts.DatasourceType = s.Type

	opts.Auth = &proxy.AuthOptions{}
	opts.Timeouts = &proxy.TimeoutOptions{}
	if v, exists := dat["secureSocksProxyUsername"]; exists {
		opts.Auth.Username = v.(string)
	} else {
		// default username is the datasource uid
		opts.Auth.Username = s.UID
	}

	if v, exists := s.DecryptedSecureJSONData["secureSocksProxyPassword"]; exists {
		opts.Auth.Password = v
	}

	if v, exists := dat["timeout"]; exists {
		if iv, ok := v.(float64); ok {
			opts.Timeouts.Timeout = time.Duration(iv) * time.Second
		}
	} else {
		opts.Timeouts.Timeout = proxy.DefaultTimeoutOptions.Timeout
	}

	if v, exists := dat["keepAlive"]; exists {
		if iv, ok := v.(float64); ok {
			opts.Timeouts.KeepAlive = time.Duration(iv) * time.Second
		}
	} else {
		opts.Timeouts.KeepAlive = proxy.DefaultTimeoutOptions.KeepAlive
	}

	opts.ClientCfg = clientCfg

	return opts, nil
}
