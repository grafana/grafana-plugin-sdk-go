package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/grafana/authlib/authn"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/config/env"
)

// A host that signs an app's tokens itself passes its exchanger, and the
// environment's credentials are not read.
func TestNewTransportWrapperWithExchanger(t *testing.T) {
	// Half-configured, which the environment's exchange refuses.
	t.Setenv(env.APIAccessCAPToken, "")
	t.Setenv(env.APIAccessTokenExchangeURL, "https://exchange.test")

	var got string
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = r.Header.Get(AccessTokenHeader)
	}))
	t.Cleanup(server.Close)

	fake := &fakeExchanger{resp: &authn.TokenExchangeResponse{Token: "host-signed"}}
	wrap, err := NewTransportWrapper(TransportConfig{Audiences: []string{"collections.grafana.app"}, Exchanger: fake})
	require.NoError(t, err)
	client := &http.Client{Transport: wrap(nil)}

	send := func(ctx context.Context) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
		require.NoError(t, err)
		resp, err := client.Do(req)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
	}

	send(requestContext(nil, "stacks-1"))
	send(requestContext(&callerInfo{accessToken: "caller-access", namespace: "stacks-1"}, "stacks-1"))

	require.Equal(t, "host-signed", got)
	require.Equal(t, []authn.TokenExchangeRequest{
		{Namespace: "stacks-1", Audiences: []string{"collections.grafana.app"}},
		{Namespace: "stacks-1", Audiences: []string{"collections.grafana.app"}, SubjectToken: "caller-access"},
	}, fake.requests)
}
