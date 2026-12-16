// Package testapp exercises the SDK's generated service handlers, routes, metrics and runners.
package testapp

import (
	"context"
	"encoding/json/v2"
	"fmt"

	"github.com/grafana/authlib/types"

	"github.com/grafana/grafana-plugin-sdk-go/v4/app"
	"github.com/grafana/grafana-plugin-sdk-go/v4/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v4/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v4/routes"
	"github.com/grafana/grafana-plugin-sdk-go/v4/testapp/pkg/apis/manifestdata"
	testappv1 "github.com/grafana/grafana-plugin-sdk-go/v4/testapp/pkg/apis/testapp/v1"
)

const Name = "testapp"

// New registers handlers, probes and background work.
// Pass New to plugin.Run, which owns the configuration and its cleanup.
func New() (plugin.Config, error) {
	h := &handlers{}
	managed, err := plugin.NewInstanceManager(
		plugin.Handlers{
			Admission:    h,
			Conversion:   h,
			RouteHandler: routes.NewRouteHandler(newRoutes(nil)),
			Health:       h,
		},
		newWidgetInstance,
		plugin.WithInstanceCapacity(128),
	)
	if err != nil {
		return plugin.Config{}, err
	}
	config, err := managed.Config(plugin.ManagedRoutes)
	if err != nil {
		return config, err
	}
	config.PluginID = Name
	config.Manifest = []app.Manifest{manifestdata.LocalManifest()}
	config.Runners = []plugin.Runnable{newTicker()}
	return config, nil
}

// newWidgetInstance decodes each parent revision once. Its routes share that snapshot.
func newWidgetInstance(_ context.Context, parent *pluginproto.ResourceObject) (plugin.ResourceHandlers, error) {
	if parent.GetResource() == "app" {
		// Settings routes use the direct RouteHandler with each request's parent.
		return plugin.ResourceHandlers{}, nil
	}
	var widget testappv1.Widget
	if err := json.Unmarshal(parent.GetRaw(), &widget); err != nil {
		return plugin.ResourceHandlers{}, fmt.Errorf("read widget: %w", err)
	}
	return plugin.ResourceHandlers{RouteHandler: routes.NewRouteHandler(newRoutes(&widget))}, nil
}

type handlers struct{}

// healthDetails is the json_details of a health check.
type healthDetails struct {
	Namespace string `json:"namespace"`
	User      string `json:"user"`
	// Resource names the settings object that was checked, if the request had one.
	Resource *resourceRef `json:"resource,omitempty"`
	// Amplitude is the settings' amplitude, when they are valid.
	Amplitude float64 `json:"amplitude,omitzero"`
}

type resourceRef struct {
	Name            string `json:"name"`
	ResourceVersion string `json:"resourceVersion,omitempty"`
}

// CheckHealth checks the settings and optional upstream endpoint, and reports them with the namespace and the caller, so a request's identity and
// settings are visible from the dev server.
func (a *handlers) CheckHealth(ctx context.Context, req *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
	user := "nobody (no access token)"
	if info, ok := types.AuthInfoFrom(ctx); ok {
		user = info.GetUsername()
		if user == "" {
			user = info.GetSubject()
		}
	}
	obj := req.GetResource()
	details := healthDetails{Namespace: obj.GetNamespace(), User: user}
	if obj.GetName() != "" {
		details.Resource = &resourceRef{Name: obj.GetName(), ResourceVersion: obj.GetRv()}
	}
	status := pluginproto.CheckHealthResponse_HEALTH_STATUS_OK
	message := fmt.Sprintf("testapp is working, called by %s", user)
	if settings, err := readSettings(obj); err != nil {
		status, message = pluginproto.CheckHealthResponse_HEALTH_STATUS_ERROR, err.Error()
	} else {
		details.Amplitude = settings.Amplitude
		if err := checkUpstream(ctx, obj, settings.URL); err != nil {
			status, message = pluginproto.CheckHealthResponse_HEALTH_STATUS_ERROR, err.Error()
		}
	}
	var responseDetails any = details
	switch obj.GetResource() {
	case "app":
		typed := testappv1.NewSettingsHealthCheckDetails()
		typed.Application = Name
		responseDetails = typed
	case "datasources":
		typed := testappv1.NewDataSourceHealthCheckDetails()
		typed.Application = Name
		responseDetails = typed
	}
	raw, err := json.Marshal(responseDetails)
	if err != nil {
		return nil, err
	}
	return pluginproto.CheckHealthResponse_builder{
		Status:      &status,
		Message:     &message,
		JsonDetails: raw,
	}.Build(), nil
}
