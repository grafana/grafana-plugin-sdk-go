// Package httpadapter is a stub of plugin SDK v0's httpadapter package.
package httpadapter

import (
	"net/http"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
)

// New serves an http.Handler as resource calls.
func New(handler http.Handler) backend.CallResourceHandler { return nil }
