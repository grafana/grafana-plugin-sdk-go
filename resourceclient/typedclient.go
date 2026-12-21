package resourceclient

import (
	"context"
	"fmt"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"

	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime"
)

// TypedClient provides typed resource operations for one kind. Generated
// clients embed it and add the kind's subresources and custom routes.
type TypedClient[T runtime.Object, L resource.ListObject] struct {
	cli  resource.Client
	kind resource.Kind
}

// NewTypedClient creates a new TypedClient.
// It requires the caller to provide the kind, because it's possible that empty objects of the provided type
// will not have their kind set.
func NewTypedClient[T runtime.Object, L resource.ListObject](cli resource.Client, kind resource.Kind) *TypedClient[T, L] {
	return &TypedClient[T, L]{
		cli:  cli,
		kind: kind,
	}
}

func typedResult[T runtime.Object](obj runtime.Object, err error) (T, error) {
	var zero T
	if err != nil {
		return zero, err
	}
	result, ok := obj.(T)
	if !ok {
		return zero, fmt.Errorf("expected %T, got %T", zero, obj)
	}
	return result, nil
}

// List returns the list of objects of the provided type.
func (c *TypedClient[T, L]) List(ctx context.Context, namespace string, opts resource.ListOptions) (L, error) {
	return typedResult[L](c.cli.List(ctx, namespace, opts))
}

// ListAll collects every page, starting at opts.Continue when supplied. It
// preserves filters and limits and returns no partial result on failure.
func (c *TypedClient[T, L]) ListAll(ctx context.Context, namespace string, opts resource.ListOptions) (L, error) {
	var zero L
	result, err := c.List(ctx, namespace, opts)
	if err != nil {
		return zero, err
	}
	seen := map[string]bool{opts.Continue: true}
	for result.GetContinue() != "" {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		opts.Continue = result.GetContinue()
		if seen[opts.Continue] {
			return zero, fmt.Errorf("list returned repeated continuation token %q", opts.Continue)
		}
		seen[opts.Continue] = true
		page, err := c.List(ctx, namespace, opts)
		if err != nil {
			return zero, err
		}
		result.SetItems(append(result.GetItems(), page.GetItems()...))
		result.SetContinue(page.GetContinue())
		result.SetResourceVersion(page.GetResourceVersion())
		result.SetRemainingItemCount(page.GetRemainingItemCount())
	}
	return result, nil
}

// Get returns an object of the provided type.
func (c *TypedClient[T, L]) Get(ctx context.Context, id resource.Identifier) (T, error) {
	return typedResult[T](c.cli.Get(ctx, id))
}

// Create creates the provided object.
// It automatically sets the GroupVersionKind on the provided object type when creating resources,
// so the caller doesn't need to ensure that they are set in advance.
func (c *TypedClient[T, L]) Create(ctx context.Context, obj T, opts resource.CreateOptions) (T, error) {
	var res T
	id, err := c.prepare(obj)
	if err != nil {
		return res, err
	}

	return typedResult[T](c.cli.Create(ctx, id, obj, opts))
}

// Update updates the provided object.
// It automatically sets the GroupVersionKind on the provided object type when updating resources,
// so the caller doesn't need to ensure that they are set in advance.
func (c *TypedClient[T, L]) Update(ctx context.Context, obj T, opts resource.UpdateOptions) (T, error) {
	var res T
	id, err := c.prepare(obj)
	if err != nil {
		return res, err
	}

	return typedResult[T](c.cli.Update(ctx, id, obj, opts))
}

// prepare sets the kind's GroupVersionKind on obj and returns its resource.Identifier.
func (c *TypedClient[T, L]) prepare(obj T) (resource.Identifier, error) {
	m, err := meta.Accessor(obj)
	if err != nil {
		return resource.Identifier{}, err
	}
	obj.GetObjectKind().SetGroupVersionKind(c.kind.GroupVersionKind())
	return resource.IdentifierOf(m), nil
}

// Patch patches the provided object.
func (c *TypedClient[T, L]) Patch(ctx context.Context, id resource.Identifier, req resource.PatchRequest, opts resource.PatchOptions) (T, error) {
	return typedResult[T](c.cli.Patch(ctx, id, req, opts))
}

// Delete deletes the provided object.
func (c *TypedClient[T, L]) Delete(ctx context.Context, id resource.Identifier, opts resource.DeleteOptions) error {
	return c.cli.Delete(ctx, id, opts)
}

// SubresourceRequest makes a request to a resource's subresource path using the provided verb.
// It returns the raw bytes of the response, or an error if the request returns an error.
func (c *TypedClient[T, L]) SubresourceRequest(ctx context.Context, id resource.Identifier, opts resource.CustomRouteRequestOptions) ([]byte, error) {
	return c.cli.SubresourceRequest(ctx, id, opts)
}
