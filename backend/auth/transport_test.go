package auth

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/grafana/authlib/authn"
	"github.com/stretchr/testify/require"
)

// trackedBody records whether it was closed.
type trackedBody struct {
	io.Reader
	closed bool
}

func (b *trackedBody) Close() error {
	b.closed = true
	return nil
}

func TestTransports(t *testing.T) {
	var got http.Header
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		hits++
		got = r.Header.Clone()
	}))
	t.Cleanup(server.Close)

	caller := &callerInfo{accessToken: "access", namespace: "stacks-1"}
	newRequest := func(t *testing.T, ctx context.Context) *http.Request {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
		require.NoError(t, err)
		return req
	}

	t.Run("acts on behalf of the caller, in both headers, and replaces what was sent", func(t *testing.T) {
		fake := &fakeExchanger{}
		client := &http.Client{Transport: NewTransport(nil, "k6-cloud.grafana.app")}
		req := newRequest(t, requestContext(&tokenExchanger{client: fake}, caller, "stacks-1"))
		req.Header.Set("X-Grafana-Id", "id-token")
		req.Header["x-access-token"] = []string{"old"} // not canonical
		req.Header.Set("Authorization", "Bearer old")
		req.Header.Set("X-Other", "kept")

		resp, err := client.Do(req)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())

		require.Equal(t, "exchanged", got.Get(AccessTokenHeader))
		require.Equal(t, "Bearer exchanged", got.Get("Authorization"))
		require.Empty(t, got.Get("X-Grafana-Id"))
		require.Equal(t, "kept", got.Get("X-Other"))
		require.Equal(t, 1, countHeader(got, AccessTokenHeader), "one token, whichever way it was spelled")
		require.Equal(t, authn.TokenExchangeRequest{Namespace: "stacks-1", Audiences: []string{"k6-cloud.grafana.app"}, SubjectToken: "access"}, fake.requests[0])

		// A RoundTripper must not change the request it is given.
		require.Equal(t, "id-token", req.Header.Get("X-Grafana-Id"))
		require.Equal(t, "Bearer old", req.Header.Get("Authorization"))
	})

	t.Run("no usable caller sends nothing and closes the body", func(t *testing.T) {
		hits = 0
		for name, ctx := range map[string]context.Context{
			"no caller":         requestContext(&tokenExchanger{client: &fakeExchanger{}}, nil, "stacks-1"),
			"no exchanger":      requestContext(nil, caller, "stacks-1"),
			"no namespace":      requestContext(&tokenExchanger{client: &fakeExchanger{}}, &callerInfo{accessToken: "access", namespace: "*"}, ""),
			"another namespace": requestContext(&tokenExchanger{client: &fakeExchanger{}}, caller, "stacks-2"),
		} {
			body := &trackedBody{Reader: strings.NewReader("payload")}
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL, body)
			require.NoError(t, err)

			resp, err := NewTransport(nil, "grafana").RoundTrip(req) //nolint:bodyclose // it fails
			require.Error(t, err, name)
			require.Nil(t, resp, name)
			require.True(t, body.closed, name)
		}
		require.Zero(t, hits)
	})
}

// countHeader counts the keys of h that spell name, in any case.
func countHeader(h http.Header, name string) int {
	count := 0
	for key := range h {
		if strings.EqualFold(key, name) {
			count++
		}
	}
	return count
}
