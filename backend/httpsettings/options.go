package httpsettings

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/httpclient"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/proxy"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

const (
	dataCustomOptionsKey       = "grafanaData"
	secureDataCustomOptionsKey = "grafanaSecureData"
)

// Options builds outbound HTTP options from a settings resource's settings and decrypted secure
// values. An app's settings are the spec of its Settings, and a data source's its spec.jsonData. A nil resource uses the default HTTP options.
// Basic authentication is configured by the settings' basicAuth and basicAuthUser,
// with basicAuthPassword in the decrypted secure values.
func Options(obj *pluginproto.ResourceObject) (httpclient.Options, error) {
	httpSettings, err := readSettings(obj)
	if err != nil {
		return httpclient.Options{}, err
	}
	opts := httpSettings.options()
	// Keep the HTTP middleware's metric and logging labels. Resource names replace UIDs,
	// and the API group identifies the plugin's settings type.
	opts.Labels["datasource_name"] = obj.GetName()
	opts.Labels["datasource_uid"] = obj.GetName()
	opts.Labels["datasource_type"] = obj.GetGroup()
	setCustomOptions(&opts, httpSettings)
	opts.ProxyOptions, err = proxyOptions(obj, httpSettings.JSONData)
	return opts, err
}

// appResource is the resource of an app's Settings, whose spec holds the app's settings.
const appResource = "app"

// readSettings reads the plugin's settings from a settings resource: the spec of an app's
// Settings, or the spec.jsonData of a data source.
func readSettings(obj *pluginproto.ResourceObject) (*settings, error) {
	var jsonData jsontext.Value
	if raw := obj.GetRaw(); len(raw) > 0 {
		var err error
		if obj.GetResource() == appResource {
			var object struct {
				Spec jsontext.Value `json:"spec"`
			}
			err = json.Unmarshal(raw, &object)
			jsonData = object.Spec
		} else {
			var object struct {
				Spec struct {
					JSONData jsontext.Value `json:"jsonData"`
				} `json:"spec"`
			}
			err = json.Unmarshal(raw, &object)
			jsonData = object.Spec.JSONData
		}
		if err != nil {
			return nil, fmt.Errorf("HTTP settings: %w", err)
		}
	}
	return parse(jsonData, obj.GetDecryptedSecureValues())
}

func setCustomOptions(opts *httpclient.Options, httpSettings *settings) {
	opts.CustomOptions = map[string]any{}

	if httpSettings.JSONData != nil {
		opts.CustomOptions[dataCustomOptionsKey] = httpSettings.JSONData
	}

	if httpSettings.SecureJSONData != nil {
		opts.CustomOptions[secureDataCustomOptionsKey] = httpSettings.SecureJSONData
	}
}

// JSONData returns the settings that [Options] read, an app's spec or a data source's
// spec.jsonData, from the options it built, or nil.
func JSONData(opts httpclient.Options) map[string]any {
	jsonData, _ := opts.CustomOptions[dataCustomOptionsKey].(map[string]any)
	return jsonData
}

// SecureJSONData returns the resource's decrypted secure values from options built by [Options], or nil.
func SecureJSONData(opts httpclient.Options) map[string]string {
	secureJSONData, _ := opts.CustomOptions[secureDataCustomOptionsKey].(map[string]string)
	return secureJSONData
}

// ProxyOptions returns the secure socks proxy options for a settings resource, or nil
// when its settings do not set enableSecureSocksProxy. The proxy client configuration comes
// from the GF_SECURE_SOCKS_DATASOURCE_PROXY_* environment variables (see package env).
func ProxyOptions(obj *pluginproto.ResourceObject) (*proxy.Options, error) {
	s, err := readSettings(obj)
	if err != nil {
		return nil, err
	}
	return proxyOptions(obj, s.JSONData)
}

// ProxyClient returns a secure socks proxy client for connections that do not go through
// an HTTP client built from [Options].
func ProxyClient(obj *pluginproto.ResourceObject) (proxy.Client, error) {
	proxyOpts, err := ProxyOptions(obj)
	if err != nil {
		return nil, err
	}
	return proxy.New(proxyOpts), nil
}

func proxyOptions(obj *pluginproto.ResourceObject, dat map[string]any) (*proxy.Options, error) {
	opts := &proxy.Options{}

	opts.Enabled = proxy.SecureSocksProxyEnabledOnDS(dat)
	if !opts.Enabled {
		return nil, nil
	}

	opts.DatasourceName = obj.GetName()
	opts.DatasourceType = obj.GetGroup()

	opts.Auth = &proxy.AuthOptions{}
	opts.Timeouts = &proxy.TimeoutOptions{}
	if v, exists := dat["secureSocksProxyUsername"]; exists {
		username, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("secureSocksProxyUsername must be a string")
		}
		opts.Auth.Username = username
	} else {
		// The resource name is the stable settings identifier.
		opts.Auth.Username = obj.GetName()
	}

	if v, exists := obj.GetDecryptedSecureValues()["secureSocksProxyPassword"]; exists {
		opts.Auth.Password = v
	}

	if v, exists := dat["timeout"]; exists {
		if iv, ok := v.(float64); ok {
			opts.Timeouts.Timeout = time.Duration(iv) * time.Second
		}
	} else {
		opts.Timeouts.Timeout = proxy.DefaultTimeoutOptions.Timeout
	}

	if v, exists := dat["keepAlive"]; exists {
		if iv, ok := v.(float64); ok {
			opts.Timeouts.KeepAlive = time.Duration(iv) * time.Second
		}
	} else {
		opts.Timeouts.KeepAlive = proxy.DefaultTimeoutOptions.KeepAlive
	}

	return opts, nil
}
