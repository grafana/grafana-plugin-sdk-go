package pluginconfig

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/v3/env"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginconfig/settings"
)

// Bind SDK settings explicitly. Host-owned identity, authentication bypass,
// feature toggles and launch handshakes remain environment-only.
var bindings = map[string]string{
	"plugin.server_address":                           settings.ServerAddress,
	"plugin.admin_address":                            settings.AdminAddress,
	"plugin.admin_pprof":                              settings.AdminPprof,
	"plugin.server_shutdown_timeout":                  settings.ServerShutdownTimeout,
	"plugin.log_level":                                settings.LogLevel,
	"plugin.target":                                   settings.AppTarget,
	"api_access.router_url":                           settings.APIAccessRouterURL,
	"api_access.ca_file":                              settings.APIAccessCAFile,
	"api_access.insecure_tls":                         settings.APIAccessInsecureTLS,
	"api_access.cap_token":                            settings.APIAccessCAPToken,
	"api_access.token_exchange_url":                   settings.APIAccessTokenExchangeURL,
	"api_access.bearer_token":                         settings.APIAccessBearerToken,
	"auth.jwks_url":                                   settings.JWKSURL,
	"auth.jwks":                                       settings.JWKS,
	"profiling.enabled":                               settings.ProfilingEnabled,
	"profiling.port":                                  settings.ProfilingPort,
	"profiling.block_rate":                            settings.ProfilingBlockRate,
	"profiling.mutex_rate":                            settings.ProfilingMutexRate,
	"tracing.address":                                 settings.OTLPAddress,
	"tracing.propagation":                             settings.OTLPPropagation,
	"tracing.sampler_type":                            settings.OTLPSamplerType,
	"tracing.sampler_param":                           settings.OTLPSamplerParam,
	"tracing.sampler_remote_url":                      settings.OTLPSamplerRemoteURL,
	"dataproxy.response_limit":                        settings.DataProxyResponseLimit,
	"secure_socks_datasource_proxy.server_enabled":    settings.SecureSocksProxyEnabled,
	"secure_socks_datasource_proxy.proxy_address":     settings.SecureSocksProxyAddress,
	"secure_socks_datasource_proxy.server_name":       settings.SecureSocksProxyServerName,
	"secure_socks_datasource_proxy.allow_insecure":    settings.SecureSocksProxyAllowInsecure,
	"secure_socks_datasource_proxy.client_cert":       settings.SecureSocksProxyClientCert,
	"secure_socks_datasource_proxy.client_key":        settings.SecureSocksProxyClientKey,
	"secure_socks_datasource_proxy.root_ca_cert":      settings.SecureSocksProxyRootCACert,
	"secure_socks_datasource_proxy.client_cert_val":   settings.SecureSocksProxyClientCertContents,
	"secure_socks_datasource_proxy.client_key_val":    settings.SecureSocksProxyClientKeyContents,
	"secure_socks_datasource_proxy.root_ca_cert_vals": settings.SecureSocksProxyRootCACertContents,
}

// boundNames holds the variable name of each binding.
var boundNames = func() map[string]bool {
	names := make(map[string]bool, len(bindings))
	for _, name := range bindings {
		names[name] = true
	}
	return names
}()

// forwarded maps a setting to the variable Grafana forwards from the plugin's
// [plugin.<id>] settings when that differs from the setting's own variable.
var forwarded = map[string]string{
	settings.AppTarget: env.PluginTarget,
}

func (l *loader) common() map[string]*string {
	settings := map[string]*string{}
	for _, key := range slices.Sorted(maps.Keys(bindings)) {
		name := bindings[key]
		p, ok := l.resolve(key, name)
		if !ok {
			settings[name] = nil
			continue
		}
		value, err := normalize(name, p.value)
		if err != nil {
			l.errs = append(l.errs, fmt.Errorf("%s (%s): invalid setting", key, p.source))
			continue
		}
		settings[name] = &value
	}
	return settings
}

func normalize(name, value string) (string, error) {
	switch name {
	case settings.AdminPprof, settings.APIAccessInsecureTLS, settings.ProfilingEnabled, settings.SecureSocksProxyEnabled, settings.SecureSocksProxyAllowInsecure:
		b, err := strconv.ParseBool(value)
		return strconv.FormatBool(b), err
	case settings.ProfilingPort:
		_, err := strconv.ParseUint(value, 10, 16)
		return value, err
	case settings.ProfilingBlockRate, settings.ProfilingMutexRate, settings.DataProxyResponseLimit:
		_, err := strconv.ParseInt(value, 10, 64)
		return value, err
	case settings.ServerShutdownTimeout:
		_, err := time.ParseDuration(value)
		return value, err
	case settings.OTLPSamplerParam:
		_, err := strconv.ParseFloat(value, 64)
		return value, err
	}
	return value, nil
}
