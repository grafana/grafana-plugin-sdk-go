package v1alpha1

import (
	"context"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resourceclient"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type APIDefinitionClient struct {
	client *resourceclient.TypedClient[*APIDefinition, *APIDefinitionList]
}

func NewAPIDefinitionClient(client resource.Client) *APIDefinitionClient {
	return &APIDefinitionClient{
		client: resourceclient.NewTypedClient[*APIDefinition, *APIDefinitionList](client, APIDefinitionKind()),
	}
}

func NewAPIDefinitionClientFromRegistry(registry *resourceclient.ClientRegistry) (*APIDefinitionClient, error) {
	c, err := registry.ClientFor(APIDefinitionKind())
	if err != nil {
		return nil, err
	}
	return NewAPIDefinitionClient(c), nil
}

func (c *APIDefinitionClient) Get(ctx context.Context, identifier resource.Identifier) (*APIDefinition, error) {
	return c.client.Get(ctx, identifier)
}

func (c *APIDefinitionClient) List(ctx context.Context, namespace string, opts resource.ListOptions) (*APIDefinitionList, error) {
	return c.client.List(ctx, namespace, opts)
}

func (c *APIDefinitionClient) ListAll(ctx context.Context, namespace string, opts resource.ListOptions) (*APIDefinitionList, error) {
	return c.client.ListAll(ctx, namespace, opts)
}

func (c *APIDefinitionClient) Create(ctx context.Context, obj *APIDefinition, opts resource.CreateOptions) (*APIDefinition, error) {
	return c.client.Create(ctx, obj, opts)
}

func (c *APIDefinitionClient) Update(ctx context.Context, obj *APIDefinition, opts resource.UpdateOptions) (*APIDefinition, error) {
	return c.client.Update(ctx, obj, opts)
}

func (c *APIDefinitionClient) Patch(ctx context.Context, identifier resource.Identifier, req resource.PatchRequest, opts resource.PatchOptions) (*APIDefinition, error) {
	return c.client.Patch(ctx, identifier, req, opts)
}

func (c *APIDefinitionClient) UpdateStatus(ctx context.Context, identifier resource.Identifier, newStatus APIDefinitionStatus, opts resource.UpdateOptions) (*APIDefinition, error) {
	return c.client.Update(ctx, &APIDefinition{
		TypeMeta: metav1.TypeMeta{
			Kind:       APIDefinitionKind().Kind(),
			APIVersion: APIDefinitionKind().GroupVersion().Identifier(),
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

func (c *APIDefinitionClient) Delete(ctx context.Context, identifier resource.Identifier, opts resource.DeleteOptions) error {
	return c.client.Delete(ctx, identifier, opts)
}
