// Package testapp exercises the SDK's generated service handlers, routes, metrics and runners.
package testapp

import (
	"context"
	"encoding/json/v2"
	"fmt"

	"github.com/grafana/authlib/types"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	pluginv3 "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv3"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
	"github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/manifestdata"
)

const Name = "testapp"

// New registers the test app's handlers, process probes and background work.
func New() plugin.ServeOpts {
	h := &handlers{}
	return plugin.ServeOpts{
		PluginID: Name,
		Manifest: []app.Manifest{manifestdata.LocalManifest()},

		Handlers: plugin.Handlers{
			Admission:    h,
			Conversion:   h,
			DataQuery:    nil, // NOTE we only fill the ones we need
			RouteHandler: routes.NewRouteHandler(newRoutes()),
			Health:       h,
		},
		Runners: []plugin.Runnable{newTicker()},
		Healthy: func(context.Context) error { return nil },
		Ready:   func(context.Context) error { return nil },
	}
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
func (a *handlers) CheckHealth(ctx context.Context, req *pluginv3.CheckHealthRequest) (*pluginv3.CheckHealthResponse, error) {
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
	status := pluginv3.CheckHealthResponse_HEALTH_STATUS_OK
	message := fmt.Sprintf("testapp is working, called by %s", user)
	if settings, err := readSettings(obj); err != nil {
		status, message = pluginv3.CheckHealthResponse_HEALTH_STATUS_ERROR, err.Error()
	} else {
		details.Amplitude = settings.Amplitude
		if err := checkUpstream(ctx, obj, settings.URL); err != nil {
			status, message = pluginv3.CheckHealthResponse_HEALTH_STATUS_ERROR, err.Error()
		}
	}
	raw, err := json.Marshal(details)
	if err != nil {
		return nil, err
	}
	return pluginv3.CheckHealthResponse_builder{
		Status:      &status,
		Message:     &message,
		JsonDetails: raw,
	}.Build(), nil
}
