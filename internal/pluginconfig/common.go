package pluginconfig

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/v3/config/env"
)

// Bind SDK settings explicitly. Host-owned identity, authentication bypass,
// feature toggles and launch handshakes remain environment-only.
var bindings = map[string]string{
	"plugin.server_address":                           env.ServerAddress,
	"plugin.admin_address":                            env.AdminAddress,
	"plugin.admin_pprof":                              env.AdminPprof,
	"plugin.server_shutdown_timeout":                  env.ServerShutdownTimeout,
	"plugin.log_level":                                env.LogLevel,
	"plugin.target":                                   env.AppTarget,
	"api_access.router_url":                           env.APIAccessRouterURL,
	"api_access.ca_file":                              env.APIAccessCAFile,
	"api_access.insecure_tls":                         env.APIAccessInsecureTLS,
	"api_access.cap_token":                            env.APIAccessCAPToken,
	"api_access.token_exchange_url":                   env.APIAccessTokenExchangeURL,
	"api_access.bearer_token":                         env.APIAccessBearerToken,
	"auth.jwks_url":                                   env.JWKSURL,
	"auth.jwks":                                       env.JWKS,
	"profiling.enabled":                               env.ProfilingEnabled,
	"profiling.port":                                  env.ProfilingPort,
	"profiling.block_rate":                            env.ProfilingBlockRate,
	"profiling.mutex_rate":                            env.ProfilingMutexRate,
	"tracing.address":                                 env.OTLPAddress,
	"tracing.propagation":                             env.OTLPPropagation,
	"tracing.sampler_type":                            env.OTLPSamplerType,
	"tracing.sampler_param":                           env.OTLPSamplerParam,
	"tracing.sampler_remote_url":                      env.OTLPSamplerRemoteURL,
	"dataproxy.response_limit":                        env.DataProxyResponseLimit,
	"secure_socks_datasource_proxy.server_enabled":    env.SecureSocksProxyEnabled,
	"secure_socks_datasource_proxy.proxy_address":     env.SecureSocksProxyAddress,
	"secure_socks_datasource_proxy.server_name":       env.SecureSocksProxyServerName,
	"secure_socks_datasource_proxy.allow_insecure":    env.SecureSocksProxyAllowInsecure,
	"secure_socks_datasource_proxy.client_cert":       env.SecureSocksProxyClientCert,
	"secure_socks_datasource_proxy.client_key":        env.SecureSocksProxyClientKey,
	"secure_socks_datasource_proxy.root_ca_cert":      env.SecureSocksProxyRootCACert,
	"secure_socks_datasource_proxy.client_cert_val":   env.SecureSocksProxyClientCertContents,
	"secure_socks_datasource_proxy.client_key_val":    env.SecureSocksProxyClientKeyContents,
	"secure_socks_datasource_proxy.root_ca_cert_vals": env.SecureSocksProxyRootCACertContents,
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
	case env.AdminPprof, env.APIAccessInsecureTLS, env.ProfilingEnabled, env.SecureSocksProxyEnabled, env.SecureSocksProxyAllowInsecure:
		b, err := strconv.ParseBool(value)
		return strconv.FormatBool(b), err
	case env.ProfilingPort:
		_, err := strconv.ParseUint(value, 10, 16)
		return value, err
	case env.ProfilingBlockRate, env.ProfilingMutexRate, env.DataProxyResponseLimit:
		_, err := strconv.ParseInt(value, 10, 64)
		return value, err
	case env.ServerShutdownTimeout:
		_, err := time.ParseDuration(value)
		return value, err
	case env.OTLPSamplerParam:
		_, err := strconv.ParseFloat(value, 64)
		return value, err
	}
	return value, nil
}
