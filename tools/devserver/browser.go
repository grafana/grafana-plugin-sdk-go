package devserver

import (
	"net"
	"net/http"
	"strings"
)

// localBrowserRequests keeps browser calls on the dev server's loopback origin.
// Checking Host also covers names that resolve to loopback after a DNS change.
// Command-line clients can continue to call the API without browser headers.
func localBrowserRequests(next http.Handler) http.Handler {
	next = http.NewCrossOriginProtection().Handler(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		ip := net.ParseIP(host)
		if !strings.EqualFold(host, "localhost") && (ip == nil || !ip.IsLoopback()) {
			http.Error(w, "a loopback Host is required", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
