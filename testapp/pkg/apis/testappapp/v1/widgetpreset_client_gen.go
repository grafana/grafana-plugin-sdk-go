package v1

import (
	"context"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resourceclient"
)

type WidgetPresetClient struct {
	client *resourceclient.TypedClient[*WidgetPreset, *WidgetPresetList]
}

func NewWidgetPresetClient(client resource.Client) *WidgetPresetClient {
	return &WidgetPresetClient{
		client: resourceclient.NewTypedClient[*WidgetPreset, *WidgetPresetList](client, WidgetPresetKind()),
	}
}

func NewWidgetPresetClientFromRegistry(registry *resourceclient.ClientRegistry) (*WidgetPresetClient, error) {
	c, err := registry.ClientFor(WidgetPresetKind())
	if err != nil {
		return nil, err
	}
	return NewWidgetPresetClient(c), nil
}

func (c *WidgetPresetClient) Get(ctx context.Context, identifier resource.Identifier) (*WidgetPreset, error) {
	return c.client.Get(ctx, identifier)
}

func (c *WidgetPresetClient) List(ctx context.Context, namespace string, opts resource.ListOptions) (*WidgetPresetList, error) {
	return c.client.List(ctx, namespace, opts)
}

func (c *WidgetPresetClient) ListAll(ctx context.Context, namespace string, opts resource.ListOptions) (*WidgetPresetList, error) {
	return c.client.ListAll(ctx, namespace, opts)
}

func (c *WidgetPresetClient) Create(ctx context.Context, obj *WidgetPreset, opts resource.CreateOptions) (*WidgetPreset, error) {
	return c.client.Create(ctx, obj, opts)
}

func (c *WidgetPresetClient) Update(ctx context.Context, obj *WidgetPreset, opts resource.UpdateOptions) (*WidgetPreset, error) {
	return c.client.Update(ctx, obj, opts)
}

func (c *WidgetPresetClient) Patch(ctx context.Context, identifier resource.Identifier, req resource.PatchRequest, opts resource.PatchOptions) (*WidgetPreset, error) {
	return c.client.Patch(ctx, identifier, req, opts)
}

func (c *WidgetPresetClient) Delete(ctx context.Context, identifier resource.Identifier, opts resource.DeleteOptions) error {
	return c.client.Delete(ctx, identifier, opts)
}
