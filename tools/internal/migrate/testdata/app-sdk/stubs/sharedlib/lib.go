// Package sharedlib is a library built on grafana-app-sdk types.
package sharedlib

import "github.com/grafana/grafana-app-sdk/resource"

// Name returns an object's name.
func Name(o resource.Object) string { return o.GetStaticMetadata().Name }
