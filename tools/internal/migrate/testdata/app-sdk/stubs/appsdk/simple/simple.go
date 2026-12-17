// Package simple is a stub of grafana-app-sdk's simple package.
package simple

import "github.com/grafana/grafana-app-sdk/operator"

// AppManagedKind is a kind an app manages.
type AppManagedKind struct {
	Kind    string
	Watcher operator.ResourceWatcher
}

// AppConfig configures an App.
type AppConfig struct{ ManagedKinds []AppManagedKind }

// App is an app-sdk app.
type App struct{}

// NewApp returns an App.
func NewApp(AppConfig) (*App, error) { return &App{}, nil }
