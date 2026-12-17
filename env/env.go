// Package env lists the environment variables the SDK reads, and reads them.
//
// Grafana sets most of them when it starts a plugin. Every package in the SDK
// reads the environment through Get or Lookup, so this file is the full list.
// It imports only the standard library, so any package can use it.
//
// Variables that replace an older name fall back to it when they are empty
// (see Get).
package env

import (
	"os"
	"strings"
)

// API access: the plugin's clients for Grafana's /apis (see grafanaclient and grafanaclient.New).
const (
	// APIAccessRouterURL is the root URL of the API server the plugin's
	// clients call, without /apis: clients add /apis/... to it. It may have a
	// path, such as Grafana's sub-path.
	APIAccessRouterURL = "GF_API_ACCESS_ROUTER_URL"
	// APIAccessCAFile is the path of a CA file for the API server's certificate.
	APIAccessCAFile = "GF_API_ACCESS_CA_FILE"
	// APIAccessInsecureTLS, if "true", skips checking the API server's certificate.
	APIAccessInsecureTLS = "GF_API_ACCESS_INSECURE_TLS"
	// APIAccessCAPToken is the Cloud Access Policy (CAP) token, exchanged for access tokens.
	APIAccessCAPToken = "GF_API_ACCESS_CAP_TOKEN" //nolint:gosec // variable name, not a credential
	// APIAccessTokenExchangeURL is the URL of the token exchange service.
	APIAccessTokenExchangeURL = "GF_API_ACCESS_TOKEN_EXCHANGE_URL" //nolint:gosec // variable name, not a credential
	// APIAccessBearerToken is a bearer token, used when token exchange is not
	// configured. It is read until Grafana always sets APIAccessTokenExchangeURL
	// and APIAccessCAPToken, and will then be removed.
	APIAccessBearerToken = "GF_API_ACCESS_BEARER_TOKEN" //nolint:gosec // variable name, not a credential
)

// Authentication of the requests Grafana sends to the plugin (see auth.RequestAuthenticator).
const (
	// JWKSURL is the URL of the keys (JWKS) that check access tokens. The SDK
	// fetches them again in the background once they are five minutes old, does
	// not use them once they are ten minutes old, and follows redirects only
	// within the URL's origin.
	JWKSURL = "GF_JWKS_URL"
	// JWKS is the keys (JWKS) that check access tokens, as JSON.
	JWKS = "GF_JWKS"
	// InsecureSkipAuthentication, if "true", accepts tokens without checking
	// them when no signing keys are set (see auth.Settings.InsecureSkipAuthentication).
	// Grafana sets it from insecure_skip_authentication in the plugin's
	// [plugin.<id>] settings. Use it only for local development.
	InsecureSkipAuthentication = "GF_PLUGIN_INSECURE_SKIP_AUTHENTICATION"
)

// Serving (see plugin.Run).
const (
	// ServerAddress, when set, runs the plugin in server mode, serving its
	// gRPC on this address, such as ":50051", instead of as a go-plugin
	// subprocess.
	ServerAddress = "GF_PLUGIN_SERVER_ADDRESS"
	// AdminAddress is the address of server mode's admin HTTP server. It
	// defaults to ":9090".
	AdminAddress = "GF_PLUGIN_ADMIN_ADDRESS"
	// AdminPprof, set to "true", adds /debug/pprof to the admin server.
	AdminPprof = "GF_PLUGIN_ADMIN_PPROF"
	// ServerShutdownTimeout bounds how long server mode lets calls in flight
	// finish on shutdown, as a Go duration such as "30s". It defaults to 10s.
	ServerShutdownTimeout = "GF_PLUGIN_SERVER_SHUTDOWN_TIMEOUT"
	// StandaloneAddressPrefix, followed by the plugin ID in upper case with
	// "-" replaced by "_", is the address of a plugin started on its own for
	// debugging. See StandaloneAddress.
	StandaloneAddressPrefix = "GF_PLUGIN_GRPC_ADDRESS_"
	// AppTarget selects which named runners plugin.Run starts: a
	// comma-separated list of names, "all", or "none". Unset, empty, or "all"
	// runs gRPC and every runner. Named targets run without gRPC; "none" runs only gRPC.
	AppTarget = "GF_APP_TARGET"
	// PluginVersion is the plugin's version, used for tracing when the build
	// info (buildinfo.GetBuildInfo) has none. Set the version in the build info
	// instead.
	PluginVersion = "GF_PLUGIN_VERSION"
)

// Logging.
const (
	// LogLevel is the level of the default logger: trace, debug, info, warn
	// or error. It defaults to debug.
	LogLevel = "GF_PLUGIN_LOG_LEVEL"
)

