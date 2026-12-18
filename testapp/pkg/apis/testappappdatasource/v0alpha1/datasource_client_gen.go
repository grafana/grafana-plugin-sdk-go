package v0alpha1

import (
	"context"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resourceclient"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type DataSourceClient struct {
	client *resourceclient.TypedClient[*DataSource, *DataSourceList]
}

func NewDataSourceClient(client resource.Client) *DataSourceClient {
	return &DataSourceClient{
		client: resourceclient.NewTypedClient[*DataSource, *DataSourceList](client, DataSourceKind()),
	}
}

func NewDataSourceClientFromRegistry(registry *resourceclient.ClientRegistry) (*DataSourceClient, error) {
	c, err := registry.ClientFor(DataSourceKind())
	if err != nil {
		return nil, err
	}
	return NewDataSourceClient(c), nil
}

func (c *DataSourceClient) Get(ctx context.Context, identifier resource.Identifier) (*DataSource, error) {
	return c.client.Get(ctx, identifier)
}

func (c *DataSourceClient) List(ctx context.Context, namespace string, opts resource.ListOptions) (*DataSourceList, error) {
	return c.client.List(ctx, namespace, opts)
}

func (c *DataSourceClient) ListAll(ctx context.Context, namespace string, opts resource.ListOptions) (*DataSourceList, error) {
	return c.client.ListAll(ctx, namespace, opts)
}

func (c *DataSourceClient) Create(ctx context.Context, obj *DataSource, opts resource.CreateOptions) (*DataSource, error) {
	return c.client.Create(ctx, obj, opts)
}

func (c *DataSourceClient) Update(ctx context.Context, obj *DataSource, opts resource.UpdateOptions) (*DataSource, error) {
	return c.client.Update(ctx, obj, opts)
}

func (c *DataSourceClient) Patch(ctx context.Context, identifier resource.Identifier, req resource.PatchRequest, opts resource.PatchOptions) (*DataSource, error) {
	return c.client.Patch(ctx, identifier, req, opts)
}

func (c *DataSourceClient) UpdateStatus(ctx context.Context, identifier resource.Identifier, newStatus DataSourceStatus, opts resource.UpdateOptions) (*DataSource, error) {
	return c.client.Update(ctx, &DataSource{
		TypeMeta: metav1.TypeMeta{
			Kind:       DataSourceKind().Kind(),
			APIVersion: DataSourceKind().GroupVersion().Identifier(),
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

func (c *DataSourceClient) Delete(ctx context.Context, identifier resource.Identifier, opts resource.DeleteOptions) error {
	return c.client.Delete(ctx, identifier, opts)
}
