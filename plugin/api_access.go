package plugin

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/grafana/authlib/authn"
	"github.com/grafana/authlib/authz"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/env"
)

const (
	apiAccessCheckName = "api-access"
	// apiAccessRetryInterval is how long a failed token exchange is reported
	// before it is tried again, so that readiness probes don't hammer the token
	// exchange service.
	apiAccessRetryInterval = 10 * time.Second

	// appAccessPermission is the RBAC action Grafana requires of a user before
	// serving an app plugin's API group. A token on behalf of a user carries only
	// the user's permissions that it delegates, so it must delegate this one.
	appAccessPermission = "plugins.app:access"
	// pluginGroupSuffix ends the API groups of app plugins.
	pluginGroupSuffix = ".ext.grafana.app"
)

// apiAccessCheck reports whether the access policy behind the Cloud Access
// Policy (CAP) token grants what the manifest's ExtraPermissions ask for:
//   - a CAP token and token exchange URL are configured;
//   - the policy allows the token exchange audiences, and its permissions cover
//     every action of every access kind;
//   - if the manifest has delegated access kinds, the policy's delegated
//     permissions cover them and the access kinds, which are delegated too,
//     and include plugins.app:access if any of them is in an app plugin's group.
//
// It exchanges the CAP token for a token of the app's own, as the app's
// clients do, and reads the permissions the exchange signed into it.
type apiAccessCheck struct {
	manifest  app.ManifestData
	audiences []string
	exchanger authn.TokenExchanger
	// configErr is set when the check can never pass, such as without a CAP token.
	configErr error
	now       func() time.Time

	mu          sync.Mutex
	exchangeErr error
	retryAt     time.Time
}

// newAPIAccessCheck returns the check for manifest, reading the CAP token and
// token exchange URL from the environment, or nil if the manifest requests no
// permissions on kinds it does not own: then no CAP token is needed.
func newAPIAccessCheck(manifest app.ManifestData) *apiAccessCheck {
	if !requestsPermissions(manifest) {
		return nil
	}
	check := &apiAccessCheck{
		manifest:  manifest,
		audiences: app.TokenExchangeAudiences(manifest),
		now:       time.Now,
	}
	capToken := env.Get(env.APIAccessCAPToken)
	exchangeURL := env.Get(env.APIAccessTokenExchangeURL)
	switch {
	case capToken == "":
		check.configErr = fmt.Errorf("the manifest requests permissions on kinds the app does not own, but %s is not set", env.APIAccessCAPToken)
	case exchangeURL == "":
		check.configErr = fmt.Errorf("the manifest requests permissions on kinds the app does not own, but %s is not set", env.APIAccessTokenExchangeURL)
	default:
		exchanger, err := authn.NewTokenExchangeClient(authn.TokenExchangeConfig{Token: capToken, TokenExchangeURL: exchangeURL})
		if err != nil {
			check.configErr = fmt.Errorf("creating the token exchange client: %w", err)
		}
		check.exchanger = exchanger
	}
	return check
}

// requestsPermissions reports whether the manifest's ExtraPermissions request
// any action.
func requestsPermissions(manifest app.ManifestData) bool {
	p := manifest.ExtraPermissions
	if p == nil {
		return false
	}
	for _, list := range [][]app.KindPermission{p.AccessKinds, p.DelegatedAccessKinds} {
		for _, kind := range list {
			if len(kind.Actions) > 0 {
				return true
			}
		}
	}
	return false
}

