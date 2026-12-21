package resourceclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/v3/metrics"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

var _ resource.Client = &Client{}

// Client is an implementation of resource.Client for an API server that serves Kubernetes-shaped APIs,
// such as Grafana's /apis. It sends plain HTTP requests through an APIClient.
// A Client is specific to one kind.
// Create Clients with ClientRegistry.ClientFor or NewClient.
type Client struct {
	client *groupVersionClient
	kind   resource.Kind
}

// ClientConfig is the configuration object for creating Clients.
type ClientConfig struct {
	// MetricsConfig configures the request metrics of the clients, which are registered with
	// prometheus.DefaultRegisterer.
	MetricsConfig metrics.Config
}

// DefaultClientConfig returns a ClientConfig using defaults that assume you have used the SDK codegen tooling
func DefaultClientConfig() ClientConfig {
	return ClientConfig{
		MetricsConfig: metrics.DefaultConfig(""),
	}
}

// NewClient returns a Client for kind, which sends its requests with api.
func NewClient(api APIClient, kind resource.Kind, config ClientConfig) (*Client, error) {
	return newClient(api, kind, config, nil)
}

func newClient(api APIClient, kind resource.Kind, config ClientConfig, metrics *clientMetrics) (*Client, error) {
	if api == nil {
		return nil, errNoAPIClient
	}
	if kind.Version == "" || kind.Kind == "" || kind.Resource == "" {
		return nil, errors.New("resource client requires an explicit version, kind and resource")
	}
	if kind.NewObject == nil || kind.NewList == nil {
		return nil, fmt.Errorf("kind %q requires NewObject and NewList", kind.Kind)
	}
	if metrics == nil {
		shared := newClientMetrics(config)
		metrics = &shared
	}
	return &Client{
		client: metrics.client(api, kind.Group, kind.Version, config),
		kind:   kind,
	}, nil
}

// List lists resources in namespace. Use resource.NamespaceAll for cluster-scoped kinds.
func (c *Client) List(ctx context.Context, namespace string, options resource.ListOptions) (resource.ListObject, error) {
	if c.kind.ClusterScoped && namespace != resource.NamespaceAll {
		return nil, fmt.Errorf("cannot list cluster-scoped %s in namespace %q, must be NamespaceAll (%q)",
			c.kind.Kind, namespace, resource.NamespaceAll)
	}
	list := c.kind.NewList()
	err := c.client.list(ctx, namespace, c.kind.Resource, list, options,
		func(raw []byte) (runtime.Object, error) {
			obj := c.kind.NewObject()
			err := resource.ReadJSON(bytes.NewReader(raw), obj)
			return obj, err
		})
	if err != nil {
		return nil, err
	}
	return list, nil
}

// Get retrieves a resource by namespace and name.
func (c *Client) Get(ctx context.Context, id resource.Identifier) (runtime.Object, error) {
	if err := c.checkScope(id.Namespace); err != nil {
		return nil, err
	}
	obj := c.kind.NewObject()
	if err := c.client.get(ctx, id, c.kind.Resource, obj); err != nil {
		return nil, err
	}
	return obj, nil
}

// Create creates a resource and returns the server response.
func (c *Client) Create(
	ctx context.Context, id resource.Identifier, obj runtime.Object, opts resource.CreateOptions,
) (runtime.Object, error) {
	if obj == nil {
		return nil, errors.New("obj cannot be nil")
	}
	if err := c.checkScope(id.Namespace); err != nil {
		return nil, err
	}
	if _, err := setIdentity(obj, c.fullIdentifier(id)); err != nil {
		return nil, err
	}

	into := c.kind.NewObject()
	err := c.client.create(ctx, c.kind.Resource, obj, into, opts)
	if err != nil {
		return nil, err
	}
	return into, nil
}

