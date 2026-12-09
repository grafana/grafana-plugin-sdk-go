package k8s

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"
)

// discoveryDocs serves fixed discovery documents by path. Paths without a document return 404,
// an int value is served as that HTTP error code, and a metav1.Status is sent with its Code.
type discoveryDocs map[string]any

func (docs discoveryDocs) serve(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		doc, ok := docs[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if code, ok := doc.(int); ok {
			http.Error(w, "boom", code)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if status, ok := doc.(metav1.Status); ok {
			w.WriteHeader(int(status.Code))
		}
		_ = json.NewEncoder(w).Encode(doc)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func groupVersion(group, version string) metav1.GroupVersionForDiscovery {
	return metav1.GroupVersionForDiscovery{GroupVersion: group + "/" + version, Version: version}
}

func TestDiscoveryClient_PreferredVersion_SelectsLikeServerPreferredResources(t *testing.T) {
	const group = "alpha.example.com"
	srv := discoveryDocs{
		"/apis": metav1.APIGroupList{Groups: []metav1.APIGroup{{
			Name: group,
			// Server priority order: v2 first, but v1 is preferred.
			Versions:         []metav1.GroupVersionForDiscovery{groupVersion(group, "v2"), groupVersion(group, "v1"), groupVersion(group, "v0alpha1")},
			PreferredVersion: groupVersion(group, "v1"),
		}}},
		"/apis/" + group + "/v2": metav1.APIResourceList{APIResources: []metav1.APIResource{
			{Name: "widgets", Kind: "Widget"},
			{Name: "gizmos", Kind: "Gizmo"},
		}},
		"/apis/" + group + "/v1": metav1.APIResourceList{APIResources: []metav1.APIResource{
			{Name: "widgets", Kind: "Widget"},
		}},
		"/apis/" + group + "/v0alpha1": metav1.APIResourceList{APIResources: []metav1.APIResource{
			{Name: "gizmos", Kind: "Gizmo"},
			{Name: "sprockets", Kind: "Sprocket"},
		}},
	}.serve(t)

	list, err := NewDiscoveryClient(rest.Config{Host: srv.URL}, nil).PreferredVersion(group)
	require.NoError(t, err)
	assert.Equal(t, group+"/v1", list.GroupVersion)

	versions := map[string]string{}
	for _, res := range list.APIResources {
		assert.Equal(t, group, res.Group)
		versions[res.Name] = res.Version
	}
	assert.Equal(t, map[string]string{
		"widgets":   "v1",       // served by the preferred version
		"gizmos":    "v2",       // not in v1: the first version in priority order wins
		"sprockets": "v0alpha1", // only served here
	}, versions)
}

func TestDiscoveryClient_PreferredVersion_CoreGroup(t *testing.T) {
	srv := discoveryDocs{
		"/api": metav1.APIVersions{Versions: []string{"v1"}},
		"/api/v1": metav1.APIResourceList{GroupVersion: "v1", APIResources: []metav1.APIResource{
			{Name: "configmaps", Kind: "ConfigMap", Namespaced: true},
			{Name: "pods/status", Kind: "Pod", Namespaced: true},
		}},
	}.serve(t)

	list, err := NewDiscoveryClient(rest.Config{Host: srv.URL}, nil).PreferredVersion("")
	require.NoError(t, err)
	assert.Equal(t, "v1", list.GroupVersion)
	require.Len(t, list.APIResources, 1)
	assert.Equal(t, "configmaps", list.APIResources[0].Name)
	assert.Equal(t, "v1", list.APIResources[0].Version)
	assert.Empty(t, list.APIResources[0].Group)
}

func TestDiscoveryClient_PreferredVersion_GroupNotServed(t *testing.T) {
	srv := discoveryDocs{
		"/apis": metav1.APIGroupList{Groups: []metav1.APIGroup{{
			Name:             "beta.example.com",
			Versions:         []metav1.GroupVersionForDiscovery{groupVersion("beta.example.com", "v1")},
			PreferredVersion: groupVersion("beta.example.com", "v1"),
		}}},
	}.serve(t)

	list, err := NewDiscoveryClient(rest.Config{Host: srv.URL}, nil).PreferredVersion("alpha.example.com")
	require.NoError(t, err)
	assert.Empty(t, list.APIResources)
}

func TestDiscoveryClient_PreferredVersion_GroupListStatusError(t *testing.T) {
	srv := discoveryDocs{
		"/apis": metav1.Status{
			TypeMeta: metav1.TypeMeta{Kind: "Status", APIVersion: "v1"},
			Status:   metav1.StatusFailure,
			Reason:   metav1.StatusReasonForbidden,
			Code:     http.StatusForbidden,
			Message:  "forbidden: User cannot get path /apis",
		},
	}.serve(t)

	_, err := NewDiscoveryClient(rest.Config{Host: srv.URL}, nil).PreferredVersion("alpha.example.com")
	require.Error(t, err)
	assert.True(t, apierrors.IsForbidden(err), "want a forbidden StatusError, got %T: %v", err, err)
}

func TestDiscoveryClient_PreferredVersion_GroupListPlainError(t *testing.T) {
	srv := discoveryDocs{"/apis": http.StatusServiceUnavailable}.serve(t)

	_, err := NewDiscoveryClient(rest.Config{Host: srv.URL}, nil).PreferredVersion("alpha.example.com")
	require.Error(t, err)
	assert.True(t, apierrors.IsServiceUnavailable(err), "want a service-unavailable StatusError, got %T: %v", err, err)
}

func TestDiscoveryClient_PreferredVersion_VersionFailures(t *testing.T) {
	const group = "alpha.example.com"
	groups := metav1.APIGroupList{Groups: []metav1.APIGroup{{
		Name:             group,
		Versions:         []metav1.GroupVersionForDiscovery{groupVersion(group, "v1"), groupVersion(group, "v0alpha1")},
		PreferredVersion: groupVersion(group, "v1"),
	}}}

	t.Run("all versions fail", func(t *testing.T) {
		srv := discoveryDocs{"/apis": groups}.serve(t)
		_, err := NewDiscoveryClient(rest.Config{Host: srv.URL}, nil).PreferredVersion(group)
		require.Error(t, err)
		assert.Contains(t, err.Error(), `discovery failed for group "alpha.example.com"`)
	})

	t.Run("some versions answer", func(t *testing.T) {
		srv := discoveryDocs{
			"/apis": groups,
			"/apis/" + group + "/v0alpha1": metav1.APIResourceList{APIResources: []metav1.APIResource{
				{Name: "widgets", Kind: "Widget"},
			}},
		}.serve(t)
		list, err := NewDiscoveryClient(rest.Config{Host: srv.URL}, nil).PreferredVersion(group)
		require.NoError(t, err)
		require.Len(t, list.APIResources, 1)
		assert.Equal(t, "v0alpha1", list.APIResources[0].Version)
	})
}

func TestDiscoveryClient_PreferredVersion_HostPathPrefix(t *testing.T) {
	const group, prefix = "alpha.example.com", "/proxy/k8s"
	srv := discoveryDocs{
		prefix + "/apis": metav1.APIGroupList{Groups: []metav1.APIGroup{{
			Name:             group,
			Versions:         []metav1.GroupVersionForDiscovery{groupVersion(group, "v1")},
			PreferredVersion: groupVersion(group, "v1"),
		}}},
		prefix + "/apis/" + group + "/v1": metav1.APIResourceList{APIResources: []metav1.APIResource{
			{Name: "widgets", Kind: "Widget"},
		}},
	}.serve(t)

	list, err := NewDiscoveryClient(rest.Config{Host: srv.URL + prefix}, nil).PreferredVersion(group)
	require.NoError(t, err)
	require.Len(t, list.APIResources, 1)
}

func TestDiscoveryClient_PreferredVersion_RequestDefaults(t *testing.T) {
	var accept, userAgent, auth []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		accept = append(accept, r.Header.Get("Accept"))
		userAgent = append(userAgent, r.Header.Get("User-Agent"))
		auth = append(auth, r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"kind":"APIGroupList","groups":[]}`))
	}))
	t.Cleanup(srv.Close)

	_, err := NewDiscoveryClient(rest.Config{Host: srv.URL, BearerToken: "token"}, nil).PreferredVersion("alpha.example.com")
	require.NoError(t, err)
	require.Len(t, accept, 1)
	assert.Equal(t, "application/json", accept[0])
	assert.Equal(t, rest.DefaultKubernetesUserAgent(), userAgent[0])
	assert.True(t, strings.HasPrefix(auth[0], "Bearer "), "credentials from the rest.Config must be sent")
}
