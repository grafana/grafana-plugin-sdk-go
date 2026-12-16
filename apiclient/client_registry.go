package apiclient

import (
	"errors"
	"sync"

	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

var _ resource.ClientGenerator = &ClientRegistry{}

// NewClientRegistry returns a new ClientRegistry which makes clients that send their requests with api.
// In a plugin, api is the client from grafanaclient.NewAPIClient.
func NewClientRegistry(api APIClient, clientConfig ClientConfig) *ClientRegistry {
	return &ClientRegistry{
		api:          api,
		clientConfig: clientConfig,
		metrics:      newClientMetrics(clientConfig),
	}
}

// ClientRegistry implements resource.ClientGenerator. Its clients share one APIClient. Their request
// metrics are registered with prometheus.DefaultRegisterer.
type ClientRegistry struct {
	api             APIClient
	clientConfig    ClientConfig
	metrics         clientMetrics
	mutex           sync.Mutex
	discoveryClient *DiscoveryClient
}

// ClientFor returns a Client for the kind.
func (c *ClientRegistry) ClientFor(sch resource.Kind) (resource.Client, error) {
	if c.api == nil {
		return nil, errNoAPIClient
	}
	codec := sch.Codec(resource.KindEncodingJSON)
	if codec == nil {
		return nil, errors.New("no codec for KindEncodingJSON")
	}
	return &Client{
		client: c.metrics.client(c.api, sch.Group(), sch.Version(), c.clientConfig),
		schema: sch,
		codec:  codec,
		config: c.clientConfig,
	}, nil
}

// GetCustomRouteClient returns a client for the custom routes of the provided GroupVersion, which are
// not tied to a specific kind. Namespaced requests with an empty namespace use defaultNamespace.
func (c *ClientRegistry) GetCustomRouteClient(gv schema.GroupVersion, defaultNamespace string) (resource.CustomRouteClient, error) {
	if c.api == nil {
		return nil, errNoAPIClient
	}
	return &CustomRouteClient{
		defaultNamespace:   defaultNamespace,
		groupVersionClient: c.metrics.client(c.api, gv.Group, gv.Version, c.clientConfig),
	}, nil
}

// DiscoveryClient returns a DiscoveryClient that uses the registry's APIClient. It is created on the
// first call and reused.
func (c *ClientRegistry) DiscoveryClient() (resource.DiscoveryClient, error) {
	if c.api == nil {
		return nil, errNoAPIClient
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if c.discoveryClient == nil {
		c.discoveryClient = NewDiscoveryClient(c.api)
	}
	return c.discoveryClient, nil
}
