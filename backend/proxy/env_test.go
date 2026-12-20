package proxy

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/config/env"
)

func TestClientCfgFromEnv(t *testing.T) {
	// create empty file for testing configs
	tempDir := t.TempDir()
	testFilePath := filepath.Join(tempDir, "test")
	testFileData := "foobar"
	err := os.WriteFile(testFilePath, []byte(testFileData), 0600)
	require.NoError(t, err)

	cases := []struct {
		description string
		envVars     map[string]string
		expected    *ClientCfg
	}{
		{
			description: "socks proxy not enabled, should return nil",
			envVars: map[string]string{
				env.SecureSocksProxyEnabled:    "false",
				env.SecureSocksProxyAddress:    "localhost",
				env.SecureSocksProxyClientCert: "cert",
				env.SecureSocksProxyClientKey:  "key",
				env.SecureSocksProxyRootCACert: "root_ca",
				env.SecureSocksProxyServerName: "server_name",
			},
			expected: nil,
		},
		{
			description: "allowInsecure=true, should return config without tls fields filled",
			envVars: map[string]string{
				env.SecureSocksProxyEnabled:       "true",
				env.SecureSocksProxyAddress:       "localhost",
				env.SecureSocksProxyAllowInsecure: "true",
			},
			expected: &ClientCfg{
				ProxyAddress:  "localhost",
				AllowInsecure: true,
			},
		},
		{
			description: "allowInsecure=false, client cert is required, should return nil",
			envVars: map[string]string{
				env.SecureSocksProxyEnabled:       "true",
				env.SecureSocksProxyAddress:       "localhost",
				env.SecureSocksProxyAllowInsecure: "false",
			},
			expected: nil,
		},
		{
			description: "allowInsecure=false, client key is required, should return nil",
			envVars: map[string]string{
				env.SecureSocksProxyEnabled:       "true",
				env.SecureSocksProxyAddress:       "localhost",
				env.SecureSocksProxyAllowInsecure: "false",
				env.SecureSocksProxyClientCert:    "cert",
			},
			expected: nil,
		},
		{
			description: "allowInsecure=false, root ca is required, should return nil",
			envVars: map[string]string{
				env.SecureSocksProxyEnabled:       "true",
				env.SecureSocksProxyAddress:       "localhost",
				env.SecureSocksProxyAllowInsecure: "false",
				env.SecureSocksProxyClientCert:    "cert",
				env.SecureSocksProxyClientKey:     "key",
			},
			expected: nil,
		},
		{
			description: "allowInsecure=false, server name is required, should return nil",
			envVars: map[string]string{
				env.SecureSocksProxyEnabled:       "true",
				env.SecureSocksProxyAddress:       "localhost",
				env.SecureSocksProxyAllowInsecure: "false",
				env.SecureSocksProxyClientCert:    "cert",
				env.SecureSocksProxyClientKey:     "key",
				env.SecureSocksProxyRootCACert:    "root",
			},
			expected: nil,
		},
		{
			description: "allowInsecure=false, should return config with tls fields filled",
			envVars: map[string]string{
				env.SecureSocksProxyEnabled:       "true",
				env.SecureSocksProxyAddress:       "localhost",
				env.SecureSocksProxyAllowInsecure: "false",
				env.SecureSocksProxyClientCert:    testFilePath,
				env.SecureSocksProxyClientKey:     testFilePath,
				env.SecureSocksProxyRootCACert:    fmt.Sprintf("%s %s", testFilePath, testFilePath),
				env.SecureSocksProxyServerName:    "name",
			},
			expected: &ClientCfg{
				ProxyAddress:  "localhost",
				ClientCertVal: testFileData,
				ClientKeyVal:  testFileData,
				RootCAsVals:   []string{testFileData, testFileData},
				ServerName:    "name",
				AllowInsecure: false,
			},
		},
		{
			description: "allowInsecure=false, the *_VAL variables are used in place of the files",
			envVars: map[string]string{
				env.SecureSocksProxyEnabled:            "true",
				env.SecureSocksProxyAddress:            "localhost",
				env.SecureSocksProxyClientCert:         "missing",
				env.SecureSocksProxyClientCertContents: "cert-pem",
				env.SecureSocksProxyClientKeyContents:  "key-pem",
				env.SecureSocksProxyRootCACertContents: "ca1-pem,ca2-pem",
				env.SecureSocksProxyServerName:         "name",
			},
			expected: &ClientCfg{
				ProxyAddress:  "localhost",
				ClientCertVal: "cert-pem",
				ClientKeyVal:  "key-pem",
				RootCAsVals:   []string{"ca1-pem", "ca2-pem"},
				ServerName:    "name",
			},
		},
	}

	for _, tt := range cases {
		t.Run(tt.description, func(t *testing.T) {
			for key, value := range tt.envVars {
				t.Setenv(key, value)
			}
			assert.Equal(t, tt.expected, clientCfgFromEnv())
		})
	}
}
