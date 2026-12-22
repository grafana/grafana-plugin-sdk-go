// Package app is an app with a watcher.
package app

import (
	"context"

	"github.com/grafana/grafana-app-sdk/app"
	"github.com/grafana/grafana-app-sdk/operator"
	"github.com/grafana/grafana-app-sdk/resource"
	"github.com/grafana/grafana-app-sdk/simple"
	"k8s.io/client-go/rest"
)

// New returns the app.
func New(w operator.ResourceWatcher, c resource.Client, _ *rest.Config) (*simple.App, error) {
	if err := c.Watch("default"); err != nil {
		return nil, err
	}
	return simple.NewApp(simple.AppConfig{
		ManagedKinds: []simple.AppManagedKind{{Kind: "Widget", Watcher: w}},
	})
}

// NewApp builds the app with a validator and its watcher, which v3 does not run: migrate
// keeps both, unused, with notes on their v3 handlers.
func NewApp(w operator.ResourceWatcher) (app.App, error) {
	a, err := simple.NewApp(simple.AppConfig{
		ManagedKinds: []simple.AppManagedKind{{
			Kind:      "Widget",
			Watcher:   w,
			Validator: &simple.Validator{ValidateFunc: func(context.Context, *app.AdmissionRequest) error { return nil }},
		}},
	})
	if err != nil {
		return nil, err
	}
	return a, nil
}
