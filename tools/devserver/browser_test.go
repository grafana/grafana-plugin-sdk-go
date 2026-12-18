package devserver

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLocalBrowserRequests(t *testing.T) {
	for _, tc := range []struct {
		name, method, host, origin, site string
		allowed                          bool
	}{
		{name: "local UI", method: "POST", host: "localhost:7700", origin: "http://localhost:7700", site: "same-origin", allowed: true},
		{name: "IPv4 UI", method: "POST", host: "127.0.0.1:7700", origin: "http://127.0.0.1:7700", allowed: true},
		{name: "IPv6 UI", method: "POST", host: "[::1]:7700", origin: "http://[::1]:7700", allowed: true},
		{name: "command line", method: "POST", host: "localhost:7700", allowed: true},
		{name: "different origin", method: "POST", host: "localhost:7700", origin: "https://example.com"},
		{name: "different local port", method: "POST", host: "localhost:7700", origin: "http://localhost:8000"},
		{name: "opaque origin", method: "POST", host: "localhost:7700", origin: "null"},
		{name: "cross site", method: "POST", host: "localhost:7700", site: "cross-site"},
		{name: "rebound host", method: "GET", host: "example.com:7700", site: "same-origin"},
		{name: "host suffix", method: "GET", host: "localhost.example.com:7700"},
		{name: "local read", method: "GET", host: "localhost:7700", allowed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			h := localBrowserRequests(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { called = true; w.WriteHeader(http.StatusNoContent) }))
			r := httptest.NewRequest(tc.method, "http://"+tc.host+"/api/health", nil)
			if tc.origin != "" {
				r.Header.Set("Origin", tc.origin)
			}
			if tc.site != "" {
				r.Header.Set("Sec-Fetch-Site", tc.site)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			require.Equal(t, tc.allowed, called)
			if tc.allowed {
				require.Equal(t, http.StatusNoContent, w.Code)
			} else {
				require.Equal(t, http.StatusForbidden, w.Code)
			}
		})
	}
}

func TestHandlerRejectsCrossOriginCall(t *testing.T) {
	server := newTestServer(t, "localhost:1")
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+"/api/health", nil)
	require.NoError(t, err)
	req.Header.Set("Origin", "https://example.com")
	resp, err := server.Client().Do(req)
	require.NoError(t, err)
	defer resp.Body.Close() //nolint:errcheck
	require.Equal(t, http.StatusForbidden, resp.StatusCode)
	require.Equal(t, "no-store", resp.Header.Get("Cache-Control"))
}
