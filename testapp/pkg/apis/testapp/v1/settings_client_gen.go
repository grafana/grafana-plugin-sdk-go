package v1

import (
	"context"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"net/http"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resourceclient"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type SettingsClient struct {
	client *resourceclient.TypedClient[*Settings, *SettingsList]
}

func NewSettingsClient(client resource.Client) *SettingsClient {
	return &SettingsClient{
		client: resourceclient.NewTypedClient[*Settings, *SettingsList](client, SettingsKind()),
	}
}

func NewSettingsClientFromRegistry(registry *resourceclient.ClientRegistry) (*SettingsClient, error) {
	c, err := registry.ClientFor(SettingsKind())
	if err != nil {
		return nil, err
	}
	return NewSettingsClient(c), nil
}

func (c *SettingsClient) Get(ctx context.Context, identifier resource.Identifier) (*Settings, error) {
	return c.client.Get(ctx, identifier)
}

func (c *SettingsClient) List(ctx context.Context, namespace string, opts resource.ListOptions) (*SettingsList, error) {
	return c.client.List(ctx, namespace, opts)
}

func (c *SettingsClient) ListAll(ctx context.Context, namespace string, opts resource.ListOptions) (*SettingsList, error) {
	return c.client.ListAll(ctx, namespace, opts)
}

func (c *SettingsClient) Create(ctx context.Context, obj *Settings, opts resource.CreateOptions) (*Settings, error) {
	return c.client.Create(ctx, obj, opts)
}

func (c *SettingsClient) Update(ctx context.Context, obj *Settings, opts resource.UpdateOptions) (*Settings, error) {
	return c.client.Update(ctx, obj, opts)
}

func (c *SettingsClient) Patch(ctx context.Context, identifier resource.Identifier, req resource.PatchRequest, opts resource.PatchOptions) (*Settings, error) {
	return c.client.Patch(ctx, identifier, req, opts)
}

func (c *SettingsClient) UpdateStatus(ctx context.Context, identifier resource.Identifier, newStatus SettingsStatus, opts resource.UpdateOptions) (*Settings, error) {
	return c.client.Update(ctx, &Settings{
		TypeMeta: metav1.TypeMeta{
			Kind:       SettingsKind().Kind(),
			APIVersion: SettingsKind().GroupVersion().Identifier(),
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

func (c *SettingsClient) Delete(ctx context.Context, identifier resource.Identifier, opts resource.DeleteOptions) error {
	return c.client.Delete(ctx, identifier, opts)
}

type ProxySettingsGetSomethingRequest struct {
	Headers http.Header
}

func (c *SettingsClient) ProxySettingsGetSomething(ctx context.Context, identifier resource.Identifier, request ProxySettingsGetSomethingRequest) (*ProxySettingsGetSomethingResponse, error) {
	resp, err := c.client.SubresourceRequest(ctx, identifier, resource.CustomRouteRequestOptions{
		Path:    "/proxy/something",
		Verb:    "GET",
		Headers: request.Headers,
	})
	if err != nil {
		return nil, err
	}
	cast := ProxySettingsGetSomethingResponse{}
	err = json.Unmarshal(resp, &cast, jsonv1.DefaultOptionsV1())
	if err != nil {
		return nil, fmt.Errorf("unable to unmarshal response bytes into ProxySettingsGetSomethingResponse: %w", err)
	}
	return &cast, nil
}

// GetSettingsResourceTestWithPathRequestPath holds the parameters in the path /resources/test/{path:*}.
type GetSettingsResourceTestWithPathRequestPath struct {
	Path string
}

type GetSettingsResourceTestWithPathRequest struct {
	Path    GetSettingsResourceTestWithPathRequestPath
	Headers http.Header
}

func (c *SettingsClient) GetSettingsResourceTestWithPath(ctx context.Context, identifier resource.Identifier, request GetSettingsResourceTestWithPathRequest) (*GetSettingsResourceTestWithPathResponse, error) {
	resp, err := c.client.SubresourceRequest(ctx, identifier, resource.CustomRouteRequestOptions{
		Path: "/resources/test/{path:*}",
		PathParams: map[string]string{
			"path": request.Path.Path,
		},
		Verb:    "GET",
		Headers: request.Headers,
	})
	if err != nil {
		return nil, err
	}
	cast := GetSettingsResourceTestWithPathResponse{}
	err = json.Unmarshal(resp, &cast, jsonv1.DefaultOptionsV1())
	if err != nil {
		return nil, fmt.Errorf("unable to unmarshal response bytes into GetSettingsResourceTestWithPathResponse: %w", err)
	}
	return &cast, nil
}

type GetSettingsResourceTestRequest struct {
	Headers http.Header
}

func (c *SettingsClient) GetSettingsResourceTest(ctx context.Context, identifier resource.Identifier, request GetSettingsResourceTestRequest) (*GetSettingsResourceTestResponse, error) {
	resp, err := c.client.SubresourceRequest(ctx, identifier, resource.CustomRouteRequestOptions{
		Path:    "/resources/test",
		Verb:    "GET",
		Headers: request.Headers,
	})
	if err != nil {
		return nil, err
	}
	cast := GetSettingsResourceTestResponse{}
	err = json.Unmarshal(resp, &cast, jsonv1.DefaultOptionsV1())
	if err != nil {
		return nil, fmt.Errorf("unable to unmarshal response bytes into GetSettingsResourceTestResponse: %w", err)
	}
	return &cast, nil
}
