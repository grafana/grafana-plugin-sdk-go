// Package plugin is the example app's backend.
package plugin

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/backend/instancemgmt"
	"github.com/grafana/grafana-plugin-sdk-go/backend/log"
	"github.com/grafana/grafana-plugin-sdk-go/backend/resource/httpadapter"
)

type appSettings struct {
	APIURL string `json:"apiUrl"`
}

// App serves the example app's resources.
type App struct {
	backend.CallResourceHandler

	apiURL string
	token  string
	client *http.Client
}

// NewApp makes an app instance from the app's settings.
func NewApp(ctx context.Context, settings backend.AppInstanceSettings) (instancemgmt.Instance, error) {
	return newApp(ctx, settings, http.DefaultClient)
}

func newApp(_ context.Context, settings backend.AppInstanceSettings, client *http.Client) (instancemgmt.Instance, error) {
	s, err := parseSettings(settings)
	if err != nil {
		return nil, err
	}
	a := App{apiURL: s.APIURL, token: settings.DecryptedSecureJSONData["apiToken"], client: client}
	mux := http.NewServeMux()
	mux.HandleFunc("/projects", a.handleProjects)
	a.CallResourceHandler = httpadapter.New(mux)
	log.DefaultLogger.Info("app started", "api", a.apiURL)
	return &a, nil
}

// parseSettings reads the app's jsonData. It takes the settings object after the rewrite.
func parseSettings(settings backend.AppInstanceSettings) (appSettings, error) {
	var s appSettings
	err := json.Unmarshal(settings.JSONData, &s)
	return s, err
}

// Dispose closes the app's connections.
func (a *App) Dispose() {
	a.client.CloseIdleConnections()
}

// CheckHealth reports whether the app's API is configured.
func (a *App) CheckHealth(_ context.Context, _ *backend.CheckHealthRequest) (*backend.CheckHealthResult, error) {
	if a.apiURL == "" {
		return &backend.CheckHealthResult{Status: backend.HealthStatusError, Message: "no API URL"}, nil
	}
	return &backend.CheckHealthResult{Status: backend.HealthStatusOk, Message: "ok"}, nil
}

// grafanaToken returns the app's service-account token, for its calls to Grafana.
func grafanaToken(ctx context.Context) (string, error) {
	return backend.GrafanaConfigFromContext(ctx).PluginAppClientSecret()
}

// listsFolders reports whether the app lists Grafana's folders.
func listsFolders(ctx context.Context) bool {
	return backend.GrafanaConfigFromContext(ctx).FeatureToggles().IsEnabled("exampleFolders")
}
