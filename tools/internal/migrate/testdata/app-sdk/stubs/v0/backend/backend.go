// Package backend is a stub of plugin SDK v0's backend package.
package backend

// HealthStatus is a health check status.
type HealthStatus int

// HealthStatusOk is a healthy status.
const HealthStatusOk HealthStatus = 1

// CheckHealthResult is a v2 health check result.
type CheckHealthResult struct{ Status HealthStatus }

// AppInstanceSettings are an app instance's settings.
type AppInstanceSettings struct{ JSONData []byte }
