package proxy

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/grafanacfg"
)

// ClientCfgFromGrafanaConfig returns the secure socks proxy client configuration that Grafana
// passes in cfg. It returns nil if cfg is nil or the proxy is not enabled.
func ClientCfgFromGrafanaConfig(cfg *grafanacfg.GrafanaCfg) (*ClientCfg, error) {
	if cfg == nil || cfg.Get(PluginSecureSocksProxyEnabled) != strconv.FormatBool(true) {
		return nil, nil
	}

	allowInsecure := false
	if v := cfg.Get(PluginSecureSocksProxyAllowInsecure); v != "" {
		var err error
		allowInsecure, err = strconv.ParseBool(v)
		if err != nil {
			return nil, fmt.Errorf("parsing %s, value must be a boolean: %w", PluginSecureSocksProxyAllowInsecure, err)
		}
	}

	var rootCaVals []string
	if v := cfg.Get(PluginSecureSocksProxyRootCAsContents); v != "" {
		rootCaVals = strings.Split(v, ",")
	}

	return &ClientCfg{
		ClientCert:    cfg.Get(PluginSecureSocksProxyClientCert), // nolint:staticcheck
		ClientCertVal: cfg.Get(PluginSecureSocksProxyClientCertContents),
		ClientKey:     cfg.Get(PluginSecureSocksProxyClientKey), // nolint:staticcheck
		ClientKeyVal:  cfg.Get(PluginSecureSocksProxyClientKeyContents),
		RootCAs:       strings.Split(cfg.Get(PluginSecureSocksProxyRootCAs), " "), // nolint:staticcheck
		RootCAsVals:   rootCaVals,
		ProxyAddress:  cfg.Get(PluginSecureSocksProxyProxyAddress),
		ServerName:    cfg.Get(PluginSecureSocksProxyServerName),
		AllowInsecure: allowInsecure,
	}, nil
}
