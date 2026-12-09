// Package openapi converts app manifest schemas between OpenAPI representations: it loads an
// app.VersionSchema into kin-openapi (github.com/getkin/kin-openapi), resolves it into a CRD
// structural schema, and converts it into kube-openapi definitions for the Kubernetes API server.
//
// The manifest data model, which uses kube-openapi types, stays in package app. Only these
// converters need kin-openapi, so they live here: app, plugin, simple and resource do not import
// this package, and plugins link kin-openapi only when they use it.
//
// This package is EXPERIMENTAL and may change.
package openapi
