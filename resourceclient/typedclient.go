package resourceclient

import (
	"context"
	"fmt"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"

	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime"
)

// TypedClient is a wrapper around a resource.Client that works with a specific Object type.
// It is used to provide type safety and convenience methods for working with a specific object type.
// It automatically sets the GroupVersionKind on the provided object type when creating or updating resources,
// which means that the caller doesn't need to ensure that they are set in advance.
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

// List returns the list of objects of the provided type.
func (c *TypedClient[T, L]) List(ctx context.Context, namespace string, opts resource.ListOptions) (L, error) {
	var res L

	v, err := c.cli.List(ctx, namespace, opts)
	if err != nil {
		return res, err
	}

	res, ok := v.(L)
	if !ok {
		return res, fmt.Errorf("expected %T, got %T", res, v)
	}

	return res, nil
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
	var res T

	v, err := c.cli.Get(ctx, id)
	if err != nil {
		return res, err
	}

	res, ok := v.(T)
	if !ok {
		return res, fmt.Errorf("expected %T, got %T", res, v)
	}

	return res, nil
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

	v, err := c.cli.Create(ctx, id, obj, opts)
	if err != nil {
		return res, err
	}

	res, ok := v.(T)
	if !ok {
		return res, fmt.Errorf("expected %T, got %T", res, v)
	}

	return res, nil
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

	v, err := c.cli.Update(ctx, id, obj, opts)
	if err != nil {
		return res, err
	}

	res, ok := v.(T)
	if !ok {
		return res, fmt.Errorf("expected %T, got %T", res, v)
	}

	return res, nil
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
	var res T

	v, err := c.cli.Patch(ctx, id, req, opts)
	if err != nil {
		return res, err
	}

	res, ok := v.(T)
	if !ok {
		return res, fmt.Errorf("expected %T, got %T", res, v)
	}

	return res, nil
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
