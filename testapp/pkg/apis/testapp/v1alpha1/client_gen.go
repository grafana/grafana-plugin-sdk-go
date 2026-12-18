package v1alpha1

import (
	"bytes"
	"context"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resourceclient"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

type CustomRouteClient struct {
	resource.CustomRouteClient
}

func NewCustomRouteClient(client resource.CustomRouteClient) *CustomRouteClient {
	return &CustomRouteClient{client}
}

func NewCustomRouteClientFromRegistry(registry *resourceclient.ClientRegistry, defaultNamespace string) (*CustomRouteClient, error) {
	client, err := registry.GetCustomRouteClient(schema.GroupVersion{
		Group:   "testapp.ext.grafana.app",
		Version: "v1alpha1",
	}, defaultNamespace)
	if err != nil {
		return nil, err
	}
	return NewCustomRouteClient(client), nil
}

type GetHelloRequest struct {
	Params  GetHelloRequestParams
	Headers http.Header
}

func (c *CustomRouteClient) GetHello(ctx context.Context, namespace string, request GetHelloRequest) (*GetHelloResponse, error) {
	params, err := resourceclient.QueryValues(request.Params)
	if err != nil {
		return nil, err
	}
	resp, err := c.NamespacedRequest(ctx, namespace, resource.CustomRouteRequestOptions{
		Path:    "/hello",
		Verb:    "GET",
		Query:   params,
		Headers: request.Headers,
	})
	if err != nil {
		return nil, err
	}
	cast := GetHelloResponse{}
	err = json.Unmarshal(resp, &cast, jsonv1.DefaultOptionsV1())
	if err != nil {
		return nil, fmt.Errorf("unable to unmarshal response bytes into GetHelloResponse: %w", err)
	}
	return &cast, nil
}

type EchoRequest struct {
	Body    EchoRequestBody
	Headers http.Header
}

func (c *CustomRouteClient) Echo(ctx context.Context, request EchoRequest) (*EchoResponse, error) {
	body, err := json.Marshal(request.Body, jsonv1.DefaultOptionsV1())
	if err != nil {
		return nil, fmt.Errorf("unable to marshal body to JSON: %w", err)
	}
	resp, err := c.ClusteredRequest(ctx, resource.CustomRouteRequestOptions{
		Path:    "/echo",
		Verb:    "POST",
		Body:    io.NopCloser(bytes.NewReader(body)),
		Headers: request.Headers,
	})
	if err != nil {
		return nil, err
	}
	cast := EchoResponse{}
	err = json.Unmarshal(resp, &cast, jsonv1.DefaultOptionsV1())
	if err != nil {
		return nil, fmt.Errorf("unable to unmarshal response bytes into EchoResponse: %w", err)
	}
	return &cast, nil
}
