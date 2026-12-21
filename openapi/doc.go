// Package openapi builds served OpenAPI documents and converts manifest.RawSchema
// into kube-openapi definitions through kin-openapi.
//
// The manifest package uses kube-openapi types. Plugins link kin-openapi only
// when they use these converters.
//
// This package is EXPERIMENTAL and may change.
package openapi
