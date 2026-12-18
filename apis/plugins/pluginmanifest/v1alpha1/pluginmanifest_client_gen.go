package v1alpha1

import (
	"context"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resourceclient"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type PluginManifestClient struct {
	client *resourceclient.TypedClient[*PluginManifest, *PluginManifestList]
}

func NewPluginManifestClient(client resource.Client) *PluginManifestClient {
	return &PluginManifestClient{
		client: resourceclient.NewTypedClient[*PluginManifest, *PluginManifestList](client, PluginManifestKind()),
	}
}

func NewPluginManifestClientFromRegistry(registry *resourceclient.ClientRegistry) (*PluginManifestClient, error) {
	c, err := registry.ClientFor(PluginManifestKind())
	if err != nil {
		return nil, err
	}
	return NewPluginManifestClient(c), nil
}

func (c *PluginManifestClient) Get(ctx context.Context, identifier resource.Identifier) (*PluginManifest, error) {
	return c.client.Get(ctx, identifier)
}

func (c *PluginManifestClient) List(ctx context.Context, namespace string, opts resource.ListOptions) (*PluginManifestList, error) {
	return c.client.List(ctx, namespace, opts)
}

func (c *PluginManifestClient) ListAll(ctx context.Context, namespace string, opts resource.ListOptions) (*PluginManifestList, error) {
	return c.client.ListAll(ctx, namespace, opts)
}

func (c *PluginManifestClient) Create(ctx context.Context, obj *PluginManifest, opts resource.CreateOptions) (*PluginManifest, error) {
	return c.client.Create(ctx, obj, opts)
}

func (c *PluginManifestClient) Update(ctx context.Context, obj *PluginManifest, opts resource.UpdateOptions) (*PluginManifest, error) {
	return c.client.Update(ctx, obj, opts)
}

func (c *PluginManifestClient) Patch(ctx context.Context, identifier resource.Identifier, req resource.PatchRequest, opts resource.PatchOptions) (*PluginManifest, error) {
	return c.client.Patch(ctx, identifier, req, opts)
}

func (c *PluginManifestClient) UpdateStatus(ctx context.Context, identifier resource.Identifier, newStatus PluginManifestStatus, opts resource.UpdateOptions) (*PluginManifest, error) {
	return c.client.Update(ctx, &PluginManifest{
		TypeMeta: metav1.TypeMeta{
			Kind:       PluginManifestKind().Kind(),
			APIVersion: PluginManifestKind().GroupVersion().Identifier(),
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

func (c *PluginManifestClient) Delete(ctx context.Context, identifier resource.Identifier, opts resource.DeleteOptions) error {
	return c.client.Delete(ctx, identifier, opts)
}
