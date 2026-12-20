// Package testapp exercises the SDK's generated service handlers, routes, metrics and runners.
package testapp

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/grafana/authlib/types"

	pluginproto "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginconfig"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
	"github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/manifestdata"
	testappv1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testappapp/v1"
	datasourcev0alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testappappdatasource/v0alpha1"
)

// Config declares the process settings for the instance cache and runners.
type Config struct {
	Instances struct {
		Capacity    int           `default:"128"`
		IdleTimeout time.Duration `default:"5m"`
	}
	Watcher struct {
		Interval time.Duration `default:"1m"`
	}
	Reconciler struct {
		Interval time.Duration `default:"5m"`
	}
}

// Validate checks intervals before a runner creates its ticker.
func (c Config) Validate() error {
	if c.Watcher.Interval <= 0 || c.Reconciler.Interval <= 0 {
		return fmt.Errorf("watcher and reconciler intervals must be positive")
	}
	return nil
}

// New constructs the app for in-process tests without launch inputs.
func New() (plugin.RunOpts, error) {
	cfg, _, err := pluginconfig.Load[Config](pluginconfig.Sources{Lookup: func(string) (string, bool) { return "", false }})
	if err != nil {
		return plugin.RunOpts{}, err
	}
	return Configure(cfg)
}

// Configure registers handlers, probes and background work.
// Pass Configure to plugin.Run, which owns the configuration and its cleanup.
func Configure(cfg Config) (plugin.RunOpts, error) {
	h := &handlers{}
	config := plugin.RunOpts{
		Manifest: manifestdata.LocalPluginManifest(),
		Handlers: plugin.Handlers{
			Admission:        h,
			Conversion:       h,
			QueryChunkedData: h,
			CallRoute:        plugin.CallRouteHandlerFunc(routes.NewHandler(newRoutes(nil)).CallRoute),
			CheckHealth:      h,
		},
	}
	if err := config.ManageInstances(
		testappv1.WidgetKind().GroupResource(),
		newWidgetHandlers, // Called each time a new instance is referenced
		plugin.WithInstanceCacheCapacity(cfg.Instances.Capacity),
		plugin.WithInstanceIdleTimeout(cfg.Instances.IdleTimeout),
	); err != nil {
		return plugin.RunOpts{}, err
	}
	config.Runnables = []plugin.Runnable{
		newTicker("watcher", cfg.Watcher.Interval),
		newTicker("reconciler", cfg.Reconciler.Interval),
	}
	return config, nil
}

// newWidgetHandlers decodes the parent revision for each runtime entry. Its routes share that snapshot.
func newWidgetHandlers(_ context.Context, parent *pluginproto.ResourceObject) (plugin.Instance, error) {
	var widget testappv1.Widget
	if err := json.Unmarshal(parent.GetRaw(), &widget); err != nil {
		return plugin.Instance{}, fmt.Errorf("read widget: %w", err)
	}
	return plugin.Instance{CallRoute: routes.NewHandler(newRoutes(&widget))}, nil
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
		typed.Application = "testapp"
		responseDetails = typed
	case "datasources":
		typed := datasourcev0alpha1.NewDataSourceHealthCheckDetails()
		typed.Application = "testapp"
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
