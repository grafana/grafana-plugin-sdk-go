package auth

import (
	"context"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/grafana/authlib/authn"
	"github.com/grafana/authlib/types"

	"github.com/grafana/grafana-plugin-sdk-go/v3/env"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginconfig/settings"
)

// ErrNoSigningKeys means neither env.JWKSURL nor env.JWKS is set.
var ErrNoSigningKeys = errors.New("no signing keys provided: set " + settings.JWKSURL + " or " + settings.JWKS)

// Settings configure how a plugin checks access tokens.
type Settings struct {
	// Authenticator checks access tokens. If nil, Resolve builds one from
	// env.JWKSURL or env.JWKS.
	Authenticator authn.Authenticator

	// Audiences are accepted as token audiences, as well as the plugin ID,
	// by the authenticator Resolve builds. For example, an app's API group.
	Audiences []string

	// InsecureSkipAuthentication, when there is no Authenticator, accepts
	// tokens without checking them, so callers can claim any identity.
	// Requests without a token have no identity. Resolve also sets it from
	// env.InsecureSkipAuthentication. Use it only for local development.
	InsecureSkipAuthentication bool

	// RequireAccessToken fails plugin protocol v2 calls that carry no access
	// token, rather than serving them with no identity. Server mode sets it,
	// as a plugin served that way is reached over the network rather than
	// started by Grafana. It has no effect with InsecureSkipAuthentication.
	RequireAccessToken bool
}

// Resolve fills in s from the launch settings.
//   - InsecureSkipAuthentication is set if env.InsecureSkipAuthentication is "true".
//   - If Authenticator is nil, it is built with NewAuthenticatorFromEnv, for
//     pluginID and s.Audiences. It stays nil if no signing keys are set.
//
// Invalid signing keys return an error.
func (s Settings) Resolve(pluginID string) (Settings, error) {
	if settings.Get(env.InsecureSkipAuthentication) == "true" {
		s.InsecureSkipAuthentication = true
	}
	if s.Authenticator != nil {
		return s, nil
	}
	var audiences []string
	if pluginID != "" {
		audiences = append(audiences, pluginID)
	}
	for _, audience := range s.Audiences {
		if audience != "" && audience != pluginID {
			audiences = append(audiences, audience)
		}
	}
	authenticator, err := NewAuthenticatorFromEnv(audiences...)
	switch {
	case err == nil:
		s.Authenticator = authenticator
	case !errors.Is(err, ErrNoSigningKeys):
		return s, err
	}
	return s, nil
}

// NewAuthenticatorFromEnv builds an access token authenticator from the
// signing keys in one of the following settings.
//   - auth.jwks_url (GF_JWKS_URL) supplies an HTTP or HTTPS URL for the keys.
//   - auth.jwks (GF_JWKS) supplies a JWKS JSON document. It must contain public
//     signing keys, each with a key ID.
//
// Tokens must be signed by one of the keys, have one of audiences as an
// audience, and have an expiry that has not passed. Empty audiences are
// ignored; at least one non-empty audience is required. If neither setting is
// set, it returns ErrNoSigningKeys.
//
// Keys from GF_JWKS_URL are fetched again once they are 5 minutes old, in the
// background, by a request that does not wait for it; nothing fetches without
// requests. Keys 10 minutes old are not used, even while fetches fail, so a
// key removed from the set stops working within 10 minutes: the next request
// waits for a fetch, and is rejected if it fails. A token whose key ID is not
// in the set fetches them too, at most once a minute. The fetch follows
// redirects only within the URL's origin.
func NewAuthenticatorFromEnv(audiences ...string) (authn.Authenticator, error) {
	keysURL := settings.Get(settings.JWKSURL)
	keysJSON := settings.Get(settings.JWKS)
	if keysURL == "" && keysJSON == "" {
		return nil, ErrNoSigningKeys
	}
	if keysURL != "" && keysJSON != "" {
		return nil, fmt.Errorf("set only one of %s and %s", settings.JWKSURL, settings.JWKS)
	}
	// Copy the accepted audiences so callers cannot change the verifier's policy
	// by reusing their slice. Empty entries do not identify a plugin or API group.
	allowedAudiences := make([]string, 0, len(audiences))
	for _, audience := range audiences {
		if audience != "" {
			allowedAudiences = append(allowedAudiences, audience)
		}
	}
	// Without audiences, the verifier would accept any audience.
	if len(allowedAudiences) == 0 {
		return nil, errors.New("a plugin ID or API group is required as the access token audience")
	}

	var keys authn.KeyRetriever
	if keysURL != "" {
		if err := validateSigningKeysURL(keysURL); err != nil {
			return nil, fmt.Errorf("invalid %s: %w", settings.JWKSURL, err)
		}
		keys = newRemoteKeys(keysURL)
	} else {
		static, err := parseSigningKeys(keysJSON)
		if err != nil {
			return nil, fmt.Errorf("invalid %s: %w", settings.JWKS, err)
		}
		keys = static
	}

	verifier := authn.NewAccessTokenVerifier(authn.VerifierConfig{AllowedAudiences: allowedAudiences}, keys)
	return accessTokenAuthenticator{verifier: verifier}, nil
}

// accessTokenAuthenticator is authn.AccessTokenAuthenticator for tokens that
// must have an expiry: the verifier checks an expiry only when there is one.
type accessTokenAuthenticator struct {
	verifier *authn.AccessTokenVerifier
}

func (a accessTokenAuthenticator) Authenticate(ctx context.Context, provider authn.TokenProvider) (types.AuthInfo, error) {
	token, ok := provider.AccessToken(ctx)
	if !ok {
		return nil, authn.ErrMissingRequiredToken
	}
	claims, err := a.verifier.Verify(ctx, token)
	if err != nil {
		return nil, fmt.Errorf("failed to verify access token: %w", err)
	}
	if claims.Expiry == nil {
		return nil, fmt.Errorf("%w: the access token has no expiry", jwt.ErrInvalidClaims)
	}
	return authn.NewAccessTokenAuthInfo(*claims), nil
}

func validateSigningKeysURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if u.Host == "" {
		return errors.New("an absolute URL is required")
	}
	switch u.Scheme {
	case "http", "https":
		return nil
	default:
		return fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
}

// staticKeys is a KeyRetriever for a fixed JWKS, indexed by key ID.
type staticKeys map[string]*jose.JSONWebKey

func (k staticKeys) Get(_ context.Context, keyID string) (*jose.JSONWebKey, error) {
	if key, ok := k[keyID]; ok {
		return key, nil
	}
	return nil, authn.ErrInvalidSigningKey
}

func parseSigningKeys(raw string) (staticKeys, error) {
	var set jose.JSONWebKeySet
	if err := json.Unmarshal([]byte(raw), &set, jsonv1.DefaultOptionsV1()); err != nil {
		return nil, fmt.Errorf("decode JWKS: %w", err)
	}
	if len(set.Keys) == 0 {
		return nil, errors.New("JWKS has no keys")
	}
	keys := make(staticKeys, len(set.Keys))
	for i := range set.Keys {
		key := &set.Keys[i]
		if err := checkSigningKey(key); err != nil {
			if key.KeyID == "" {
				return nil, fmt.Errorf("key %d %w", i, err)
			}
			return nil, fmt.Errorf("key %q %w", key.KeyID, err)
		}
		if _, ok := keys[key.KeyID]; ok {
			return nil, fmt.Errorf("duplicate key ID %q", key.KeyID)
		}
		keys[key.KeyID] = key
	}
	return keys, nil
}
