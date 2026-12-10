package apiclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

var (
	_ resource.SchemalessClient = &SchemalessClient{}
)

// SchemalessClient implements resource.SchemalessClient and works with any kind on an API server that
// serves Kubernetes-style APIs, without being tied to a particular Schema (or GroupVersion).
// It sends plain HTTP requests through an APIClient.
type SchemalessClient struct {
	api          APIClient
	clientConfig ClientConfig

	// codec is used for encoding/decoding JSON bytes into objects
	codec resource.Codec

	metrics clientMetrics
}

// NewSchemalessClient creates a new SchemalessClient which sends its requests with api.
func NewSchemalessClient(api APIClient, clientConfig ClientConfig) *SchemalessClient {
	return NewSchemalessClientWithCodec(api, clientConfig, resource.NewJSONCodec())
}

// NewSchemalessClientWithCodec creates a new SchemalessClient which sends its requests with api,
// and reads and writes objects with jsonCodec.
func NewSchemalessClientWithCodec(api APIClient, clientConfig ClientConfig, jsonCodec resource.Codec) *SchemalessClient {
	return &SchemalessClient{
		api:          api,
		clientConfig: clientConfig,
		codec:        jsonCodec,
		metrics:      newClientMetrics(clientConfig),
	}
}

// Get gets a resource from kubernetes with the Kind and GroupVersion determined from the FullIdentifier,
// using the namespace and name in FullIdentifier. If identifier.Plural is present, it will use that,
// otherwise, LOWER(identifier.Kind) + s is used for the resource.
// The returned resource is marshaled into `into`.
func (s *SchemalessClient) Get(ctx context.Context, identifier resource.FullIdentifier, into resource.Object) error {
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
	}, s.getPlural(identifier), into, s.codec)
}

// Create creates a new resource, and marshals the storage response (the created object) into the `into` field.
func (s *SchemalessClient) Create(
	ctx context.Context, id resource.FullIdentifier, obj resource.Object, opt resource.CreateOptions, out resource.Object,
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

	obj.SetStaticMetadata(resource.StaticMetadata{
		Namespace: id.Namespace,
		Name:      id.Name,
		Group:     id.Group,
		Version:   id.Version,
		Kind:      id.Kind,
	})

	return client.create(ctx, s.getPlural(id), obj, out, opt, s.codec)
}

// Update updates an existing resource, and marshals the updated version into the `into` field
func (s *SchemalessClient) Update(ctx context.Context, identifier resource.FullIdentifier, obj resource.Object,
	options resource.UpdateOptions, into resource.Object) error {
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

	obj.SetStaticMetadata(resource.StaticMetadata{
		Namespace: identifier.Namespace,
		Name:      identifier.Name,
		Group:     identifier.Group,
		Version:   identifier.Version,
		Kind:      identifier.Kind,
	})
	if options.ResourceVersion == "" {
		existingMd, err := client.getMetadata(ctx, resource.Identifier{
			Namespace: identifier.Namespace,
			Name:      identifier.Name,
		}, s.getPlural(identifier))
		if err != nil {
			return err
		}

		obj.SetResourceVersion(existingMd.GetResourceVersion())
	} else {
		obj.SetResourceVersion(options.ResourceVersion)
	}

	if options.Subresource != "" {
		return client.updateSubresource(ctx, s.getPlural(identifier), options.Subresource, obj, into, options, s.codec)
	}
	return client.update(ctx, s.getPlural(identifier), obj, into, options, s.codec)
}

// Patch performs a JSON Patch on the provided resource, and marshals the updated version into the `into` field
func (s *SchemalessClient) Patch(ctx context.Context, identifier resource.FullIdentifier, patch resource.PatchRequest,
	options resource.PatchOptions, into resource.Object) error {
	client, err := s.getClient(identifier)
	if err != nil {
		return err
	}

	return client.patch(ctx, resource.Identifier{
		Namespace: identifier.Namespace,
		Name:      identifier.Name,
	}, s.getPlural(identifier), patch, into, options, s.codec)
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
	}, s.getPlural(identifier), options)
}

// List lists all resources that satisfy identifier, ignoring `Name`. The response is marshaled into `into`
func (s *SchemalessClient) List(ctx context.Context, identifier resource.FullIdentifier,
	options resource.ListOptions, into resource.ListObject, exampleListItem resource.Object) error {
	if into == nil {
		return errors.New("into cannot be nil")
	}
	client, err := s.getClient(identifier)
	if err != nil {
		return err
	}

	return client.list(ctx, identifier.Namespace, s.getPlural(identifier), into, options,
		func(raw []byte) (resource.Object, error) {
			into := exampleListItem.Copy()
			err := s.codec.Read(bytes.NewReader(raw), into)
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
func (s *SchemalessClient) getPlural(identifier resource.FullIdentifier) string {
	if identifier.Plural != "" {
		return identifier.Plural
	}
	return fmt.Sprintf("%ss", strings.ToLower(identifier.Kind))
}
