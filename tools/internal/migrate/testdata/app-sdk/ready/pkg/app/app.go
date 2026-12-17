// Package app is an app with a typed client.
package app

import (
	"github.com/grafana/grafana-app-sdk/k8s"
	"github.com/grafana/grafana-app-sdk/plugin"
	"github.com/grafana/grafana-app-sdk/resource"
)

// Run reads an object and runs the plugin.
func Run(c resource.Client, kind resource.Kind) error {
	_ = k8s.NewClientRegistry()
	_ = resource.NewTypedClient[resource.Object](c)
	obj, err := kind.Read(resource.KindEncodingJSON)
	if err != nil {
		return err
	}
	_ = obj.GetStaticMetadata()
	_ = obj.GetStaticMetadata().Name + obj.GetStaticMetadata().Identifier().Namespace
	_ = obj.GetStaticMetadata().Identifier()
	return plugin.Run(plugin.WithKubeConfig("kubeconfig"))
}
