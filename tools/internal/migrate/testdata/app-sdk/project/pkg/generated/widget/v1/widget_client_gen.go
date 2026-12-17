package v1

import "github.com/grafana/grafana-app-sdk/resource"

// WidgetClient is a client that grafana-app-sdk generated without a header.
type WidgetClient struct {
	client *resource.TypedClient[resource.Object]
}
