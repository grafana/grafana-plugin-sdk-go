package codegen

import (
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"
)

// ScopedRoutes holds authoring and imported routes during generation.
// Generation folds these paths and schemas into VersionDefinition.OpenAPI.
type ScopedRoutes struct {
	Namespaced map[string]spec3.PathProps
	Cluster    map[string]spec3.PathProps
	Schemas    map[string]spec.Schema
}