// Continuous profiling.
const (
	// ProfilingEnabled, set to "true", serves pprof.
	ProfilingEnabled = "GF_PLUGIN_PROFILING_ENABLED"
	// ProfilingPort is the pprof port. It defaults to 6060.
	ProfilingPort = "GF_PLUGIN_PROFILING_PORT"
	// ProfilingBlockRate controls the fraction of goroutine blocking events
	// reported in the block profile. It defaults to 0, which tracks none; 5
	// reports 20% of events.
	ProfilingBlockRate = "GF_PLUGIN_PROFILING_BLOCK_RATE"
	// ProfilingMutexRate controls the fraction of mutex contention events
	// reported in the mutex profile. It defaults to 0, which tracks none; 5
	// reports 20% of events.
	ProfilingMutexRate = "GF_PLUGIN_PROFILING_MUTEX_RATE"
	// ProfilerDeprecated is the older name of ProfilingEnabled, still read,
	// with a warning.
	ProfilerDeprecated = "GF_PLUGINS_PROFILER"
	// ProfilerPortDeprecated is the older name of ProfilingPort, still read,
	// with a warning.
	ProfilerPortDeprecated = "GF_PLUGINS_PROFILER_PORT"
)

// Tracing (see plugin.WithTracingOpts).
const (
	// OTLPAddress is the OTLP address traces are sent to.
	OTLPAddress = "GF_INSTANCE_OTLP_ADDRESS"
	// OTLPPropagation is the trace propagation format.
	OTLPPropagation = "GF_INSTANCE_OTLP_PROPAGATION"
	// OTLPSamplerType is the sampler type.
	OTLPSamplerType = "GF_INSTANCE_OTLP_SAMPLER_TYPE"
	// OTLPSamplerParam is a float parameter for the sampler, depending on its type.
	OTLPSamplerParam = "GF_INSTANCE_OTLP_SAMPLER_PARAM"
	// OTLPSamplerRemoteURL is the URL of the remote sampler, used when
	// OTLPSamplerType is "remote".
	OTLPSamplerRemoteURL = "GF_INSTANCE_OTLP_SAMPLER_REMOTE_URL"
)

// Feature flags. Only package featureflags reads them: plugins evaluate flags
// with the OpenFeature client that featureflags.New returns.
const (
	// OpenFeatureProviderURL is the base URL of the OFREP-compatible endpoint
	// that the Grafana instance hosting the plugin advertises. The OFREP
	// provider appends /ofrep/v1/evaluate/flags/{key} to it. It must not be
	// set together with FeatureTogglesEnable. When neither is set,
	// featureflags uses APIAccessRouterURL, where Grafana serves /ofrep/v1
	// without authentication.
	OpenFeatureProviderURL = "GF_INSTANCE_OPENFEATURE_PROVIDER_URL"
	// OpenFeatureProviderType is the kind of endpoint OpenFeatureProviderURL
	// points at: "static" (the host Grafana serving its own feature toggle
	// configuration), or "features-service" or "ofrep" (a remote OFREP
	// service). It is required when OpenFeatureProviderURL is set, and must
	// not be set without it. Unknown
	// values are accepted, so a newer host can advertise a new provider type
	// without breaking older plugins: every type is evaluated over OFREP.
	OpenFeatureProviderType = "GF_INSTANCE_OPENFEATURE_PROVIDER_TYPE"
	// OpenFeatureCacheTTL is the host's advisory TTL for caching flag
	// evaluation results, as an integer number of seconds so that plugins in
	// any language can parse it. A value of 0, like an absent variable, means
	// the host offers no caching advice and the plugin applies its own
	// default; hosts must not use 0 to demand that caching be disabled.
	OpenFeatureCacheTTL = "GF_INSTANCE_OPENFEATURE_CACHE_TTL"
	// OpenFeatureContext is a JSON object of host-owned evaluation context
	// attributes with string values (for example namespace, stackId and
	// slug). Callers must not override them.
	OpenFeatureContext = "GF_INSTANCE_OPENFEATURE_CONTEXT"
	// FeatureTogglesEnable lists the feature toggles enabled on the Grafana
	// instance, comma-separated. When it is set, even to an empty list, these
	// are the flags that evaluate to true, and APIAccessRouterURL is not used
	// for flags. It must not be set together with OpenFeatureProviderURL.
	FeatureTogglesEnable = "GF_INSTANCE_FEATURE_TOGGLES_ENABLE"
)

