package apiclient

import (
	"context"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

var _ resource.CustomRouteClient = &CustomRouteClient{}

// CustomRouteClient implements resource.CustomRouteClient for the routes of one API group and version
// that are not tied to a kind. Create it with ClientRegistry.GetCustomRouteClient.
type CustomRouteClient struct {
	groupVersionClient *groupVersionClient
	defaultNamespace   string
}

func (c *CustomRouteClient) NamespacedRequest(ctx context.Context, namespace string, opts resource.CustomRouteRequestOptions) ([]byte, error) {
	if namespace == "" {
		namespace = c.defaultNamespace
	}
	return c.groupVersionClient.customRouteRequest(ctx, namespace, "", "", opts)
}

func (c *CustomRouteClient) ClusteredRequest(ctx context.Context, opts resource.CustomRouteRequestOptions) ([]byte, error) {
	return c.groupVersionClient.customRouteRequest(ctx, "", "", "", opts)
}
