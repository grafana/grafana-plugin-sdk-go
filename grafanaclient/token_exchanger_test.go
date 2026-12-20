package grafanaclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/grafana/authlib/authn"
	"github.com/grafana/authlib/types"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/config/env"
)

// hostExchanger signs tokens as a host running the app in its own process does.
type hostExchanger struct {
	mu       sync.Mutex
	requests []authn.TokenExchangeRequest
}

func (e *hostExchanger) Exchange(_ context.Context, req authn.TokenExchangeRequest) (*authn.TokenExchangeResponse, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.requests = append(e.requests, req)
	return &authn.TokenExchangeResponse{Token: "host-signed"}, nil
}

// A host passes its exchanger and API server, and nothing is read from the
// environment's credentials.
func TestWithTokenExchanger(t *testing.T) {
	setAPIAccessEnv(t)
	// Credentials the client must not use.
	t.Setenv(env.APIAccessBearerToken, "legacy-bearer") //nolint:staticcheck // the deprecated variable is what is ignored
	t.Setenv(env.APIAccessCAPToken, "env-cap-token")

	var authorization []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authorization = append(authorization, r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)

	exchanger := &hostExchanger{}
	client, err := New(
		WithBaseURL(server.URL),
		WithAudiences("collections.grafana.app"),
		WithTokenExchanger(exchanger),
	)
	require.NoError(t, err)

	background, err := auth.WithRequestNamespace(context.Background(), "stacks-1")
	require.NoError(t, err)
	caller := types.WithAuthInfo(context.Background(), kubeConfigCaller{accessToken: "caller-access-token", namespace: "stacks-1"})
	for _, ctx := range []context.Context{background, caller} {
		resp, err := getAPI(ctx, client, "/apis/collections.grafana.app/v1alpha1/namespaces/{namespace}/stars")
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		require.Equal(t, http.StatusOK, resp.StatusCode)
	}

	require.Equal(t, []string{"Bearer host-signed", "Bearer host-signed"}, authorization)
	require.Equal(t, []authn.TokenExchangeRequest{
		{Namespace: "stacks-1", Audiences: []string{"collections.grafana.app"}},
		{Namespace: "stacks-1", Audiences: []string{"collections.grafana.app"}, SubjectToken: "caller-access-token"},
	}, exchanger.requests)
}

func TestWithTokenExchangerRequireCaller(t *testing.T) {
	setAPIAccessEnv(t)
	client, err := New(WithTokenExchanger(&hostExchanger{}), WithRequireCaller())
	require.NoError(t, err)
	background, err := auth.WithRequestNamespace(context.Background(), "stacks-1")
	require.NoError(t, err)
	resp, err := getAPI(background, client, "/apis/collections.grafana.app/v1alpha1/namespaces/{namespace}/stars")
	if resp != nil {
		_ = resp.Body.Close()
	}
	require.ErrorIs(t, err, auth.ErrNoCaller)
}