// Outbound HTTP (see backend/httpclient and backend/proxy). The secure socks
// proxy client configuration comes only from these variables.
const (
	// DataProxyResponseLimit is the largest response body, in bytes, that
	// httpclient reads, when the request does not set one. It is read when a
	// client is built.
	DataProxyResponseLimit = "GF_DATAPROXY_RESPONSE_LIMIT"
	// SecureSocksProxyEnabled, if "true", sends datasource connections through
	// the secure socks proxy.
	SecureSocksProxyEnabled = "GF_SECURE_SOCKS_DATASOURCE_PROXY_SERVER_ENABLED"
	// SecureSocksProxyAddress is the address of the secure socks proxy.
	SecureSocksProxyAddress = "GF_SECURE_SOCKS_DATASOURCE_PROXY_PROXY_ADDRESS"
	// SecureSocksProxyServerName is the server name of the secure socks proxy.
	SecureSocksProxyServerName = "GF_SECURE_SOCKS_DATASOURCE_PROXY_SERVER_NAME"
	// SecureSocksProxyAllowInsecure, if "true", connects to the proxy without TLS.
	SecureSocksProxyAllowInsecure = "GF_SECURE_SOCKS_DATASOURCE_PROXY_ALLOW_INSECURE"
	// SecureSocksProxyClientCert is the path of the client certificate for the proxy.
	SecureSocksProxyClientCert = "GF_SECURE_SOCKS_DATASOURCE_PROXY_CLIENT_CERT"
	// SecureSocksProxyClientKey is the path of the client key for the proxy.
	SecureSocksProxyClientKey = "GF_SECURE_SOCKS_DATASOURCE_PROXY_CLIENT_KEY"
	// SecureSocksProxyRootCACert is the space-separated paths of the root CA
	// certificates for the proxy.
	SecureSocksProxyRootCACert = "GF_SECURE_SOCKS_DATASOURCE_PROXY_ROOT_CA_CERT"
	// SecureSocksProxyClientCertContents is the client certificate for the
	// proxy, in PEM. When it is set, SecureSocksProxyClientCert is not read.
	SecureSocksProxyClientCertContents = "GF_SECURE_SOCKS_DATASOURCE_PROXY_CLIENT_CERT_VAL"
	// SecureSocksProxyClientKeyContents is the client key for the proxy, in
	// PEM. When it is set, SecureSocksProxyClientKey is not read.
	SecureSocksProxyClientKeyContents = "GF_SECURE_SOCKS_DATASOURCE_PROXY_CLIENT_KEY_VAL" //nolint:gosec // a variable name, not a credential
	// SecureSocksProxyRootCACertContents is the comma-separated root CA
	// certificates for the proxy, in PEM. When it is set,
	// SecureSocksProxyRootCACert is not read.
	SecureSocksProxyRootCACertContents = "GF_SECURE_SOCKS_DATASOURCE_PROXY_ROOT_CA_CERT_VALS"
)

// legacy maps each variable to the older name it replaces, which is still read
// when the new one is empty.
var legacy = map[string]string{ //nolint:gosec // variable names, not credentials
	APIAccessRouterURL:        "API_ACCESS_ROUTER_URL",
	APIAccessCAFile:           "API_ACCESS_CA_FILE",
	APIAccessInsecureTLS:      "API_ACCESS_INSECURE_TLS",
	APIAccessCAPToken:         "API_ACCESS_CAP_TOKEN",
	APIAccessTokenExchangeURL: "API_ACCESS_TOKEN_EXCHANGE_URL",
	APIAccessBearerToken:      "API_ACCESS_BEARER_TOKEN",
	JWKSURL:                   "GRAFANA_JWKS_URL",
	JWKS:                      "GRAFANA_JWKS",
}

// LookupFunc looks up an environment variable, like os.LookupEnv. Packages
// that take one let tests supply the environment.
type LookupFunc func(name string) (string, bool)

// Get returns the value of the variable name, or of the older name it
// replaces if it is empty. It returns "" if neither is set.
func Get(name string) string {
	v, _ := Lookup(name)
	return v
}

// Lookup returns the value of the variable name and whether it is set, like
// os.LookupEnv. If name is empty or unset and it replaces an older name that is
// set, Lookup returns the older name's value.
func Lookup(name string) (string, bool) {
	v, ok := os.LookupEnv(name)
	if v != "" {
		return v, true
	}
	if old, isLegacy := legacy[name]; isLegacy {
		if lv, lok := os.LookupEnv(old); lok {
			return lv, true
		}
	}
	return v, ok
}

// StandaloneAddress returns the name of the variable that holds the address of
// pluginID when it is started on its own for debugging.
func StandaloneAddress(pluginID string) string {
	return StandaloneAddressPrefix + strings.ReplaceAll(strings.ToUpper(pluginID), "-", "_")
}
