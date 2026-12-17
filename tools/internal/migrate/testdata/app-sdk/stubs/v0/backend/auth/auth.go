// Package auth is a stub of plugin SDK v0's backend/auth package.
package auth

// EnvVarAPIAccessRouterURL names the API server URL variable.
const EnvVarAPIAccessRouterURL = "GF_API_ACCESS_ROUTER_URL"

// GetEnv reads an environment variable.
func GetEnv(name string) string { return name }
