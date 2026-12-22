// Package simple is a stub of grafana-app-sdk's simple package.
package simple

import (
	"context"

	"github.com/grafana/grafana-app-sdk/app"
	"github.com/grafana/grafana-app-sdk/operator"
	"github.com/grafana/grafana-app-sdk/resource"
)

// KindValidator validates objects.
type KindValidator interface {
	Validate(context.Context, *app.AdmissionRequest) error
}

// KindMutator mutates objects.
type KindMutator interface {
	Mutate(context.Context, *app.AdmissionRequest) (*app.MutatingResponse, error)
}

// Validator calls ValidateFunc.
type Validator struct {
	ValidateFunc func(context.Context, *app.AdmissionRequest) error
}

// Validate calls ValidateFunc.
func (v *Validator) Validate(ctx context.Context, req *app.AdmissionRequest) error {
	return v.ValidateFunc(ctx, req)
}

// Mutator calls MutateFunc.
type Mutator struct {
	MutateFunc func(context.Context, *app.AdmissionRequest) (*app.MutatingResponse, error)
}

// Mutate calls MutateFunc.
func (m *Mutator) Mutate(ctx context.Context, req *app.AdmissionRequest) (*app.MutatingResponse, error) {
	return m.MutateFunc(ctx, req)
}

// AppCustomRouteHandlers are a kind's custom routes.
type AppCustomRouteHandlers map[string]func()

// AppVersionRouteHandlers are a version's custom routes.
type AppVersionRouteHandlers map[string]func()

// AppManagedKind is a kind an app manages.
type AppManagedKind struct {
	Kind         any
	Watcher      operator.ResourceWatcher
	Validator    KindValidator
	Mutator      KindMutator
	CustomRoutes AppCustomRouteHandlers
}

// AppConfig configures an App.
type AppConfig struct {
	Name                  string
	KubeConfig            string
	ClientGenerator       resource.ClientGenerator
	ManagedKinds          []AppManagedKind
	VersionedCustomRoutes map[string]AppVersionRouteHandlers
	Handler               any
}

// App is an app-sdk app.
type App struct{}

// Runner returns the app's runner.
func (*App) Runner() app.Runnable { return nil }

// AddRunnable adds background work.
func (*App) AddRunnable(app.Runnable) {}

// NewAppProvider returns a provider of apps that newApp makes.
func NewAppProvider(app.Manifest, any, func(app.Config) (app.App, error)) app.Provider { return nil }

// NewApp returns an App.
func NewApp(AppConfig) (*App, error) { return &App{}, nil }
