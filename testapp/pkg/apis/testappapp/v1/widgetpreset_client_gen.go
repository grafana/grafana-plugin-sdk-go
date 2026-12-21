package v1

import (
	"context"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resourceclient"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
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

func (c *WidgetPresetClient) UpdateStatus(ctx context.Context, identifier resource.Identifier, newStatus WidgetPresetStatus, opts resource.UpdateOptions) (*WidgetPreset, error) {
	return c.client.Update(ctx, &WidgetPreset{
		TypeMeta: metav1.TypeMeta{
			Kind:       WidgetPresetKind().Kind(),
			APIVersion: WidgetPresetKind().GroupVersion().Identifier(),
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

func (c *WidgetPresetClient) Delete(ctx context.Context, identifier resource.Identifier, opts resource.DeleteOptions) error {
	return c.client.Delete(ctx, identifier, opts)
}
