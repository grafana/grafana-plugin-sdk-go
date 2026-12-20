// Package wiring builds an app-sdk app, which migrate rewrites to return plugin.RunOpts.
package wiring

import (
	"github.com/grafana/grafana-app-sdk/app"
	"github.com/grafana/grafana-app-sdk/plugin"
	"github.com/grafana/grafana-app-sdk/simple"

	"example.com/project/pkg/generated/manifestdata"
	widgetv1 "example.com/project/pkg/generated/widget/v1"
)

// Manifest is the app's manifest.
var Manifest = manifestdata.LocalManifest

type jobs struct{}

func (jobs) Run() error { return nil }

type mutator struct{}

func (mutator) Mutate(o any) (any, error) { return o, nil }

var _ simple.KindMutator = mutator{}

func validate(any) error { return nil }

// New builds the app. Its validator, mutator and routes become v3 handlers.
func New(cfg app.Config) (app.App, error) {
	// gen feeds AppConfig.ClientGenerator, which goes, and the generated client, which gets
	// the registry built in its place.
	gen := plugin.BuildClientGenerator(cfg.KubeConfig)
	if _, err := widgetv1.NewWidgetClientFromGenerator(gen); err != nil {
		return nil, err
	}
	a, err := simple.NewApp(simple.AppConfig{
		Name:            "widgets",
		ClientGenerator: gen,
		ManagedKinds: []simple.AppManagedKind{
			{Kind: "Gadget"},
			{
				Kind:         "Widget",
				Validator:    &simple.Validator{ValidateFunc: validate},
				Mutator:      mutator{},
				CustomRoutes: simple.AppCustomRouteHandlers{"/spin": func() {}},
			},
		},
		VersionedCustomRoutes: map[string]simple.AppVersionRouteHandlers{"v1": {"/report": func() {}}},
	})
	if err != nil {
		return nil, err
	}
	a.AddRunnable(jobs{})
	return a, nil
}
