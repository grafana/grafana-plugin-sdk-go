package resourceclient

import (
	"errors"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/grafana/grafana-plugin-sdk-go/v4/resource"
)

// A call on one object must name it, and fit the kind's scope. Otherwise the request would go to
// the collection (a delete would delete every object) or to the cluster-wide path. None of these
// calls may reach the API server.
func TestItemCallsNeedNameAndScope(t *testing.T) {
	sent := &countingTransport{}
	api, err := NewHTTPAPIClient("http://example.invalid", &http.Client{Transport: sent})
	require.NoError(t, err)
	namespaced, err := NewClient(api, testKind, DefaultClientConfig())
	require.NoError(t, err)
	clusterKind := testKind
	clusterKind.Schema = resource.NewSimpleSchema("group", "version", &resource.TypedSpecObject[testSpec]{}, &resource.TypedList[*resource.TypedSpecObject[testSpec]]{}, resource.WithKind("test"), resource.WithScope(resource.ClusterScope))
	cluster, err := NewClient(api, clusterKind, DefaultClientConfig())
	require.NoError(t, err)

	ctx := t.Context()
	route := resource.CustomRouteRequestOptions{Path: "/sub", Verb: http.MethodGet}
	calls := map[string]func(*Client, resource.Identifier) error{
		"get": func(c *Client, id resource.Identifier) error { _, err := c.Get(ctx, id); return err },
		"update": func(c *Client, id resource.Identifier) error {
			_, err := c.Update(ctx, id, getTestObject(), resource.UpdateOptions{ResourceVersion: "1"})
			return err
		},
		"update without a version": func(c *Client, id resource.Identifier) error {
			_, err := c.Update(ctx, id, getTestObject(), resource.UpdateOptions{})
			return err
		},
		"patch": func(c *Client, id resource.Identifier) error {
			_, err := c.Patch(ctx, id, resource.PatchRequest{}, resource.PatchOptions{})
			return err
		},
		"delete": func(c *Client, id resource.Identifier) error { return c.Delete(ctx, id, resource.DeleteOptions{}) },
		"subresource": func(c *Client, id resource.Identifier) error {
			_, err := c.SubresourceRequest(ctx, id, route)
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, call(namespaced, resource.Identifier{Namespace: "ns"}), errNoName)
			require.ErrorContains(t, call(namespaced, resource.Identifier{Name: "obj"}), "a namespace is required")
			require.ErrorIs(t, call(cluster, resource.Identifier{}), errNoName)
			require.ErrorContains(t, call(cluster, resource.Identifier{Namespace: "ns", Name: "obj"}), "cannot use namespace")
			require.Zero(t, sent.n.Swap(0), "a request reached the API server")
		})
	}

	t.Run("create needs a namespace for a namespaced kind", func(t *testing.T) {
		_, err := namespaced.Create(ctx, resource.Identifier{Name: "obj"}, getTestObject(), resource.CreateOptions{})
		require.ErrorContains(t, err, "a namespace is required")
		require.Zero(t, sent.n.Swap(0), "a request reached the API server")
	})

	t.Run("schemaless", func(t *testing.T) {
		schemaless := NewSchemalessClient(api, DefaultClientConfig())
		id := resource.FullIdentifier{Namespace: "ns", Group: "group", Version: "version", Kind: "test", Plural: "tests"}
		require.ErrorIs(t, schemaless.Delete(ctx, id, resource.DeleteOptions{}), errNoName)
		require.ErrorIs(t, schemaless.Get(ctx, id, getTestObject()), errNoName)
		require.Zero(t, sent.n.Swap(0), "a request reached the API server")
	})

	t.Run("custom route without a namespace", func(t *testing.T) {
		routes, err := NewClientRegistry(api, DefaultClientConfig()).GetCustomRouteClient(schema.GroupVersion{Group: "group", Version: "version"}, "")
		require.NoError(t, err)
		_, err = routes.NamespacedRequest(ctx, "", route)
		require.ErrorContains(t, err, "a namespace is required")
		require.Zero(t, sent.n.Swap(0), "a request reached the API server")
	})
}

// countingTransport counts the requests it is given, and fails each one.
type countingTransport struct{ n atomic.Int32 }

func (c *countingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	c.n.Add(1)
	return nil, errors.New("request sent")
}
