package v1

import (
	"context"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"net/http"

	"github.com/grafana/grafana-plugin-sdk-go/v3/apiclient"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type WidgetClient struct {
	client *apiclient.TypedClient[*Widget, *WidgetList]
}

func NewWidgetClient(client resource.Client) *WidgetClient {
	return &WidgetClient{
		client: apiclient.NewTypedClient[*Widget, *WidgetList](client, WidgetKind()),
	}
}

func NewWidgetClientFromRegistry(registry *apiclient.ClientRegistry) (*WidgetClient, error) {
	c, err := registry.ClientFor(WidgetKind())
	if err != nil {
		return nil, err
	}
	return NewWidgetClient(c), nil
}

func (c *WidgetClient) Get(ctx context.Context, identifier resource.Identifier) (*Widget, error) {
	return c.client.Get(ctx, identifier)
}

func (c *WidgetClient) List(ctx context.Context, namespace string, opts resource.ListOptions) (*WidgetList, error) {
	return c.client.List(ctx, namespace, opts)
}

func (c *WidgetClient) ListAll(ctx context.Context, namespace string, opts resource.ListOptions) (*WidgetList, error) {
	resp, err := c.client.List(ctx, namespace, resource.ListOptions{
		ResourceVersion: opts.ResourceVersion,
		Limit:           opts.Limit,
		LabelFilters:    opts.LabelFilters,
		FieldSelectors:  opts.FieldSelectors,
	})
	if err != nil {
		return nil, err
	}
	for resp.GetContinue() != "" {
		page, err := c.client.List(ctx, namespace, resource.ListOptions{
			Continue:        resp.GetContinue(),
			ResourceVersion: opts.ResourceVersion,
			Limit:           opts.Limit,
			LabelFilters:    opts.LabelFilters,
			FieldSelectors:  opts.FieldSelectors,
		})
		if err != nil {
			return nil, err
		}
		resp.SetContinue(page.GetContinue())
		resp.SetResourceVersion(page.GetResourceVersion())
		resp.SetItems(append(resp.GetItems(), page.GetItems()...))
	}
	return resp, nil
}

func (c *WidgetClient) Create(ctx context.Context, obj *Widget, opts resource.CreateOptions) (*Widget, error) {
	// Make sure apiVersion and kind are set
	obj.APIVersion = GroupVersion.Identifier()
	obj.Kind = WidgetKind().Kind()
	return c.client.Create(ctx, obj, opts)
}

func (c *WidgetClient) Update(ctx context.Context, obj *Widget, opts resource.UpdateOptions) (*Widget, error) {
	return c.client.Update(ctx, obj, opts)
}

func (c *WidgetClient) Patch(ctx context.Context, identifier resource.Identifier, req resource.PatchRequest, opts resource.PatchOptions) (*Widget, error) {
	return c.client.Patch(ctx, identifier, req, opts)
}

func (c *WidgetClient) UpdateStatus(ctx context.Context, identifier resource.Identifier, newStatus WidgetStatus, opts resource.UpdateOptions) (*Widget, error) {
	return c.client.Update(ctx, &Widget{
		TypeMeta: metav1.TypeMeta{
			Kind:       WidgetKind().Kind(),
			APIVersion: GroupVersion.Identifier(),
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
	})
}

func (c *WidgetClient) Delete(ctx context.Context, identifier resource.Identifier, opts resource.DeleteOptions) error {
	return c.client.Delete(ctx, identifier, opts)
}

type DescribeWidgetRequest struct {
	Headers http.Header
}

func (c *WidgetClient) DescribeWidget(ctx context.Context, identifier resource.Identifier, request DescribeWidgetRequest) (*DescribeWidgetResponse, error) {
	resp, err := c.client.SubresourceRequest(ctx, identifier, resource.CustomRouteRequestOptions{
		Path:    "/describe",
		Verb:    "GET",
		Headers: request.Headers,
	})
	if err != nil {
		return nil, err
	}
	cast := DescribeWidgetResponse{}
	err = json.Unmarshal(resp, &cast, jsonv1.DefaultOptionsV1())
	if err != nil {
		return nil, fmt.Errorf("unable to unmarshal response bytes into DescribeWidgetResponse: %w", err)
	}
	return &cast, nil
}
