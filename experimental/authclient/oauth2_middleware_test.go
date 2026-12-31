package authclient_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"

	"github.com/grafana/grafana-plugin-sdk-go/backend/httpclient"
	"github.com/grafana/grafana-plugin-sdk-go/experimental/authclient"
)

func TestNewOAuth2Middleware(t *testing.T) {
	const customHeader = "X-Custom-Header"

	// newClient builds an http.Client whose default middleware chain (including the custom
	// headers middleware) is kept, with the OAuth2 middleware appended as the last, innermost
	// one, which is how it is meant to be installed.
	newClient := func(t *testing.T, header http.Header, options authclient.OAuth2Options) *http.Client {
		t.Helper()
		client, err := httpclient.New(httpclient.Options{
			Header: header,
			ConfigureMiddleware: func(_ httpclient.Options, existing []httpclient.Middleware) []httpclient.Middleware {
				return append(existing, authclient.NewOAuth2Middleware(options))
			},
		})
		require.NoError(t, err)
		return client
	}

	t.Run("client credentials: attaches the bearer token and keeps custom headers off the token endpoint", func(t *testing.T) {
		var mu sync.Mutex
		var tokenReqHeader, tokenReqMethod, fooReqHeader, fooReqAuth string

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			if r.URL.Path == "/token" {
				tokenReqHeader = r.Header.Get(customHeader)
				tokenReqMethod = r.Method
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"access_token":"foo","token_type":"Bearer","expires_in":3600}`)
				return
			}
			fooReqHeader = r.Header.Get(customHeader)
			fooReqAuth = r.Header.Get("Authorization")
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `"hello world"`)
		}))
		defer server.Close()

		client := newClient(t, http.Header{customHeader: {"secret"}}, authclient.OAuth2Options{
			OAuth2Type:   authclient.OAuth2TypeClientCredentials,
			TokenURL:     server.URL + "/token",
			ClientID:     "client-id",
			ClientSecret: "client-secret",
		})

		res, err := client.Get(server.URL + "/foo")
		require.NoError(t, err)
		defer func() { _ = res.Body.Close() }()
		body, err := io.ReadAll(res.Body)
		require.NoError(t, err)

		assert.Equal(t, http.StatusOK, res.StatusCode)
		assert.Equal(t, `"hello world"`, string(body))

		mu.Lock()
		defer mu.Unlock()
		// The token request is a fresh request sent through the base transport only, so it
		// carries neither the custom header nor a bearer token, and stays a POST.
		assert.Empty(t, tokenReqHeader, "custom header must not reach the token endpoint")
		assert.Equal(t, http.MethodPost, tokenReqMethod)
		// The actual request keeps the custom header and gets the fetched bearer token.
		assert.Equal(t, "secret", fooReqHeader)
		assert.Equal(t, "Bearer foo", fooReqAuth)
	})

	t.Run("client credentials: AuthStyleInHeader sends the credentials in the Authorization header", func(t *testing.T) {
		var mu sync.Mutex
		var tokenAuthUser, tokenAuthPass string
		var tokenAuthOK bool

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/token" {
				mu.Lock()
				tokenAuthUser, tokenAuthPass, tokenAuthOK = r.BasicAuth()
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"access_token":"foo","token_type":"Bearer","expires_in":3600}`)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `"hello world"`)
		}))
		defer server.Close()

		client := newClient(t, nil, authclient.OAuth2Options{
			OAuth2Type:   authclient.OAuth2TypeClientCredentials,
			TokenURL:     server.URL + "/token",
			ClientID:     "client-id",
			ClientSecret: "client-secret",
			AuthStyle:    oauth2.AuthStyleInHeader,
		})

		res, err := client.Get(server.URL + "/foo")
		require.NoError(t, err)
		defer func() { _ = res.Body.Close() }()
		_, err = io.ReadAll(res.Body)
		require.NoError(t, err)

		mu.Lock()
		defer mu.Unlock()
		require.True(t, tokenAuthOK, "token request should carry a Basic Authorization header")
		assert.Equal(t, "client-id", tokenAuthUser)
		assert.Equal(t, "client-secret", tokenAuthPass)
	})

	t.Run("jwt: attaches the bearer token and keeps custom headers off the token endpoint", func(t *testing.T) {
		var mu sync.Mutex
		var tokenReqHeader, fooReqHeader, fooReqAuth string

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			if r.URL.Path == "/token" {
				tokenReqHeader = r.Header.Get(customHeader)
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"access_token":"foo","token_type":"Bearer","expires_in":3600}`)
				return
			}
			fooReqHeader = r.Header.Get(customHeader)
			fooReqAuth = r.Header.Get("Authorization")
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `"hello world"`)
		}))
		defer server.Close()

		client := newClient(t, http.Header{customHeader: {"secret"}}, authclient.OAuth2Options{
			OAuth2Type: authclient.OAuth2TypeJWT,
			TokenURL:   server.URL + "/token",
			Email:      "svc@example.com",
			PrivateKey: generateKey(t, false),
		})

		res, err := client.Get(server.URL + "/foo")
		require.NoError(t, err)
		defer func() { _ = res.Body.Close() }()
		body, err := io.ReadAll(res.Body)
		require.NoError(t, err)

		assert.Equal(t, http.StatusOK, res.StatusCode)
		assert.Equal(t, `"hello world"`, string(body))

		mu.Lock()
		defer mu.Unlock()
		assert.Empty(t, tokenReqHeader, "custom header must not reach the token endpoint")
		assert.Equal(t, "secret", fooReqHeader)
		assert.Equal(t, "Bearer foo", fooReqAuth)
	})

	t.Run("invalid oauth2 type fails the request", func(t *testing.T) {
		client := newClient(t, nil, authclient.OAuth2Options{})
		res, err := client.Get("http://example.com")
		if res != nil && res.Body != nil {
			_ = res.Body.Close()
		}
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid/empty oauth2 type")
	})

	t.Run("has the expected middleware name", func(t *testing.T) {
		mw := authclient.NewOAuth2Middleware(authclient.OAuth2Options{})
		named, ok := mw.(httpclient.MiddlewareName)
		require.True(t, ok)
		assert.Equal(t, authclient.OAuth2MiddlewareName, named.MiddlewareName())
	})
}
