// Package app defines the one contract that every v3 plugin implements. An app plugin
// implements it; a datasource is an app that also answers data queries.
//
// The contract moves here from grafana-app-sdk's app package and replaces v0's backend/app.
// It keeps its apimachinery types: resource kinds, object metadata, and admission and
// conversion payloads.
//
// This package is a placeholder in the v3 layout. It is EXPERIMENTAL and will change.
package app
