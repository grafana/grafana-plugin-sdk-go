package resourceclient

import (
	"context"
	"github.com/grafana/grafana-plugin-sdk-go/v4/resource"

	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime"
)

// NamespacedClient is a typed client that is scoped to a single namespace.
// It prevents the user from having to specify the namespace in every request.
type NamespacedClient[T runtime.Object, L resource.ListObject] struct {
	cli       *TypedClient[T, L]
	namespace string
}

// NewNamespacedClient creates a new NamespacedClient.
func NewNamespaced[T runtime.Object, L resource.ListObject](cli *TypedClient[T, L], namespace string) *NamespacedClient[T, L] {
	return &NamespacedClient[T, L]{
		cli:       cli,
		namespace: namespace,
	}
}

// List lists all resources in the namespace.
func (c *NamespacedClient[T, L]) List(ctx context.Context, opts resource.ListOptions) (L, error) {
	return c.cli.List(ctx, c.namespace, opts)
}

// ListAll collects all remaining pages in the namespace.
func (c *NamespacedClient[T, L]) ListAll(ctx context.Context, opts resource.ListOptions) (L, error) {
	return c.cli.ListAll(ctx, c.namespace, opts)
}

// Get gets a resource by name in the namespace.
func (c *NamespacedClient[T, L]) Get(ctx context.Context, name string) (T, error) {
	return c.cli.Get(ctx, resource.Identifier{
		Namespace: c.namespace,
		Name:      name,
	})
}

// Create creates a resource in the namespace.
func (c *NamespacedClient[T, L]) Create(ctx context.Context, obj T, opts resource.CreateOptions) (T, error) {
	if err := c.setNamespace(obj); err != nil {
		var res T
		return res, err
	}
	return c.cli.Create(ctx, obj, opts)
}

func (c *NamespacedClient[T, L]) setNamespace(obj T) error {
	m, err := meta.Accessor(obj)
	if err != nil {
		return err
	}
	m.SetNamespace(c.namespace)
	return nil
}

// Update updates a resource in the namespace.
func (c *NamespacedClient[T, L]) Update(ctx context.Context, obj T, opts resource.UpdateOptions) (T, error) {
	if err := c.setNamespace(obj); err != nil {
		var res T
		return res, err
	}
	return c.cli.Update(ctx, obj, opts)
}

// Patch patches a resource in the namespace.
func (c *NamespacedClient[T, L]) Patch(
	ctx context.Context, name string, req resource.PatchRequest, opts resource.PatchOptions,
) (T, error) {
	return c.cli.Patch(ctx, resource.Identifier{
		Namespace: c.namespace,
		Name:      name,
	}, req, opts)
}

// Delete deletes a resource in the namespace.
func (c *NamespacedClient[T, L]) Delete(ctx context.Context, name string, opts resource.DeleteOptions) error {
	return c.cli.Delete(ctx, resource.Identifier{
		Namespace: c.namespace,
		Name:      name,
	}, opts)
}

// SubresourceRequest makes a request to a resource's subresource path using the provided verb.
// It returns the raw bytes of the response, or an error if the request returns an error.
func (c *NamespacedClient[T, L]) SubresourceRequest(ctx context.Context, name string, opts resource.CustomRouteRequestOptions) ([]byte, error) {
	return c.cli.SubresourceRequest(ctx, resource.Identifier{
		Namespace: c.namespace,
		Name:      name,
	}, opts)
}
