// Package plugin is a stub of grafana-app-sdk's plugin package.
package plugin

import "github.com/grafana/grafana-app-sdk/resource"

// Option configures a plugin.
type Option func()

// WithKubeConfig sets a kube config.
func WithKubeConfig(string) Option { return func() {} }

// Run runs a plugin: an app.Provider, then options.
func Run(...any) error { return nil }

// WithPluginID sets the plugin ID.
func WithPluginID(string) Option { return func() {} }

// BuildClientGenerator returns a client generator for a kubeconfig: the stub takes a string or
// client-go's rest.Config.
func BuildClientGenerator(any) resource.ClientGenerator { return nil }

// WithClientGenerator sets the client generator.
func WithClientGenerator(resource.ClientGenerator) Option { return func() {} }
