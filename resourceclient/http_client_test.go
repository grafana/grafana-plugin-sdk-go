package resourceclient

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

// recordedRequest is what a test server received.
type recordedRequest struct {
	method      string
	path        string
	rawPath     string
	query       url.Values
	contentType string
	header      http.Header
	body        string
}

// newRecordingServer returns a server that records each request and answers with status and body.
func newRecordingServer(t *testing.T, status int, body string) (*httptest.Server, *[]recordedRequest) {
	t.Helper()
	var requests []recordedRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		requests = append(requests, recordedRequest{
			method:      r.Method,
			path:        r.URL.Path,
			rawPath:     r.URL.EscapedPath(),
			query:       r.URL.Query(),
			contentType: r.Header.Get("Content-Type"),
			header:      r.Header.Clone(),
			body:        string(b),
		})
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv, &requests
}

func TestNewHTTPAPIClient(t *testing.T) {
	t.Run("rejects relative URLs", func(t *testing.T) {
		_, err := NewHTTPAPIClient("/apis", nil)
		require.Error(t, err)
	})
	t.Run("keeps the base path and the query", func(t *testing.T) {
		api, err := NewHTTPAPIClient("https://grafana.example/sub/", nil)
		require.NoError(t, err)
		req, err := api.NewRequest(context.Background(), http.MethodGet, "/apis/g/v1/things?limit=1", nil)
		require.NoError(t, err)
		assert.Equal(t, "https://grafana.example/sub/apis/g/v1/things?limit=1", req.URL.String())
	})
	t.Run("requires a rooted path", func(t *testing.T) {
		api, err := NewHTTPAPIClient("https://grafana.example", nil)
		require.NoError(t, err)
		_, err = api.NewRequest(context.Background(), http.MethodGet, "apis", nil)
		require.Error(t, err)
	})
}

func TestClient_Paths(t *testing.T) {
	srv, requests := newRecordingServer(t, http.StatusOK, string(responseBytes))
	api, err := NewHTTPAPIClient(srv.URL, srv.Client())
	require.NoError(t, err)
	registry := NewClientRegistry(api, DefaultClientConfig())
	c, err := registry.ClientFor(testKind)
	require.NoError(t, err)
	ctx := context.Background()
	id := resource.Identifier{Namespace: "ns", Name: "testo"}

	_, err = c.Patch(ctx, id, resource.PatchRequest{Operations: []resource.PatchOperation{{
		Operation: resource.PatchOpReplace, Path: "/spec/Test1", Value: "x",
	}}}, resource.PatchOptions{Subresource: "status", DryRun: true})
	require.NoError(t, err)
	_, err = c.SubresourceRequest(ctx, id, resource.CustomRouteRequestOptions{
		Path: "/do/thing", Verb: http.MethodPost, Query: url.Values{"a": []string{"b"}},
		Headers: http.Header{"X-Test": []string{"1"}}, Body: io.NopCloser(strings.NewReader("payload")),
	})
	require.NoError(t, err)
	require.NoError(t, c.Delete(ctx, id, resource.DeleteOptions{PropagationPolicy: resource.DeleteOptionsPropagationPolicyForeground}))

	routes, err := registry.GetCustomRouteClient(schema.GroupVersion{Group: "group", Version: "version"}, "default-ns")
	require.NoError(t, err)
	_, err = routes.NamespacedRequest(ctx, "", resource.CustomRouteRequestOptions{Path: "search", Verb: http.MethodGet})
	require.NoError(t, err)
	_, err = routes.ClusteredRequest(ctx, resource.CustomRouteRequestOptions{Path: "search", Verb: http.MethodGet})
	require.NoError(t, err)

	require.Len(t, *requests, 5)
	patch := (*requests)[0]
	assert.Equal(t, http.MethodPatch, patch.method)
	assert.Equal(t, "/apis/group/version/namespaces/ns/tests/testo/status", patch.path)
	assert.Equal(t, "application/json-patch+json", patch.contentType)
	assert.Equal(t, "All", patch.query.Get("dryRun"))
	assert.JSONEq(t, `[{"op":"replace","path":"/spec/Test1","value":"x"}]`, patch.body)

	sub := (*requests)[1]
	assert.Equal(t, http.MethodPost, sub.method)
	assert.Equal(t, "/apis/group/version/namespaces/ns/tests/testo/do/thing", sub.path)
	assert.Equal(t, "b", sub.query.Get("a"))
	assert.Equal(t, "1", sub.header.Get("X-Test"))
	assert.Equal(t, "payload", sub.body)

	del := (*requests)[2]
	assert.Equal(t, http.MethodDelete, del.method)
	assert.JSONEq(t, `{"kind":"DeleteOptions","apiVersion":"meta.k8s.io/v1","propagationPolicy":"Foreground"}`, del.body)

	assert.Equal(t, "/apis/group/version/namespaces/default-ns/search", (*requests)[3].path)
	assert.Equal(t, "/apis/group/version/search", (*requests)[4].path)
	for _, r := range *requests {
		assert.Equal(t, "application/json", r.header.Get("Accept"))
		assert.Equal(t, userAgent, r.header.Get("User-Agent"))
	}
}

func TestClient_CoreGroupAndEscaping(t *testing.T) {
	srv, requests := newRecordingServer(t, http.StatusOK, string(responseBytes))
	api, err := NewHTTPAPIClient(srv.URL, srv.Client())
	require.NoError(t, err)
	core := resource.Kind{
		Version: "v1", Kind: "ConfigMap", Resource: "configmaps",
		NewObject: func() runtime.Object { return &resource.UntypedObject{} }, NewList: func() resource.ListObject { return &resource.UntypedList{} },
	}
	c, err := NewClient(api, core, DefaultClientConfig())
	require.NoError(t, err)
	_, err = c.Get(context.Background(), resource.Identifier{Namespace: "ns", Name: "a/b"})
	require.NoError(t, err)
	require.Len(t, *requests, 1)
	assert.Equal(t, "/api/v1/namespaces/ns/configmaps/a%2Fb", (*requests)[0].rawPath)
}

