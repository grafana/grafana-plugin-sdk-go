// Package plugin is a stub of grafana-app-sdk's plugin package.
package plugin

import "github.com/grafana/grafana-app-sdk/resource"

// Option configures a plugin.
type Option func()

// WithKubeConfig sets a kube config.
func WithKubeConfig(string) Option { return func() {} }

// Run runs a plugin.
func Run(...Option) error { return nil }

// BuildClientGenerator returns a client generator for a kubeconfig.
func BuildClientGenerator(string) resource.ClientGenerator { return nil }

// WithClientGenerator sets the client generator.
func WithClientGenerator(resource.ClientGenerator) Option { return func() {} }