func (c *apiAccessCheck) Check(ctx context.Context) error {
	if c.configErr != nil {
		return c.configErr
	}
	claims, err := c.exchange(ctx)
	if err != nil {
		return err
	}

	extra := c.manifest.ExtraPermissions
	var problems []string
	if missing := uncoveredPermissions(claims.Rest.Permissions, extra.AccessKinds); len(missing) > 0 {
		problems = append(problems, "the access policy does not grant "+strings.Join(missing, ", "))
	}
	if len(extra.DelegatedAccessKinds) > 0 {
		missing := uncoveredPermissions(claims.Rest.DelegatedPermissions, extra.AccessKinds, extra.DelegatedAccessKinds)
		// Grafana matches it as an RBAC action, exactly, not as a group permission.
		if inPluginGroup(extra.AccessKinds, extra.DelegatedAccessKinds) && !slices.Contains(claims.Rest.DelegatedPermissions, appAccessPermission) {
			missing = append(missing, appAccessPermission)
		}
		if len(missing) > 0 {
			problems = append(problems, "the access policy does not delegate "+strings.Join(missing, ", "))
		}
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	return nil
}

// exchange returns the claims of a token of the app's own. The token exchange
// client caches tokens until they near expiry; a failed exchange is reported
// for apiAccessRetryInterval before it is tried again.
func (c *apiAccessCheck) exchange(ctx context.Context) (*authn.Claims[authn.AccessTokenClaims], error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.exchangeErr != nil && c.now().Before(c.retryAt) {
		return nil, c.exchangeErr
	}
	claims, err := c.exchangeOnce(ctx)
	if err != nil {
		// A probe that gave up is not the exchange's failure.
		if ctx.Err() == nil {
			c.exchangeErr, c.retryAt = err, c.now().Add(apiAccessRetryInterval)
		}
		return nil, err
	}
	c.exchangeErr = nil
	return claims, nil
}

func (c *apiAccessCheck) exchangeOnce(ctx context.Context) (*authn.Claims[authn.AccessTokenClaims], error) {
	resp, err := c.exchanger.Exchange(ctx, authn.TokenExchangeRequest{Namespace: "*", Audiences: c.audiences})
	if err != nil {
		return nil, fmt.Errorf("exchanging the %s for audiences %s: %w", env.APIAccessCAPToken, strings.Join(c.audiences, ", "), err)
	}
	if resp == nil || resp.Token == "" {
		return nil, errors.New("token exchange returned no access token")
	}
	// Only the permissions are read, to report what is missing; the API server
	// verifies the token on every call.
	claims, err := authn.NewUnsafeAccessTokenVerifier(authn.VerifierConfig{}).Verify(ctx, resp.Token)
	if err != nil {
		return nil, fmt.Errorf("reading the exchanged access token: %w", err)
	}
	return claims, nil
}

// inPluginGroup reports whether any of kinds is in an app plugin's API group.
func inPluginGroup(kinds ...[]app.KindPermission) bool {
	for _, list := range kinds {
		for _, kind := range list {
			if name, ok := strings.CutSuffix(kind.Group, pluginGroupSuffix); ok && name != "" {
				return true
			}
		}
	}
	return false
}

// uncoveredPermissions returns, as group/resource:action, the actions of kinds
// that granted does not allow.
func uncoveredPermissions(granted []string, kinds ...[]app.KindPermission) []string {
	var missing []string
	for _, list := range kinds {
		for _, kind := range list {
			for _, action := range kind.Actions {
				p := fmt.Sprintf("%s/%s:%s", kind.Group, kind.Resource, action)
				if !tokenGrants(granted, kind.Group, kind.Resource, string(action)) && !slices.Contains(missing, p) {
					missing = append(missing, p)
				}
			}
		}
	}
	return missing
}

// tokenGrants reports whether permissions, as an access token carries them,
// allow verb on group/resource, matching them as Grafana's API server does.
// An access-policy subject makes authz check the policy's own permissions.
func tokenGrants(permissions []string, group, resource, verb string) bool {
	info := authn.NewAccessTokenAuthInfo(authn.Claims[authn.AccessTokenClaims]{Subject: "access-policy:readiness", Rest: authn.AccessTokenClaims{Permissions: permissions}})
	resource, subresource, _ := strings.Cut(resource, "/")
	return authz.CheckServicePermissions(info, group, resource, subresource, verb).Allowed
}

// serverReadiness combines policy checks for all manifests with the plugin's check.
func serverReadiness(manifests []app.Manifest, ready func(context.Context) error) func(context.Context) error {
	var checks []*apiAccessCheck
	for _, manifest := range manifests {
		if manifest.ManifestData == nil {
			continue
		}
		if check := newAPIAccessCheck(*manifest.ManifestData); check != nil {
			checks = append(checks, check)
		}
	}
	if len(checks) == 0 {
		return ready
	}
	return func(ctx context.Context) error {
		for _, check := range checks {
			if err := check.Check(ctx); err != nil {
				return fmt.Errorf("%s (%s): %w", apiAccessCheckName, check.manifest.Group, err)
			}
		}
		if ready != nil {
			return ready(ctx)
		}
		return nil
	}
}