func TestClient_Errors(t *testing.T) {
	t.Run("status body", func(t *testing.T) {
		srv, _ := newRecordingServer(t, http.StatusNotFound,
			`{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404,"message":"tests \"testo\" not found"}`)
		api, err := NewHTTPAPIClient(srv.URL, srv.Client())
		require.NoError(t, err)
		c, err := NewClient(api, testKind, ClientConfig{})
		require.NoError(t, err)
		_, err = c.Get(context.Background(), resource.Identifier{Namespace: "ns", Name: "testo"})
		require.Error(t, err)
		assert.True(t, apierrors.IsNotFound(err))
		assert.Contains(t, err.Error(), `tests "testo" not found`)
	})
	t.Run("plain body", func(t *testing.T) {
		srv, _ := newRecordingServer(t, http.StatusConflict, "conflict")
		api, err := NewHTTPAPIClient(srv.URL, srv.Client())
		require.NoError(t, err)
		c, err := NewClient(api, testKind, ClientConfig{})
		require.NoError(t, err)
		_, err = c.Get(context.Background(), resource.Identifier{Namespace: "ns", Name: "testo"})
		require.Error(t, err)
		assert.True(t, apierrors.IsConflict(err))
	})
	t.Run("no APIClient", func(t *testing.T) {
		_, err := NewClientRegistry(nil, ClientConfig{}).ClientFor(testKind)
		require.ErrorIs(t, err, errNoAPIClient)
	})
}

type limitedResponseAPI struct {
	APIClient
	body   *countedResponseBody
	status int
}

func (a limitedResponseAPI) Do(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: a.status, Body: a.body}, nil
}

type countedResponseBody struct {
	remaining int
	closed    bool
}

func (b *countedResponseBody) Read(p []byte) (int, error) {
	if b.remaining == 0 {
		return 0, io.EOF
	}
	n := min(len(p), b.remaining)
	clear(p[:n])
	b.remaining -= n
	return n, nil
}
func (b *countedResponseBody) Close() error { b.closed = true; return nil }

func TestCustomRouteResponseSizeLimit(t *testing.T) {
	for _, tc := range []struct {
		name         string
		size, status int
		wantError    bool
	}{
		{"at limit", maxResponseBytes, http.StatusOK, false},
		{"above limit", maxResponseBytes + 2, http.StatusOK, true},
		{"oversized error", maxResponseBytes + 2, http.StatusBadRequest, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, err := NewHTTPAPIClient("https://example.com", nil)
			require.NoError(t, err)
			body := &countedResponseBody{remaining: tc.size}
			registry := NewClientRegistry(limitedResponseAPI{APIClient: base, body: body, status: tc.status}, DefaultClientConfig())
			client, err := registry.GetCustomRouteClient(schema.GroupVersion{Group: "group", Version: "v1"}, "")
			require.NoError(t, err)
			data, err := client.ClusteredRequest(t.Context(), resource.CustomRouteRequestOptions{Path: "large", Verb: http.MethodGet})
			require.True(t, body.closed)
			if tc.wantError {
				require.ErrorContains(t, err, "API response exceeds")
				require.Nil(t, data)
				require.Equal(t, 1, body.remaining)
			} else {
				require.NoError(t, err)
				require.Len(t, data, tc.size)
			}
		})
	}
}

func TestRequestConstructionMatchesHTTP(t *testing.T) {
	for _, base := range []string{"https://user:pass@example.com/base/", "https://example.com:/", "http://[::1]:/"} {
		t.Run(base, func(t *testing.T) {
			client, err := NewHTTPAPIClient(base, nil)
			require.NoError(t, err)
			for _, method := range []string{"", "POST", "bad method"} {
				got, err := client.NewRequest(t.Context(), method, "/apis/g/v1/a%2Fb?q=a%20b", strings.NewReader("payload"))
				want, wantErr := http.NewRequestWithContext(t.Context(), method, strings.TrimRight(base, "/")+"/apis/g/v1/a%2Fb?q=a%20b", strings.NewReader("payload"))
				require.Equal(t, wantErr == nil, err == nil)
				if err != nil {
					continue
				}
				assert.Equal(t, want.URL.String(), got.URL.String())
				assert.Equal(t, want.Host, got.Host)
				assert.Equal(t, want.Method, got.Method)
				assert.Equal(t, want.ContentLength, got.ContentLength)
				require.NotNil(t, got.GetBody)
				body, err := got.GetBody()
				require.NoError(t, err)
				data, err := io.ReadAll(body)
				require.NoError(t, err)
				require.NoError(t, body.Close())
				assert.Equal(t, "payload", string(data))
			}
		})
	}
}

func TestRequestURLLogValue(t *testing.T) {
	var output bytes.Buffer
	logger := logging.NewSLogLogger(slog.NewJSONHandler(&output, &slog.HandlerOptions{Level: slog.LevelDebug}))
	u, err := url.Parse("https://example.com/a%2Fb?q=a%20b")
	require.NoError(t, err)
	logger.Debug("request", "url", (*logURL)(u))
	var record struct {
		URL string `json:"url"`
	}
	require.NoError(t, json.Unmarshal(output.Bytes(), &record))
	require.Equal(t, u.String(), record.URL)
	require.Equal(t, u.String(), fmt.Sprint((*logURL)(u)))
}
