// Package widgets lists widgets with the generated client.
package widgets

import (
	"github.com/grafana/grafana-app-sdk/plugin"
	"github.com/grafana/grafana-app-sdk/resource"

	widgetv1 "example.com/project/pkg/generated/widget/v1"
)

// Service lists widgets.
type Service struct {
	gen     resource.ClientGenerator
	widgets *widgetv1.WidgetClient
}

// New returns a Service. Its generator only reaches generated clients, so it becomes a registry.
func New(gen resource.ClientGenerator) (*Service, error) {
	widgets, err := widgetv1.NewWidgetClientFromGenerator(gen)
	if err != nil {
		return nil, err
	}
	return &Service{gen: gen, widgets: widgets}, nil
}

// Run builds the service from the plugin's generator, which stays marked.
func Run() error {
	gen := plugin.BuildClientGenerator("kubeconfig")
	_, err := New(gen)
	return err
}

// Escapes hands its generator to app-sdk, so it keeps its type.
func Escapes(gen resource.ClientGenerator) plugin.Option {
	return plugin.WithClientGenerator(gen)
}
