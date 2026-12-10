package proxy

import (
	"os"
	"strconv"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/v3/env"
)

// Deprecated: clientCfgFromEnv gets the needed proxy information from the env variables that Grafana set with the values from the config ini
func clientCfgFromEnv() *ClientCfg {
	if value, ok := env.Lookup(env.SecureSocksProxyEnabled); ok {
		enabled, err := strconv.ParseBool(value)
		if err != nil || !enabled {
			return nil
		}
	}

	proxyAddress := ""
	if value, ok := env.Lookup(env.SecureSocksProxyAddress); ok {
		proxyAddress = value
	} else {
		return nil
	}

	allowInsecure := false
	if value, ok := env.Lookup(env.SecureSocksProxyAllowInsecure); ok {
		allowInsecure, _ = strconv.ParseBool(value)
	}

	// We only need to fill these fields on insecure mode.
	if allowInsecure {
		return &ClientCfg{
			ProxyAddress:  proxyAddress,
			AllowInsecure: allowInsecure,
		}
	}

	clientCert := ""
	if value, ok := env.Lookup(env.SecureSocksProxyClientCert); ok {
		certPEMBlock, err := os.ReadFile(value) // #nosec G304
		if err != nil {
			return nil
		}
		clientCert = string(certPEMBlock)
	} else {
		return nil
	}

	clientKey := ""
	if value, ok := env.Lookup(env.SecureSocksProxyClientKey); ok {
		keyPEMBlock, err := os.ReadFile(value) // #nosec G304
		if err != nil {
			return nil
		}
		clientKey = string(keyPEMBlock)
	} else {
		return nil
	}

	var rootCAs []string
	if value, ok := env.Lookup(env.SecureSocksProxyRootCACert); ok {
		for rootCA := range strings.SplitSeq(value, " ") {
			certPEMBlock, err := os.ReadFile(rootCA) // #nosec G304
			if err != nil {
				return nil
			}
			rootCAs = append(rootCAs, string(certPEMBlock))
		}
	} else {
		return nil
	}

	serverName := ""
	if value, ok := env.Lookup(env.SecureSocksProxyServerName); ok {
		serverName = value
	} else {
		return nil
	}

	return &ClientCfg{
		ClientCertVal: clientCert,
		ClientKeyVal:  clientKey,
		RootCAsVals:   rootCAs,
		ProxyAddress:  proxyAddress,
		ServerName:    serverName,
		AllowInsecure: false,
	}
}
