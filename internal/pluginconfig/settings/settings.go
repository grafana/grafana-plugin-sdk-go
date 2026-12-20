// Package settings supplies the process settings for SDK clients created
// during plugin.Run. Outside a launch the SDK uses the environment directly.
package settings

import (
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/v3/env"
)

// InstanceSettings preserves the distinction between omitted limits and explicit zeroes.
type InstanceSettings struct {
	Capacity    *int
	TTL         *time.Duration
	IdleTimeout *time.Duration
}

// Snapshot is the SDK configuration for one launch. Instance settings are
// keyed by the full section name.
type Snapshot struct {
	Values    map[string]*string
	Instances map[string]InstanceSettings
}

var active atomic.Pointer[Snapshot]

// Instances returns the settings resolved at launch for a section.
func Instances(section string) (InstanceSettings, bool) {
	if settings := active.Load(); settings != nil {
		v, ok := settings.Instances[section]
		return v, ok
	}
	return InstanceSettings{}, false
}

// Install takes ownership of an immutable snapshot until cleanup finishes.
// A process can serve only one plugin.Run at a time.
func Install(settings *Snapshot) (func(), error) {
	if settings == nil {
		return nil, errors.New("missing plugin settings")
	}
	if !active.CompareAndSwap(nil, settings) {
		return nil, errors.New("plugin.Run already active")
	}
	previous := defaultLevel.Level()
	defaultLevel.Set(parseLevel(Get(LogLevel)))
	return sync.OnceFunc(func() {
		// Restore the level before allowing another launch to take ownership.
		defaultLevel.Set(previous)
		active.Store(nil)
	}), nil
}

// Lookup reads settings bound to the launch, including absent keys.
func Lookup(name string) (string, bool) {
	if settings := active.Load(); settings != nil {
		if v, ok := settings.Values[name]; ok {
			if v == nil {
				return "", false
			}
			return *v, true
		}
	}
	return lookup(name)
}

// Get returns the resolved launch setting or the empty string.
// Outside plugin.Run it reads the environment.
func Get(name string) string { v, _ := Lookup(name); return v }

// legacy maps each variable to the older name it replaces, which is still read
// when the new one is empty.
var legacy = map[string]string{ //nolint:gosec // variable names, not credentials
	env.APIAccessRouterURL:        "API_ACCESS_ROUTER_URL",
	env.APIAccessCAFile:           "API_ACCESS_CA_FILE",
	env.APIAccessInsecureTLS:      "API_ACCESS_INSECURE_TLS",
	env.APIAccessCAPToken:         "API_ACCESS_CAP_TOKEN",
	env.APIAccessTokenExchangeURL: "API_ACCESS_TOKEN_EXCHANGE_URL",
	env.APIAccessBearerToken:      "API_ACCESS_BEARER_TOKEN",
	env.JWKSURL:                   "GRAFANA_JWKS_URL",
	env.JWKS:                      "GRAFANA_JWKS",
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
