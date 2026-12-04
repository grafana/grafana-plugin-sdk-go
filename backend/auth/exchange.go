package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/grafana/authlib/authn"
	"github.com/grafana/authlib/types"
)

var (
	ErrNoCredentials = errors.New("no token exchange credentials: set " + EnvVarAPIAccessCAPToken + " and " + EnvVarAPIAccessTokenExchangeURL)
	ErrNoCaller      = errors.New("the request has no caller")
	ErrNamespace     = errors.New("no namespace to get a token for")
)

// tokenExchanger exchanges a caller's token for one that acts on their behalf.
// The SDK builds one from the environment and puts it in each request's context.
type tokenExchanger struct {
	client authn.TokenExchanger
}

// newExchangerFromEnv returns ErrNoCredentials if neither the CAP token nor the
// exchange URL is set, and an error if only one is.
func newExchangerFromEnv() (*tokenExchanger, error) {
	token := GetEnv(EnvVarAPIAccessCAPToken)
	url := GetEnv(EnvVarAPIAccessTokenExchangeURL)
	switch {
	case token == "" && url == "":
		return nil, ErrNoCredentials
	case token == "":
		return nil, fmt.Errorf("token exchange: %s is set but %s is not", EnvVarAPIAccessTokenExchangeURL, EnvVarAPIAccessCAPToken)
	case url == "":
		return nil, fmt.Errorf("token exchange: %s is set but %s is not", EnvVarAPIAccessCAPToken, EnvVarAPIAccessTokenExchangeURL)
	}
	client, err := authn.NewTokenExchangeClient(authn.TokenExchangeConfig{Token: token, TokenExchangeURL: url})
	if err != nil {
		return nil, fmt.Errorf("token exchange: %w", err)
	}
	return &tokenExchanger{client: client}, nil
}

// token returns a token for audiences that acts on behalf of the caller in ctx,
// in the request's namespace. It never falls back to acting as the plugin.
func (e *tokenExchanger) token(ctx context.Context, audiences ...string) (string, error) {
	if len(audiences) == 0 {
		return "", errors.New("token exchange: at least one audience is required")
	}
	caller, ok := types.AuthInfoFrom(ctx)
	if !ok || caller == nil {
		return "", ErrNoCaller
	}
	subject := caller.GetAccessToken()
	if subject == "" {
		subject = caller.GetIDToken()
	}
	if subject == "" {
		return "", fmt.Errorf("%w with an access or ID token to exchange", ErrNoCaller)
	}
	namespace, err := requestNamespace(ctx, caller)
	if err != nil {
		return "", err
	}
	resp, err := e.client.Exchange(ctx, authn.TokenExchangeRequest{Namespace: namespace, Audiences: audiences, SubjectToken: subject})
	if err != nil {
		return "", fmt.Errorf("token exchange: %w", err)
	}
	if resp == nil || resp.Token == "" {
		return "", errors.New("token exchange: the service returned no token")
	}
	return resp.Token, nil
}

type (
	exchangerContextKey struct{}
	namespaceContextKey struct{}
)

// WithTokenExchanger returns ctx with the exchange the SDK would use for the
// plugin's requests. It is for tests, which have no credentials to build one from.
func WithTokenExchanger(ctx context.Context, client authn.TokenExchanger) context.Context {
	return withExchanger(ctx, &tokenExchanger{client: client})
}

func withExchanger(ctx context.Context, e *tokenExchanger) context.Context {
	return context.WithValue(ctx, exchangerContextKey{}, e)
}

func exchangerFrom(ctx context.Context) (*tokenExchanger, bool) {
	e, ok := ctx.Value(exchangerContextKey{}).(*tokenExchanger)
	return e, ok && e != nil
}

// TokenFor returns a token for audiences that acts on behalf of the caller of
// the request ctx belongs to, in the request's namespace. It returns
// ErrNoCredentials if the plugin has none. Use it when a client doesn't fit.
func TokenFor(ctx context.Context, audiences ...string) (string, error) {
	e, ok := exchangerFrom(ctx)
	if !ok {
		return "", ErrNoCredentials
	}
	return e.token(ctx, audiences...)
}

// Check reports whether the request ctx belongs to can get tokens: the plugin has
// credentials, and the request has a caller and a namespace, which it returns.
func Check(ctx context.Context) (namespace string, err error) {
	if _, ok := exchangerFrom(ctx); !ok {
		return "", ErrNoCredentials
	}
	caller, ok := types.AuthInfoFrom(ctx)
	if !ok || caller == nil {
		return "", ErrNoCaller
	}
	return requestNamespace(ctx, caller)
}

func withNamespace(ctx context.Context, namespace string) context.Context {
	if concreteNamespace(namespace) == "" {
		return ctx
	}
	return context.WithValue(ctx, namespaceContextKey{}, namespace)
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
	namespace, _ := ctx.Value(namespaceContextKey{}).(string)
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
