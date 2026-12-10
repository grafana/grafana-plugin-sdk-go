// Package featureflags evaluates the feature flags of the Grafana instance
// hosting a plugin, through OpenFeature.
//
// Grafana passes its flag configuration in the plugin's environment. New reads
// it once, at startup, and returns an OpenFeature client for one source of
// flags:
//
//   - When Grafana advertises an OFREP endpoint (GF_INSTANCE_OPENFEATURE_PROVIDER_URL),
//     flags are evaluated remotely, and results are cached for the TTL that
//     Grafana advises (GF_INSTANCE_OPENFEATURE_CACHE_TTL), or DefaultCacheTTL.
//   - Otherwise, when Grafana passes an explicit toggle list
//     (GF_INSTANCE_FEATURE_TOGGLES_ENABLE), those toggles evaluate to true,
//     and every other flag to the default value passed by the caller.
//   - Otherwise flags are evaluated over OFREP at Grafana's own /ofrep/v1
//     endpoint, under the API server URL the API client uses
//     (GF_API_ACCESS_ROUTER_URL), with its CA and TLS settings. The endpoint
//     needs no authentication, so requests carry no token.
//
// New fails when the variables do not name one source: a provider URL
// without a provider type, a provider type without a provider URL, or both a
// provider URL and a toggle list. Call it at startup.
//
// Every evaluation targets the request's namespace, and carries the context
// attributes that Grafana asserts (GF_INSTANCE_OPENFEATURE_CONTEXT), which
// the caller cannot override. Pass the handler's context to the client, so
// it can find the namespace, and an empty openfeature.EvaluationContext or one
// with attributes of your own.
//
// The provider is registered under its own OpenFeature domain, Domain, so a
// plugin can still use OpenFeature's default provider for flags of its own.
//
// The package is opt-in: no other SDK package imports it, and only plugins
// that import it link OpenFeature.
package featureflags
