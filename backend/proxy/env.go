package proxy

import (
	"os"
	"strconv"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/v3/config/env"
	processenv "github.com/grafana/grafana-plugin-sdk-go/v3/internal/env"
)

// clientCfgFromEnv returns the secure socks proxy client configuration in the
// GF_SECURE_SOCKS_DATASOURCE_PROXY_* variables (see package env), or nil if the
// proxy is not enabled or a required value is missing. A certificate or key is
// read from its *_VAL variable when that is set, and from the file it names
// otherwise.
func clientCfgFromEnv() *ClientCfg {
	if value, ok := processenv.Lookup(env.SecureSocksProxyEnabled); ok {
		enabled, err := strconv.ParseBool(value)
		if err != nil || !enabled {
			return nil
		}
	}

	proxyAddress := ""
	if value, ok := processenv.Lookup(env.SecureSocksProxyAddress); ok {
		proxyAddress = value
	} else {
		return nil
	}

	allowInsecure := false
	if value, ok := processenv.Lookup(env.SecureSocksProxyAllowInsecure); ok {
		allowInsecure, _ = strconv.ParseBool(value)
	}

	// We only need to fill these fields on insecure mode.
	if allowInsecure {
		return &ClientCfg{
			ProxyAddress:  proxyAddress,
			AllowInsecure: allowInsecure,
		}
	}

	clientCert, ok := pemFromEnv(env.SecureSocksProxyClientCertContents, env.SecureSocksProxyClientCert)
	if !ok {
		return nil
	}
	clientKey, ok := pemFromEnv(env.SecureSocksProxyClientKeyContents, env.SecureSocksProxyClientKey)
	if !ok {
		return nil
	}
	rootCAs, ok := rootCAsFromEnv()
	if !ok {
		return nil
	}

	serverName := ""
	if value, ok := processenv.Lookup(env.SecureSocksProxyServerName); ok {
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

// pemFromEnv returns the PEM in the variable contents, or else the contents of the file named by
// the variable path. It reports false if neither is set or the file cannot be read.
func pemFromEnv(contents, path string) (string, bool) {
	if value := processenv.Get(contents); value != "" {
		return value, true
	}
	name, ok := processenv.Lookup(path)
	if !ok {
		return "", false
	}
	b, err := os.ReadFile(name) // #nosec G304
	if err != nil {
		return "", false
	}
	return string(b), true
}

// rootCAsFromEnv returns the root CA certificates in SecureSocksProxyRootCACertContents
// (comma-separated), or else in the files SecureSocksProxyRootCACert names (space-separated).
func rootCAsFromEnv() ([]string, bool) {
	if value := processenv.Get(env.SecureSocksProxyRootCACertContents); value != "" {
		return strings.Split(value, ","), true
	}
	value, ok := processenv.Lookup(env.SecureSocksProxyRootCACert)
	if !ok {
		return nil, false
	}
	var rootCAs []string
	for rootCA := range strings.SplitSeq(value, " ") {
		b, err := os.ReadFile(rootCA) // #nosec G304
		if err != nil {
			return nil, false
		}
		rootCAs = append(rootCAs, string(b))
	}
	return rootCAs, true
}
