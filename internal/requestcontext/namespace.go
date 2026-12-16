// Package requestcontext carries request scope independently of authentication.
package requestcontext

import "context"

type namespaceKey struct{}

// WithNamespace records a concrete namespace without checking caller credentials.
func WithNamespace(ctx context.Context, namespace string) context.Context {
	if namespace == "" || namespace == "*" {
		return ctx
	}
	return context.WithValue(ctx, namespaceKey{}, namespace)
}

// Namespace returns the request scope, or empty when none is recorded.
func Namespace(ctx context.Context) string {
	namespace, _ := ctx.Value(namespaceKey{}).(string)
	return namespace
}
