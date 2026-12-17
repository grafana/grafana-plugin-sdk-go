// Package app is an app with a watcher.
package app

import (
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
