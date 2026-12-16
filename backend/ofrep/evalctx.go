package ofrep

import (
	"cmp"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/config"
)

// EvaluationContext returns the targeting key and attributes to evaluate
// flags with, in the form openfeature.NewEvaluationContext takes:
//
//	evalCtx := openfeature.NewEvaluationContext(ofrep.EvaluationContext(pCtx, of))
//
// The targeting key is the plugin context's namespace, or the host's
// "namespace" attribute when the plugin context has none. The attributes are
// the namespace and the host's context attributes, which win on a name clash.
func EvaluationContext(pCtx backend.PluginContext, of config.OpenFeatureConfig) (string, map[string]any) {
	namespace := cmp.Or(pCtx.Namespace, of.ContextAttrs["namespace"])
	attrs := make(map[string]any, len(of.ContextAttrs)+1)
	if namespace != "" {
		attrs["namespace"] = namespace
	}
	for k, v := range of.ContextAttrs {
		attrs[k] = v
	}
	return namespace, attrs
}
