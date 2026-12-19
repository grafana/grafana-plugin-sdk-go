// Package openapi builds complete served OpenAPI documents with Build and converts
// app manifest schemas between OpenAPI representations: it loads an
// sdkapi.VersionSchema into kin-openapi (github.com/getkin/kin-openapi) and converts it into
// kube-openapi definitions for the Kubernetes API server.
//
// The manifest data model, which uses kube-openapi types, stays in package app. Only these
// converters need kin-openapi, so they live here: no other package in this module imports this
// one, and plugins link kin-openapi only when they use it.
//
// This package is EXPERIMENTAL and may change.
package openapi
