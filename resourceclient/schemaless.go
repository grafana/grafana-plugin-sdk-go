package resourceclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"k8s.io/apimachinery/pkg/runtime"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

var (
	_ resource.SchemalessClient = &SchemalessClient{}
)

// SchemalessClient implements resource.SchemalessClient and works with any kind on an API server that
// serves Kubernetes-shaped APIs, without being tied to a particular Schema (or GroupVersion).
// It sends plain HTTP requests through an APIClient.
type SchemalessClient struct {
	api          APIClient
	clientConfig ClientConfig

	metrics clientMetrics
}

// NewSchemalessClient creates a new SchemalessClient which sends its requests with api.
func NewSchemalessClient(api APIClient, clientConfig ClientConfig) *SchemalessClient {
	return &SchemalessClient{
		api:          api,
		clientConfig: clientConfig,
		metrics:      newClientMetrics(clientConfig),
	}
}

// Get gets a resource from the API server with the Kind and GroupVersion determined from the FullIdentifier,
// using the namespace and name in FullIdentifier. If identifier.Resource is present, it will use it,
// otherwise, LOWER(identifier.Kind) + s is used for the resource.
// The returned resource is marshaled into `into`.
func (s *SchemalessClient) Get(ctx context.Context, identifier resource.FullIdentifier, into runtime.Object) error {
	if into == nil {
		return errors.New("into cannot be nil")
	}
	client, err := s.getClient(identifier)
	if err != nil {
		return err
	}
	return client.get(ctx, resource.Identifier{
		Namespace: identifier.Namespace,
		Name:      identifier.Name,
	}, s.getResource(identifier), into)
}

// Create creates a new resource, and marshals the storage response (the created object) into the `into` field.
func (s *SchemalessClient) Create(
	ctx context.Context, id resource.FullIdentifier, obj runtime.Object, opt resource.CreateOptions, out runtime.Object,
) error {
	if obj == nil {
		return errors.New("obj cannot be nil")
	}
	if out == nil {
		return errors.New("into cannot be nil")
	}
	client, err := s.getClient(id)
	if err != nil {
		return err
	}

	if _, err := setIdentity(obj, id); err != nil {
		return err
	}

	return client.create(ctx, s.getResource(id), obj, out, opt)
}

// Update updates an existing resource, and marshals the updated version into the `into` field.
// It checks resourceVersion as Client.UpdateInto does.
func (s *SchemalessClient) Update(ctx context.Context, identifier resource.FullIdentifier, obj runtime.Object,
	options resource.UpdateOptions, into runtime.Object) error {
	if obj == nil {
		return errors.New("obj cannot be nil")
	}
	if into == nil {
		return errors.New("into cannot be nil")
	}
	client, err := s.getClient(identifier)
	if err != nil {
		return err
	}

	m, err := setIdentity(obj, identifier)
	if err != nil {
		return err
	}
	if options.ResourceVersion != "" {
		m.SetResourceVersion(options.ResourceVersion)
	} else if m.GetResourceVersion() == "" {
		existingMd, err := client.getMetadata(ctx, resource.Identifier{
			Namespace: identifier.Namespace,
			Name:      identifier.Name,
		}, s.getResource(identifier))
		if err != nil {
			return err
		}
		m.SetResourceVersion(existingMd.GetResourceVersion())
	}

	if options.Subresource != "" {
		return client.updateSubresource(ctx, s.getResource(identifier), options.Subresource, obj, into, options)
	}
	return client.update(ctx, s.getResource(identifier), obj, into, options)
}

// Patch performs a JSON Patch on the provided resource, and marshals the updated version into the `into` field
func (s *SchemalessClient) Patch(ctx context.Context, identifier resource.FullIdentifier, patch resource.PatchRequest,
	options resource.PatchOptions, into runtime.Object) error {
	client, err := s.getClient(identifier)
	if err != nil {
		return err
	}

	return client.patch(ctx, resource.Identifier{
		Namespace: identifier.Namespace,
		Name:      identifier.Name,
	}, s.getResource(identifier), patch, into, options)
}

// Delete deletes a resource identified by identifier
func (s *SchemalessClient) Delete(ctx context.Context, identifier resource.FullIdentifier, options resource.DeleteOptions) error {
	client, err := s.getClient(identifier)
	if err != nil {
		return err
	}

	return client.delete(ctx, resource.Identifier{
		Namespace: identifier.Namespace,
		Name:      identifier.Name,
	}, s.getResource(identifier), options)
}

// List lists all resources that satisfy identifier, ignoring `Name`. The response is marshaled into `into`
func (s *SchemalessClient) List(ctx context.Context, identifier resource.FullIdentifier,
	options resource.ListOptions, into resource.ListObject, exampleListItem runtime.Object) error {
	if into == nil {
		return errors.New("into cannot be nil")
	}
	client, err := s.getClient(identifier)
	if err != nil {
		return err
	}

	return client.list(ctx, identifier.Namespace, s.getResource(identifier), into, options,
		func(raw []byte) (runtime.Object, error) {
			into := exampleListItem.DeepCopyObject()
			err := resource.ReadJSON(bytes.NewReader(raw), into)
			return into, err
		})
}

func (s *SchemalessClient) getClient(identifier resource.FullIdentifier) (*groupVersionClient, error) {
	if s.api == nil {
		return nil, errNoAPIClient
	}
	return s.metrics.client(s.api, identifier.Group, identifier.Version, s.clientConfig), nil
}

//nolint:revive
func (s *SchemalessClient) getResource(identifier resource.FullIdentifier) string {
	if identifier.Resource != "" {
		return identifier.Resource
	}
	return fmt.Sprintf("%ss", strings.ToLower(identifier.Kind))
}
