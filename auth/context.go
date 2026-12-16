package auth

import (
	"context"
	"fmt"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/requestcontext"

	"github.com/grafana/authlib/types"
)

// WithRequestNamespace scopes outgoing API calls to a concrete namespace while
// preserving the caller's identity. It returns ErrNamespace for an empty or
// wildcard namespace, or when the caller does not cover the namespace.
//
// SDK integrations use this after reading a v3 request's namespace. Ordinary
// plugin handlers should pass their incoming context unchanged. This function
// does not authenticate a caller or authorize the incoming operation.
func WithRequestNamespace(ctx context.Context, namespace string) (context.Context, error) {
	if concreteNamespace(namespace) == "" {
		return nil, fmt.Errorf("%w: a concrete namespace is required", ErrNamespace)
	}
	ctx = withNamespace(ctx, namespace)
	caller, _ := types.AuthInfoFrom(ctx)
	if _, err := requestNamespace(ctx, caller); err != nil {
		return nil, err
	}
	return ctx, nil
}

// RequestNamespace returns the concrete namespace for outgoing calls, checking
// that the caller's identity covers it. It returns ErrNamespace if none is set.
func RequestNamespace(ctx context.Context) (string, error) {
	caller, _ := types.AuthInfoFrom(ctx)
	return requestNamespace(ctx, caller)
}

// WithAllNamespaces explicitly allows plugin calls without a request namespace
// to request every namespace permitted by the plugin's CAP credentials.
// A concrete request namespace still takes precedence. This does not change
// identity selection or relax namespace requirements for calls with a caller.
func WithAllNamespaces(ctx context.Context) context.Context {
	return context.WithValue(ctx, allNamespacesContextKey{}, true)
}

// AsApp returns ctx for outgoing API calls that act as the plugin itself, not
// as the request's caller. Use it in a handler for work the app does on its own
// behalf, such as recording when an object was last used, which the caller may
// not be allowed to do.
//
// The calls stay in the request's namespace: the one the SDK read from the
// request, or else the caller's when it names one tenant. With neither, they
// need WithRequestNamespace, as background work does. ctx keeps its deadline,
// cancellation, trace and caller; types.AuthInfoFrom still returns the caller.
// A client that requires a caller rejects these calls.
//
// AsApp does not authorize the incoming request. Check that the caller may
// cause the work before doing it as the app.
func AsApp(ctx context.Context) context.Context {
	if requestcontext.Namespace(ctx) == "" {
		if caller, ok := types.AuthInfoFrom(ctx); ok && caller != nil {
			ctx = withNamespace(ctx, caller.GetNamespace())
		}
	}
	return context.WithValue(ctx, asAppContextKey{}, true)
}

func asApp(ctx context.Context) bool {
	marked, _ := ctx.Value(asAppContextKey{}).(bool)
	return marked
}

type (
	callerTokenContextKey   struct{}
	allNamespacesContextKey struct{}
	asAppContextKey         struct{}
)

// withCallerToken records that a request supplied a caller token, even if the
// SDK has no authenticator configured and cannot attach the caller's AuthInfo.
func withCallerToken(ctx context.Context) context.Context {
	return context.WithValue(ctx, callerTokenContextKey{}, true)
}

func hasCallerToken(ctx context.Context) bool {
	marked, _ := ctx.Value(callerTokenContextKey{}).(bool)
	return marked
}

func withNamespace(ctx context.Context, namespace string) context.Context {
	if concreteNamespace(namespace) == "" {
		return ctx
	}
	return requestcontext.WithNamespace(ctx, namespace)
}

// concreteNamespace returns "" for an empty namespace or "*", which isn't one tenant.
func concreteNamespace(namespace string) string {
	if namespace == "*" {
		return ""
	}
	return namespace
}

// requestNamespace is the namespace the SDK found for the request, or else the
// caller's if it names one tenant. The caller's token must cover it.
func requestNamespace(ctx context.Context, caller types.AuthInfo) (string, error) {
	namespace := requestcontext.Namespace(ctx)
	callerNamespace := ""
	if caller != nil {
		callerNamespace = caller.GetNamespace()
	}
	if namespace == "" {
		namespace = concreteNamespace(callerNamespace)
	}
	if namespace == "" {
		return "", fmt.Errorf("%w: the request has no namespace", ErrNamespace)
	}
	if caller != nil && !types.NamespaceMatches(callerNamespace, namespace) {
		return "", fmt.Errorf("%w: the caller's token for %q does not cover %q", ErrNamespace, callerNamespace, namespace)
	}
	return namespace, nil
}