// Update returns the updated resource from the server. It checks options.ResourceVersion,
// then the object's resourceVersion. If both are empty, it fetches the current version first.
func (c *Client) Update(ctx context.Context, identifier resource.Identifier, obj runtime.Object,
	options resource.UpdateOptions,
) (runtime.Object, error) {
	if obj == nil {
		return nil, errors.New("obj cannot be nil")
	}
	if err := c.checkScope(identifier.Namespace); err != nil {
		return nil, err
	}
	m, err := setIdentity(obj, c.fullIdentifier(identifier))
	if err != nil {
		return nil, err
	}

	if options.ResourceVersion != "" {
		m.SetResourceVersion(options.ResourceVersion)
	} else if m.GetResourceVersion() == "" {
		existingMd, err := c.client.getMetadata(ctx, identifier, c.kind.Resource)
		if err != nil {
			return nil, err
		}
		m.SetResourceVersion(existingMd.ResourceVersion)
	}

	into := c.kind.NewObject()
	if options.Subresource != "" {
		err = c.client.updateSubresource(ctx, c.kind.Resource, options.Subresource, obj, into, options)
	} else {
		err = c.client.update(ctx, c.kind.Resource, obj, into, options)
	}
	if err != nil {
		return nil, err
	}
	return into, nil
}

// Patch performs a JSON Patch on the provided resource, and returns the updated object
func (c *Client) Patch(ctx context.Context, identifier resource.Identifier, patch resource.PatchRequest,
	options resource.PatchOptions,
) (runtime.Object, error) {
	if err := c.checkScope(identifier.Namespace); err != nil {
		return nil, err
	}
	into := c.kind.NewObject()
	err := c.client.patch(ctx, identifier, c.kind.Resource, patch, into, options)
	if err != nil {
		return nil, err
	}
	return into, nil
}

// Delete deletes the specified resource
func (c *Client) Delete(ctx context.Context, identifier resource.Identifier, options resource.DeleteOptions) error {
	if err := c.checkScope(identifier.Namespace); err != nil {
		return err
	}
	return c.client.delete(ctx, identifier, c.kind.Resource, options)
}

// SubresourceRequest makes a request to an arbitrary subresource of the object identified by identifier.
// Verb and Path should be included in the options.
func (c *Client) SubresourceRequest(ctx context.Context, identifier resource.Identifier, opts resource.CustomRouteRequestOptions) ([]byte, error) {
	if err := c.checkScope(identifier.Namespace); err != nil {
		return nil, err
	}
	if opts.Path == "" {
		return nil, errors.New("subresource Path is required")
	}
	if opts.Verb == "" {
		return nil, errors.New("request Verb is required")
	}
	return c.client.customRouteRequest(ctx, identifier.Namespace, c.kind.Resource, identifier.Name, opts)
}

// checkScope returns an error unless namespace fits the scope of the client's kind: a namespaced
// kind needs a namespace, and a cluster-scoped kind takes none. Without the check, a namespaced
// kind's request with no namespace would go to the cluster-wide path, across every namespace.
func (c *Client) checkScope(namespace string) error {
	switch {
	case !c.kind.ClusterScoped && strings.TrimSpace(namespace) == "":
		return fmt.Errorf("a namespace is required for %s, which is namespaced", c.kind.Kind)
	case c.kind.ClusterScoped && namespace != resource.NamespaceAll:
		return fmt.Errorf("cannot use namespace %q for %s, which is cluster-scoped", namespace, c.kind.Kind)
	}
	return nil
}

// fullIdentifier returns id with the group, version and kind of the client's kind.
func (c *Client) fullIdentifier(id resource.Identifier) resource.FullIdentifier {
	return resource.FullIdentifier{
		Namespace: id.Namespace,
		Name:      id.Name,
		Group:     c.kind.Group,
		Version:   c.kind.Version,
		Kind:      c.kind.Kind,
	}
}

// setIdentity sets the namespace, name and group, version and kind of obj,
// and returns its object metadata.
func setIdentity(obj runtime.Object, id resource.FullIdentifier) (metav1.Object, error) {
	m, err := meta.Accessor(obj)
	if err != nil {
		return nil, err
	}
	m.SetNamespace(id.Namespace)
	m.SetName(id.Name)
	obj.GetObjectKind().SetGroupVersionKind(schema.GroupVersionKind{
		Group:   id.Group,
		Version: id.Version,
		Kind:    id.Kind,
	})
	return m, nil
}
