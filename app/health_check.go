package app

import (
	"context"
	"net/http"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

// HealthStatus is the result of a health check.
type HealthStatus int

const (
	// HealthStatusUnknown means the check did not report a result.
	HealthStatusUnknown HealthStatus = iota
	// HealthStatusOK means the check passed.
	HealthStatusOK
	// HealthStatusError means the check failed.
	HealthStatusError
)

// HealthCheckRequest asks whether the app works, either as a whole or for one object, such as
// the settings it was called with.
type HealthCheckRequest struct {
	// Namespace is the tenant the check is for.
	Namespace string
	// Headers are the request headers the host forwarded.
	Headers http.Header
	// Parent is the object to check, or nil to check the app as a whole.
	Parent *HealthCheckParent
}

// HealthCheckParent is the object a health check runs against.
type HealthCheckParent struct {
	// Resource is the lowercase, plural resource name, such as datasources.
	Resource string
	// Name is the object's name.
	Name string
	// ResourceVersion changes whenever Raw changes.
	ResourceVersion string
	// Raw is the complete JSON-encoded object.
	Raw []byte
	// DecryptedSecureValues are the object's secure values, decrypted by the host.
	DecryptedSecureValues resource.DecryptedSecureValues
}

// HealthCheckResult is the outcome of a health check, shown to the user.
type HealthCheckResult struct {
	// Status is the result of the check.
	Status HealthStatus
	// Message is a short, human-readable summary.
	Message string
	// JSONDetails holds optional JSON-encoded details.
	JSONDetails []byte
}

// HealthCheckHandler is optionally implemented by an App to answer the host's health checks
// (plugin protocol v3 CheckHealth), for example to test the credentials in its settings.
//
// The plugin adapter runs the App's HealthChecks first: if any of them fails, the check reports
// an error without calling CheckHealth. An error returned by CheckHealth fails the request
// itself; report a failed check as a HealthCheckResult with HealthStatusError instead.
type HealthCheckHandler interface {
	CheckHealth(ctx context.Context, req *HealthCheckRequest) (*HealthCheckResult, error)
}
