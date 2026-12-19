package v1alpha1

import (
	"context"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resourceclient"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type GroupDefinitionClient struct {
	client *resourceclient.TypedClient[*GroupDefinition, *GroupDefinitionList]
}

func NewGroupDefinitionClient(client resource.Client) *GroupDefinitionClient {
	return &GroupDefinitionClient{
		client: resourceclient.NewTypedClient[*GroupDefinition, *GroupDefinitionList](client, Kind()),
	}
}

func NewGroupDefinitionClientFromRegistry(registry *resourceclient.ClientRegistry) (*GroupDefinitionClient, error) {
	c, err := registry.ClientFor(Kind())
	if err != nil {
		return nil, err
	}
	return NewGroupDefinitionClient(c), nil
}

func (c *GroupDefinitionClient) Get(ctx context.Context, identifier resource.Identifier) (*GroupDefinition, error) {
	return c.client.Get(ctx, identifier)
}

func (c *GroupDefinitionClient) List(ctx context.Context, namespace string, opts resource.ListOptions) (*GroupDefinitionList, error) {
	return c.client.List(ctx, namespace, opts)
}

func (c *GroupDefinitionClient) ListAll(ctx context.Context, namespace string, opts resource.ListOptions) (*GroupDefinitionList, error) {
	return c.client.ListAll(ctx, namespace, opts)
}

func (c *GroupDefinitionClient) Create(ctx context.Context, obj *GroupDefinition, opts resource.CreateOptions) (*GroupDefinition, error) {
	return c.client.Create(ctx, obj, opts)
}

func (c *GroupDefinitionClient) Update(ctx context.Context, obj *GroupDefinition, opts resource.UpdateOptions) (*GroupDefinition, error) {
	return c.client.Update(ctx, obj, opts)
}

func (c *GroupDefinitionClient) Patch(ctx context.Context, identifier resource.Identifier, req resource.PatchRequest, opts resource.PatchOptions) (*GroupDefinition, error) {
	return c.client.Patch(ctx, identifier, req, opts)
}

func (c *GroupDefinitionClient) UpdateStatus(ctx context.Context, identifier resource.Identifier, newStatus Status, opts resource.UpdateOptions) (*GroupDefinition, error) {
	return c.client.Update(ctx, &GroupDefinition{
		TypeMeta: metav1.TypeMeta{
			Kind:       Kind().Kind(),
			APIVersion: Kind().GroupVersion().Identifier(),
		},
		ObjectMeta: metav1.ObjectMeta{
			ResourceVersion: opts.ResourceVersion,
			Namespace:       identifier.Namespace,
			Name:            identifier.Name,
		},
		Status: newStatus,
	}, resource.UpdateOptions{
		Subresource:     "status",
		ResourceVersion: opts.ResourceVersion,
		DryRun:          opts.DryRun,
	})
}

func (c *GroupDefinitionClient) Delete(ctx context.Context, identifier resource.Identifier, opts resource.DeleteOptions) error {
	return c.client.Delete(ctx, identifier, opts)
}
