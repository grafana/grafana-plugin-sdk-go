package settings

import "github.com/grafana/grafana-plugin-sdk-go/v3/env"

// Shared settings use their environment names as keys in the launch snapshot.
// Environment-only inputs stay in package env.
const (
	ServerAddress                      = env.ServerAddress
	AdminAddress                       = env.AdminAddress
	AdminPprof                         = env.AdminPprof
	ServerShutdownTimeout              = env.ServerShutdownTimeout
	LogLevel                           = env.LogLevel
	AppTarget                          = env.AppTarget
	APIAccessRouterURL                 = env.APIAccessRouterURL
	APIAccessCAFile                    = env.APIAccessCAFile
	APIAccessInsecureTLS               = env.APIAccessInsecureTLS
	APIAccessCAPToken                  = env.APIAccessCAPToken
	APIAccessTokenExchangeURL          = env.APIAccessTokenExchangeURL
	APIAccessBearerToken               = env.APIAccessBearerToken
	JWKSURL                            = env.JWKSURL
	JWKS                               = env.JWKS
	ProfilingEnabled                   = env.ProfilingEnabled
	ProfilingPort                      = env.ProfilingPort
	ProfilingBlockRate                 = env.ProfilingBlockRate
	ProfilingMutexRate                 = env.ProfilingMutexRate
	OTLPAddress                        = env.OTLPAddress
	OTLPPropagation                    = env.OTLPPropagation
	OTLPSamplerType                    = env.OTLPSamplerType
	OTLPSamplerParam                   = env.OTLPSamplerParam
	OTLPSamplerRemoteURL               = env.OTLPSamplerRemoteURL
	DataProxyResponseLimit             = env.DataProxyResponseLimit
	SecureSocksProxyEnabled            = env.SecureSocksProxyEnabled
	SecureSocksProxyAddress            = env.SecureSocksProxyAddress
	SecureSocksProxyServerName         = env.SecureSocksProxyServerName
	SecureSocksProxyAllowInsecure      = env.SecureSocksProxyAllowInsecure
	SecureSocksProxyClientCert         = env.SecureSocksProxyClientCert
	SecureSocksProxyClientKey          = env.SecureSocksProxyClientKey
	SecureSocksProxyRootCACert         = env.SecureSocksProxyRootCACert
	SecureSocksProxyClientCertContents = env.SecureSocksProxyClientCertContents
	SecureSocksProxyClientKeyContents  = env.SecureSocksProxyClientKeyContents
	SecureSocksProxyRootCACertContents = env.SecureSocksProxyRootCACertContents
)
