package resourceclient

import (
	"context"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/grafana/grafana-plugin-sdk-go/v4/logging"
	"github.com/grafana/grafana-plugin-sdk-go/v4/resource"
)

// discoveryTimeout matches client-go's discovery client, which applies a 32 second timeout.
const discoveryTimeout = 32 * time.Second

var _ resource.DiscoveryClient = (*DiscoveryClient)(nil)

// DiscoveryClient is a resource.DiscoveryClient that reads the Kubernetes discovery documents
// for a single API group, with plain GET requests to /apis (or /api for the core group).
type DiscoveryClient struct {
	client *groupDiscoveryClient
}

// NewDiscoveryClient returns a new DiscoveryClient which sends its requests with api.
func NewDiscoveryClient(api APIClient) *DiscoveryClient {
	return &DiscoveryClient{client: &groupDiscoveryClient{api: api}}
}

// PreferredVersion returns the APIResourceList for the preferred version of the given API group.
// The returned list's GroupVersion is the preferred GroupVersion. Each APIResource entry's
// Group and Version fields are populated with the version it was selected from: the preferred
// version, or for a resource the preferred version doesn't serve, the first other version
// that does (the same selection client-go's ServerPreferredResources makes).
func (d *DiscoveryClient) PreferredVersion(apiGroup string) (*metav1.APIResourceList, error) {
	if d.client.api == nil {
		return nil, errNoAPIClient
	}
	client := d.client
	ctx, cancel := context.WithTimeout(context.Background(), discoveryTimeout)
	defer cancel()

	group, found, err := client.group(ctx, apiGroup)
	if err != nil {
		if statusErr, ok := errors.AsType[*apierrors.StatusError](err); ok {
			return nil, statusErr
		}
		return nil, fmt.Errorf("error getting preferred resources from discovery client: %w", err)
	}
	result := &metav1.APIResourceList{}
	if !found {
		return result, nil
	}
	result.GroupVersion = group.PreferredVersion.GroupVersion

	// Walk the versions in the server's priority order. A resource is taken from the first
	// version that serves it, unless the preferred version also serves it.
	selected := make(map[string]int) // resource name -> index in result.APIResources
	var failed []error
	for _, version := range group.Versions {
		list, err := client.resources(ctx, apiGroup, version)
		if err != nil {
			logging.DefaultLogger.Warn(fmt.Sprintf("discovery failed for GroupVersion %s", version.GroupVersion), "groupversion", version.GroupVersion, "error", err)
			failed = append(failed, err)
			continue
		}
		preferred := version.Version == group.PreferredVersion.Version
		for _, res := range list.APIResources {
			// Discovery lists subresources (e.g. "pods/status") alongside the main resource.
			// They share the parent's Kind but carry a "/"-containing Name, which would produce
			// broken request URLs if a caller used them to build a GroupVersionResource.
			if strings.Contains(res.Name, "/") {
				continue
			}
			if res.Version == "" {
				res.Version = version.Version
			}
			if res.Group == "" {
				res.Group = apiGroup
			}
			if i, ok := selected[res.Name]; ok {
				if preferred {
					result.APIResources[i] = res
				}
				continue
			}
			selected[res.Name] = len(result.APIResources)
			result.APIResources = append(result.APIResources, res)
		}
	}
	// Only report a failure when it left us with nothing usable. If some versions answered,
	// let the caller consume them; otherwise a single broken version would permanently block
	// the preferred-version cache from updating.
	if len(result.APIResources) == 0 && len(failed) > 0 {
		return nil, fmt.Errorf("discovery failed for group %q: %w", apiGroup, errors.Join(failed...))
	}
	return result, nil
}

// groupDiscoveryClient fetches discovery documents from the API server.
type groupDiscoveryClient struct {
	api APIClient
}

// group returns the discovery entry for apiGroup. found is false when the server doesn't
// serve the group. The core group ("") is read from the legacy /api endpoint.
func (c *groupDiscoveryClient) group(ctx context.Context, apiGroup string) (group metav1.APIGroup, found bool, err error) {
	if apiGroup == "" {
		var versions metav1.APIVersions
		if err := c.get(ctx, &versions, "api"); err != nil {
			// Aggregated API servers may not serve /api; client-go treats that as no core group.
			if apierrors.IsNotFound(err) {
				return group, false, nil
			}
			return group, false, err
		}
		if len(versions.Versions) == 0 {
			return group, false, nil
		}
		for _, v := range versions.Versions {
			group.Versions = append(group.Versions, metav1.GroupVersionForDiscovery{GroupVersion: v, Version: v})
		}
		group.PreferredVersion = group.Versions[0]
		return group, true, nil
	}

	var groups metav1.APIGroupList
	if err := c.get(ctx, &groups, "apis"); err != nil {
		return group, false, err
	}
	for _, g := range groups.Groups {
		if g.Name == apiGroup {
			return g, true, nil
		}
	}
	return group, false, nil
}

// resources returns the resources served at one version of apiGroup.
func (c *groupDiscoveryClient) resources(ctx context.Context, apiGroup string, version metav1.GroupVersionForDiscovery) (*metav1.APIResourceList, error) {
	elem := []string{"apis", apiGroup, version.Version}
	if apiGroup == "" {
		elem = []string{"api", version.Version}
	}
	list := &metav1.APIResourceList{}
	if err := c.get(ctx, list, elem...); err != nil {
		return nil, err
	}
	return list, nil
}

// get fetches the discovery document at the given path below the server URL and decodes it
// into out. A non-2xx response becomes an *apierrors.StatusError, as it would from a
// client-go REST client.
func (c *groupDiscoveryClient) get(ctx context.Context, out any, elem ...string) error {
	var p strings.Builder
	for _, e := range elem {
		p.WriteString("/")
		p.WriteString(url.PathEscape(e))
	}
	req, err := c.api.NewRequest(ctx, http.MethodGet, p.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.api.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode > http.StatusPartialContent {
		return statusError(resp.StatusCode, body)
	}
	if err := json.Unmarshal(body, out, jsonv1.DefaultOptionsV1()); err != nil {
		return fmt.Errorf("error decoding discovery response from %s: %w", req.URL.Redacted(), err)
	}
	return nil
}

// statusError converts an error response into an *apierrors.StatusError, using the
// metav1.Status the API server sent when there is one.
func statusError(code int, body []byte) error {
	var status metav1.Status
	if err := json.Unmarshal(body, &status, jsonv1.DefaultOptionsV1()); err == nil && status.Kind == "Status" && status.Status == metav1.StatusFailure {
		if status.Code == 0 {
			status.Code = int32(code) //nolint:gosec // HTTP status codes fit in int32
		}
		return &apierrors.StatusError{ErrStatus: status}
	}
	return apierrors.NewGenericServerResponse(code, http.MethodGet, schema.GroupResource{}, "", string(body), 0, true)
}
