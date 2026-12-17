// Package operator is a stub of grafana-app-sdk's operator package.
package operator

// ResourceWatcher watches resources.
type ResourceWatcher interface{ Add() error }

// Operator runs informers and controllers.
type Operator struct{}

// New returns an Operator.
func New() *Operator { return &Operator{} }
