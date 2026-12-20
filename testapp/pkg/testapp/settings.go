package testapp

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/httpclient"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/httpsettings"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	testappv1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testappapp/v1"
)

// Settings is a data source's settings: the jsonData of the DataSource object that Grafana sends
// as the resource of each health check and query,
// {"apiVersion", "kind", "metadata", "spec": {"title", "jsonData": …}}. Every field is optional.
type Settings struct {
	// URL is an optional upstream endpoint to GET during a settings health check.
	URL string `json:"url,omitempty"`
	// Amplitude scales the wave that queries answer with. The default is 1. It must be above 0.
	Amplitude float64 `json:"amplitude,omitzero"`
	// Unit is the unit of the value field, such as "celsius".
	Unit string `json:"unit,omitempty"`
}

// readSettings reads the settings from a request's resource. A data source's are its jsonData. An
// app's settings object has its values directly in spec, as its kind declares; it is checked,
// and the wave keeps the defaults. A request without an object gets the defaults.
func readSettings(obj *pluginproto.ResourceObject) (Settings, error) {
	if obj.GetResource() == "app" {
		return Settings{Amplitude: 1}, checkAppSettings(obj)
	}
	var o struct {
		Spec struct {
			JSONData Settings `json:"jsonData"`
		} `json:"spec"`
	}
	o.Spec.JSONData.Amplitude = 1
	if raw := obj.GetRaw(); len(raw) > 0 {
		if err := json.Unmarshal(raw, &o); err != nil {
			return Settings{}, fmt.Errorf("settings: %w", err)
		}
	}
	if o.Spec.JSONData.Amplitude <= 0 {
		return Settings{}, errors.New("settings: amplitude must be above 0")
	}
	return o.Spec.JSONData, nil
}

// checkAppSettings checks the app's settings object, the Settings kind: spec.endpoint is
// required, and spec.retries is 0 or more. Without an object there is nothing to check.
func checkAppSettings(obj *pluginproto.ResourceObject) error {
	raw := obj.GetRaw()
	if len(raw) == 0 {
		return nil
	}
	var settings testappv1.Settings
	if err := json.Unmarshal(raw, &settings); err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	switch {
	case settings.Spec.Endpoint == "":
		return errors.New("settings: endpoint is required")
	case settings.Spec.Retries != nil && *settings.Spec.Retries < 0:
		return fmt.Errorf("settings: retries must be 0 or more, not %d", *settings.Spec.Retries)
	}
	return nil
}

// checkUpstream builds a client from the same settings object that supplied the URL.
func checkUpstream(ctx context.Context, obj *pluginproto.ResourceObject, url string) error {
	if url == "" {
		return nil
	}
	opts, err := httpsettings.Options(obj)
	if err != nil {
		return fmt.Errorf("upstream settings: %w", err)
	}
	client, err := httpclient.New(opts)
	if err != nil {
		return fmt.Errorf("upstream client: %w", err)
	}
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("upstream request: %w", err)
	}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("upstream request: %w", err)
	}
	defer res.Body.Close() //nolint:errcheck
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("upstream returned HTTP %d", res.StatusCode)
	}
	return nil
}
