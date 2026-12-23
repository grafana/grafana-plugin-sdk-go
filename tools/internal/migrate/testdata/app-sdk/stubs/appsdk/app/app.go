// Package app is a stub of grafana-app-sdk's app package.
package app

import (
	"context"

	"github.com/grafana/grafana-app-sdk/resource"
)

// AdmissionRequest is an admission request: a type of its own, as in app-sdk.
type AdmissionRequest resource.AdmissionRequest

// MutatingResponse is a mutating admission response.
type MutatingResponse resource.MutatingResponse

// Manifest is an app manifest.
type Manifest struct{}

// CustomRouteRequest is a custom route request.
type CustomRouteRequest struct {
	Path               string
	ResourceIdentifier resource.FullIdentifier
}

// CustomRouteResponseWriter writes a custom route response.
type CustomRouteResponseWriter interface{ Write([]byte) (int, error) }

// Runnable is background work.
type Runnable interface{ Run(context.Context) error }

// App is an app.
type App interface{ Runner() Runnable }

// Config is an app's configuration.
type Config struct{ KubeConfig string }

// Provider makes an app.
type Provider interface{ Manifest() Manifest }
