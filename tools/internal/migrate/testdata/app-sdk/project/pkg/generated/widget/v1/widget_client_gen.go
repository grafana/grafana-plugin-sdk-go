package v1

import "github.com/grafana/grafana-app-sdk/resource"

// WidgetClient is a client that grafana-app-sdk generated without a header.
type WidgetClient struct {
	client *resource.TypedClient[resource.Object]
}

// NewWidgetClientFromGenerator returns a client for widgets.
func NewWidgetClientFromGenerator(generator resource.ClientGenerator) (*WidgetClient, error) {
	return &WidgetClient{}, nil
}
