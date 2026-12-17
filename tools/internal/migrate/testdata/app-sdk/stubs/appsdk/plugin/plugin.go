// Package plugin is a stub of grafana-app-sdk's plugin package.
package plugin

// Option configures a plugin.
type Option func()

// WithKubeConfig sets a kube config.
func WithKubeConfig(string) Option { return func() {} }

// Run runs a plugin.
func Run(...Option) error { return nil }
