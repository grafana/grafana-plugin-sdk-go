// Package testapp is the SDK's test app. It has one kind, Widget, in versions v1alpha1 and v1,
// and uses each feature an app gets from plugin.Run once:
//
//   - conversion between v1alpha1 and v1 (conversion.go);
//   - validation and mutation of v1 widgets (admission.go);
//   - a route on a widget, and namespaced and cluster-scoped routes on v1 (routes.go);
//   - data queries, answered in chunks (query.go);
//   - health checks, named and as a CheckHealth handler (this file);
//   - metrics on the default Prometheus registry (metrics.go);
//   - a named runnable for background work (ticker.go).
//
// The kinds are in testapp/kinds, and the code generated from them in testapp/pkg/apis.
package testapp

import (
	"context"
	"encoding/json/v2"
	"fmt"

	"github.com/grafana/authlib/types"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	pluginv3 "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv3"
	"github.com/grafana/grafana-plugin-sdk-go/v3/health"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin/appadapter"
	"github.com/grafana/grafana-plugin-sdk-go/v3/simple"
	"github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/manifestdata"
	testappv1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testapp/v1"
	testappv1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testapp/v1alpha1"
)

// Name is the app's name, as in its manifest.
const Name = "testapp"

// Provider returns the app's provider, for plugin.Run.
func Provider() app.Provider {
	return simple.NewAppProvider(manifestdata.LocalManifest(), nil, New)
}

// App is a simple.App with its own health checks.
type App struct {
	*simple.App
}

var _ appadapter.CheckHealthHandler = (*App)(nil)

// New builds the app. plugin.Run calls it through the provider.
func New(cfg app.Config) (app.App, error) {
	widgetsV1 := testappv1.WidgetKind()
	a, err := simple.NewApp(simple.AppConfig{
		Name: Name,
		ManagedKinds: []simple.AppManagedKind{
			{Kind: testappv1alpha1.WidgetKind()},
			{
				Kind:      widgetsV1,
				Validator: widgetValidator{},
				Mutator:   widgetMutator{},
				CustomRoutes: simple.AppCustomRouteHandlers{
					{Method: simple.AppCustomRouteMethodGet, Path: "describe"}: describeWidget,
				},
			},
		},
		Converters: map[schema.GroupKind]simple.Converter{
			widgetsV1.GroupVersionKind().GroupKind(): widgetConverter{},
		},
		VersionedCustomRoutes: map[string]simple.AppVersionRouteHandlers{
			testappv1.APIVersion: {
				{Namespaced: true, Method: simple.AppCustomRouteMethodGet, Path: "hello"}:  hello,
				{Namespaced: false, Method: simple.AppCustomRouteMethodPost, Path: "echo"}: echo,
			},
		},
	})
	if err != nil {
		return nil, err
	}
	// The ticker runs with the rest of the app's runner, or on its own with GF_APP_TARGET=ticker.
	if err := a.AddNamedRunnable(tickerName, newTicker()); err != nil {
		return nil, err
	}
	// Fail at startup, rather than on the first request, if the code and the manifest disagree.
	if err := a.ValidateManifest(cfg.ManifestData); err != nil {
		return nil, err
	}
	return &App{App: a}, nil
}

// HealthChecks adds the app's own named check to the simple.App's. CheckHealth runs them all
// first, and reports each failed one by name.
func (a *App) HealthChecks() []health.Check {
	return append(a.App.HealthChecks(), conversionCheck{})
}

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

// CheckHealth answers the host's health checks once the named checks pass. It checks the
// settings, and reports them with the namespace and the caller, so a request's identity and
// settings are visible from the dev server.
func (a *App) CheckHealth(ctx context.Context, req *pluginv3.CheckHealthRequest) (*pluginv3.CheckHealthResponse, error) {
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

// conversionCheck converts a v1alpha1 widget to v1, so a health check fails if conversion does.
type conversionCheck struct{}

func (conversionCheck) HealthCheckName() string { return "conversion" }

func (conversionCheck) HealthCheck(context.Context) error {
	sample := testappv1alpha1.NewWidget()
	sample.APIVersion = testappv1alpha1.GroupVersion.String()
	sample.Kind = "Widget"
	sample.Spec.Title = "health check"
	sample.Spec.Size = 50
	raw, err := json.Marshal(sample)
	if err != nil {
		return err
	}
	_, err = widgetConverter{}.Convert(simple.RawKind{
		Kind:       "Widget",
		APIVersion: testappv1alpha1.GroupVersion.String(),
		Group:      testappv1alpha1.GroupVersion.Group,
		Version:    testappv1alpha1.GroupVersion.Version,
		Raw:        raw,
	}, testappv1.GroupVersion.String())
	return err
}
