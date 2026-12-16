package resourceclient

import (
	"context"
	"errors"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

var _ resource.CustomRouteClient = &CustomRouteClient{}

// CustomRouteClient implements resource.CustomRouteClient for the routes of one API group and version
// that are not tied to a kind. Create it with ClientRegistry.GetCustomRouteClient.
type CustomRouteClient struct {
	groupVersionClient *groupVersionClient
	defaultNamespace   string
}

// NamespacedRequest calls a namespaced route. An empty namespace means the client's default
// namespace; with no default either, it is an error, since the request would otherwise go to the
// cluster-wide route of the same path. Call ClusteredRequest for that.
func (c *CustomRouteClient) NamespacedRequest(ctx context.Context, namespace string, opts resource.CustomRouteRequestOptions) ([]byte, error) {
	if namespace == "" {
		namespace = c.defaultNamespace
	}
	if strings.TrimSpace(namespace) == "" {
		return nil, errors.New("a namespace is required for a namespaced route; call ClusteredRequest for a cluster-wide one")
	}
	return c.groupVersionClient.customRouteRequest(ctx, namespace, "", "", opts)
}

func (c *CustomRouteClient) ClusteredRequest(ctx context.Context, opts resource.CustomRouteRequestOptions) ([]byte, error) {
	return c.groupVersionClient.customRouteRequest(ctx, "", "", "", opts)
}
