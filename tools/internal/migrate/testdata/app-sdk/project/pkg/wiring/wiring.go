// Package wiring builds an app-sdk app, which migrate rewrites to return plugin.RunOpts.
package wiring

import (
	"context"
	"errors"
	"log/slog"

	"github.com/grafana/grafana-app-sdk/app"
	"github.com/grafana/grafana-app-sdk/plugin"
	"github.com/grafana/grafana-app-sdk/resource"
	"github.com/grafana/grafana-app-sdk/simple"

	gizmov1 "example.com/project/pkg/generated/gizmo/v1"
	"example.com/project/pkg/generated/manifestdata"
	widgetv1 "example.com/project/pkg/generated/widget/v1"
)

// Manifest is the app's manifest.
var Manifest = manifestdata.LocalManifest

// jobs is background work, which migrate gives a target and a health check.
type jobs struct{}

func (jobs) Run(context.Context) error { return nil }

// mutator keeps a widget on create, and records who wrote it, which v3 reads from the context.
type mutator struct{}

func (mutator) Mutate(_ context.Context, req *app.AdmissionRequest) (*app.MutatingResponse, error) {
	if !creating(req) {
		return nil, nil
	}
	if req.Object == nil || req.UserInfo.Username == "" {
		return nil, errors.New("no widget or no user")
	}
	return &app.MutatingResponse{UpdatedObject: req.Object}, nil
}

var _ simple.KindMutator = mutator{}

// creating reports whether req creates an object.
func creating(req *app.AdmissionRequest) bool {
	return req.Action == resource.AdmissionActionCreate
}

// validate only logs: it changes nothing, so migrate marks it to delete.
func validate(ctx context.Context, req *app.AdmissionRequest) error {
	slog.DebugContext(ctx, "validate")
	return nil
}

// sizes checks gizmos, whose CUE declares no validation hook, so Grafana never calls it.
type sizes struct{}

func (sizes) Validate(_ context.Context, req *app.AdmissionRequest) error {
	if req.Object == nil && req.OldObject == nil {
		return errors.New("no gizmo")
	}
	if req.Kind != "Gizmo" {
		return errors.New("not a gizmo: " + req.Group + "/" + req.Version)
	}
	meta := req.Object.GetStaticMetadata()
	if meta.Name == "" || req.Object.GetSpec() == nil {
		return errors.New("no name or spec")
	}
	return nil
}

// describe takes an app-sdk object, which becomes v3's resource.Object, a view of one.
func describe(obj resource.Object) string { return obj.GetStaticMetadata().Name }

// Provider is the app's provider, which becomes the configure function for v3's plugin.Run.
func Provider() app.Provider {
	return simple.NewAppProvider(manifestdata.LocalManifest(), nil, New)
}

// New builds the app. Its validator, mutator and routes stay, unused, with notes on their v3 handlers.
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
			{Kind: gizmov1.Kind(), Validator: sizes{}},
			{
				Kind:         widgetv1.Kind(),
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
	a.AddRunnable(&sweeper{})
	return a, nil
}
