// Package app defines the contract that every v3 plugin implements: an App, built from a
// manifest by a Provider. A datasource is meant to become an app that also answers data
// queries.
//
// It is grafana-app-sdk's app package (v0.65.0), moved here under the same name. It keeps
// its apimachinery types: resource kinds, object metadata, and admission and conversion
// payloads.
//
// It is EXPERIMENTAL and will change.
package app
