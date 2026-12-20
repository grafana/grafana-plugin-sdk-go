package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/grafana/authlib/authn"
	"github.com/grafana/authlib/types"

	"github.com/grafana/grafana-plugin-sdk-go/v3/config/env"
	processenv "github.com/grafana/grafana-plugin-sdk-go/v3/internal/env"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/requestcontext"
)

var (
	// ErrNoCredentials means Grafana has not configured outgoing API access.
	ErrNoCredentials = errors.New("no token exchange credentials: set " + env.APIAccessCAPToken + " and " + env.APIAccessTokenExchangeURL)
	// ErrNoCaller means a caller is required but no usable identity is available.
	ErrNoCaller = errors.New("the request has no caller")
	// ErrNamespace means the request's namespace is missing or not covered by its caller.
	ErrNamespace = errors.New("invalid request namespace")
)

// tokenExchanger owns the exchange client and cache shared by a transport wrapper.
type tokenExchanger struct {
	client authn.TokenExchanger
}

// newExchangerFromEnv returns ErrNoCredentials if neither the CAP token nor the
// exchange URL is set, and an error if only one is.
func newExchangerFromEnv() (*tokenExchanger, error) {
	token := processenv.Get(env.APIAccessCAPToken)
	url := processenv.Get(env.APIAccessTokenExchangeURL)
	switch {
	case token == "" && url == "":
		return nil, ErrNoCredentials
	case token == "":
		return nil, fmt.Errorf("token exchange: %s is set but %s is not", env.APIAccessTokenExchangeURL, env.APIAccessCAPToken)
	case url == "":
		return nil, fmt.Errorf("token exchange: %s is set but %s is not", env.APIAccessCAPToken, env.APIAccessTokenExchangeURL)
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
	return e.exchange(ctx, authn.TokenExchangeRequest{Namespace: namespace, Audiences: audiences, SubjectToken: subject})
}

// pluginToken returns a token for audiences that acts as the plugin itself.
// A request namespace is required unless WithAllNamespaces explicitly allows
// every namespace its CAP permits. The CAP token is exchanged with no subject.
func (e *tokenExchanger) pluginToken(ctx context.Context, audiences ...string) (string, error) {
	namespace := requestcontext.Namespace(ctx)
	if namespace == "" {
		if allowed, _ := ctx.Value(allNamespacesContextKey{}).(bool); !allowed {
			return "", fmt.Errorf("%w: set WithRequestNamespace or explicitly use WithAllNamespaces", ErrNamespace)
		}
		namespace = "*"
	}
	return e.exchange(ctx, authn.TokenExchangeRequest{Namespace: namespace, Audiences: audiences})
}

func (e *tokenExchanger) exchange(ctx context.Context, request authn.TokenExchangeRequest) (string, error) {
	resp, err := e.client.Exchange(ctx, request)
	if err != nil {
		return "", fmt.Errorf("token exchange: %w", err)
	}
	if resp == nil || resp.Token == "" {
		return "", errors.New("token exchange: the service returned no token")
	}
	return resp.Token, nil
}
