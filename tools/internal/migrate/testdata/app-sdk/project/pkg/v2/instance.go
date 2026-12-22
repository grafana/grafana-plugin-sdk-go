// Package v2 serves the app's v2 calls from an instance that calls Grafana's API.
package v2

import (
	"context"

	"github.com/grafana/grafana-app-sdk/plugin"
	"github.com/grafana/grafana-app-sdk/resource"
	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/backend/instancemgmt"

	widgetv1 "example.com/project/pkg/generated/widget/v1"
)

// NewInstanceFactory returns the v2 instance factory. The registry built for the generator
// returns an error, which the factory returns with a plugin.Instance.
func NewInstanceFactory(kubeConfig string) func(context.Context, backend.AppInstanceSettings) (instancemgmt.Instance, error) {
	return func(context.Context, backend.AppInstanceSettings) (instancemgmt.Instance, error) {
		client, err := newClient(plugin.BuildClientGenerator(kubeConfig))
		if err != nil {
			return nil, err
		}
		return &instance{client: client}, nil
	}
}

// newClient makes the instance's client: its generator becomes a registry.
func newClient(gen resource.ClientGenerator) (*widgetv1.WidgetClient, error) {
	return widgetv1.NewWidgetClientFromGenerator(gen)
}

type instance struct{ client *widgetv1.WidgetClient }

// Dispose implements instancemgmt.InstanceDisposer.
func (i *instance) Dispose() {}
