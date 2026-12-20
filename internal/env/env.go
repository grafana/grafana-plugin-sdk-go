// Package env supplies the process settings for SDK clients created
// during plugin.Run. Outside a launch the SDK uses the environment directly.
package env

import (
	"errors"
	"os"
	"sync/atomic"

	names "github.com/grafana/grafana-plugin-sdk-go/v3/config/env"
)

var active atomic.Pointer[map[string]*string]

// Install takes ownership of an immutable snapshot until cleanup finishes.
// A process can serve only one plugin.Run at a time.
func Install(settings map[string]*string) (func(), error) {
	if !active.CompareAndSwap(nil, &settings) {
		return nil, errors.New("plugin.Run already active")
	}
	return func() { active.CompareAndSwap(&settings, nil) }, nil
}

// Lookup reads settings bound to the launch, including absent keys.
func Lookup(name string) (string, bool) {
	if settings := active.Load(); settings != nil {
		if v, ok := (*settings)[name]; ok {
			if v == nil {
				return "", false
			}
			return *v, true
		}
	}
	return lookup(name)
}

// Get returns the setting or the empty string.
func Get(name string) string { v, _ := Lookup(name); return v }

// legacy maps each variable to the older name it replaces, which is still read
// when the new one is empty.
var legacy = map[string]string{ //nolint:gosec // variable names, not credentials
	names.APIAccessRouterURL:        "API_ACCESS_ROUTER_URL",
	names.APIAccessCAFile:           "API_ACCESS_CA_FILE",
	names.APIAccessInsecureTLS:      "API_ACCESS_INSECURE_TLS",
	names.APIAccessCAPToken:         "API_ACCESS_CAP_TOKEN",
	names.APIAccessTokenExchangeURL: "API_ACCESS_TOKEN_EXCHANGE_URL",
	names.APIAccessBearerToken:      "API_ACCESS_BEARER_TOKEN",
	names.JWKSURL:                   "GRAFANA_JWKS_URL",
	names.JWKS:                      "GRAFANA_JWKS",
}

// lookup returns the value of the variable name and whether it is set, like
// os.LookupEnv. If name is empty or unset and it replaces an older name that is
// set, Lookup returns the older name's value.
func lookup(name string) (string, bool) {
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
