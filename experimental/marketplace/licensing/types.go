package licensing

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gobwas/glob"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
)

// GracePeriod is how long after its license expiration (lexp) an expired token is still accepted.
// It keeps plugins working on instances that cannot renew their token, for example
// on-prem instances that lost internet connection, while the problem is fixed.
const GracePeriod = 14 * 24 * time.Hour

// TokenStatus is the result of validating a license token. Like the token's Error, it reflects the time
// the token was parsed, so parse tokens again rather than reusing old results.
type TokenStatus int

var (
	timeNow = time.Now
	// map for blocked licenses ids. We use this as indexed array, the value of each key is ignored
	// this should be in sync with grafana-enterprise
	deniedLicenseIDs = map[string]struct{}{}
)

const (
	// NotLoaded is the zero value: the token was not validated, and is never accepted.
	NotLoaded TokenStatus = iota
	// Valid means the token is authentic, licenses the plugin for this instance, and has not expired.
	Valid
	// ExpiredInGracePeriod means the token is authentic and licenses the plugin, but the token or its
	// license expired. It is still accepted until GraceDeadline.
	ExpiredInGracePeriod
	// Expired means the token is authentic and licenses the plugin, but expired and its grace period ended.
	Expired
	// Invalid means the token cannot be used: it is malformed, not authentic, or does not license
	// the plugin for this instance. Error says why.
	Invalid
	// NotFound means there is no license token.
	NotFound
)

type LicenseToken struct {
	Raw    string      `json:"-"`
	Status TokenStatus `json:"-"`
	Error  error       `json:"-"`

	Id             string `json:"jti"`
	Issuer         string `json:"iss"`
	Subject        string `json:"sub"`
	Issued         int64  `json:"iat"`
	Expires        int64  `json:"exp"`
	LicenseIssued  int64  `json:"nbf"`
	LicenseExpires int64  `json:"lexp"`
	LicenseId      string `json:"lid"`

	// TODO: usage tracking, will be used later in Grafana Enterprise after checking if it's needed with billing.
	IncludedAdmins  int64 `json:"included_admins"`
	IncludedViewers int64 `json:"included_viewers"`
	IncludedUsers   int64 `json:"included_users"`

	UpdateDays int64 `json:"update_days"`

	Products []string `json:"prod"`
	Company  string   `json:"company"`

	Slug string `json:"slug"`
}

var (
	errInvalidAppURL                = errors.New("invalid licensed URL, please contact support")
	errNoMatchAppURL                = errors.New("instance URL does not match licensed URL")
	errLicenseNotActiveYet          = errors.New("license is not active yet")
	errLicenseExpired               = errors.New("license expired")
	errTokenExpired                 = errors.New("license token expired")
	errMarketplacePluginNotIncluded = errors.New("license does not include the marketplace plugin id as a product")
	errMissingIssuedAt              = errors.New("license token has no issue time (iat)")
	errMissingExpiration            = errors.New("license token has no expiration (exp)")
	// generic error
	errLicenseInvalid = errors.New("invalid license")
)

func (token *LicenseToken) Parse(tokenStr, appUrl, validationKeys, pluginId string) bool {
	token.Raw = tokenStr

	parsed, err := parseSigned(token.Raw)
	if err != nil {
		token.Status = Invalid
		token.Error = fmt.Errorf("%w: %w", errParsing, err)
		return false
	}

	payload, err := unwrapSignedJWT(keySet(validationKeys), parsed)
	if err != nil {
		token.Status = Invalid
		token.Error = err
		return false
	}

	err = json.Unmarshal(payload, token)
	if err != nil {
		token.Status = Invalid
		token.Error = fmt.Errorf("%w: %w", errParsing, err)
		return false
	}

	// Handle tokens with missing or invalid "update_days" field
	if token.UpdateDays < 1 {
		token.UpdateDays = 1
	}

	backend.Logger.Debug(
		"license token parsed",
		"id", token.Id,
		"licenseId", token.LicenseId,
		"expires", time.Unix(token.Expires, 0),
		"licenseExpires", time.Unix(token.LicenseExpires, 0),
	)
	return token.validate(appUrl, pluginId)
}

// validate validates the license against our licensing rules.
func (token *LicenseToken) validate(appURL, pluginId string) bool {
	if err := token.validateSubject(appURL); err != nil {
		token.Status = Invalid
		token.Error = err
		return false
	}

	if time.Unix(token.LicenseIssued, 0).After(timeNow()) {
		token.Status = Invalid
		token.Error = fmt.Errorf("%w: license not active until %v", errLicenseNotActiveYet, time.Unix(token.LicenseIssued, 0))
		return false
	}

	if _, ok := deniedLicenseIDs[token.LicenseId]; ok {
		// for security purposes, we avoid returning that the licenses is blocked
		// we will return that a generic invalid license error
		token.Status = Invalid
		token.Error = errLicenseInvalid
		return false
	}

	var found bool
	for _, product := range token.Products {
		if pluginId != "" && product == "marketplace-"+pluginId {
			found = true
			break
		}
	}
	if !found {
		token.Status = Invalid
		token.Error = errMarketplacePluginNotIncluded
		return false
	}

	// Every token is issued with these claims. Without them, a token would be treated as expired
	// and could get a grace period, and hosts could not order tokens or schedule their renewal.
	if token.Issued <= 0 {
		token.Status = Invalid
		token.Error = errMissingIssuedAt
		return false
	}
	if token.Expires <= 0 {
		token.Status = Invalid
		token.Error = errMissingExpiration
		return false
	}

	// The expired statuses allow a grace period and renewal, so they must only be returned for tokens
	// that passed the eligibility checks above.
	now := timeNow()
	if time.Unix(token.LicenseExpires, 0).Before(now) {
		token.Status = token.expiredStatus(now)
		token.Error = fmt.Errorf("%w: license expired at %v", errLicenseExpired, time.Unix(token.LicenseExpires, 0))
		return false
	}

	if time.Unix(token.Expires, 0).Before(now) {
		token.Status = token.expiredStatus(now)
		token.Error = fmt.Errorf("%w: token expired at %v", errTokenExpired, time.Unix(token.Expires, 0))
		return false
	}

	token.Status = Valid
	token.Error = nil
	return true
}

// Accepted reports whether the token allows the plugin to be served: it is valid, or expired
// within its grace period.
func (token *LicenseToken) Accepted() bool {
	return token.Status == Valid || token.Status == ExpiredInGracePeriod
}

// GraceDeadline returns the end of the grace period: the token is no longer accepted from this time.
// It is based on the license expiration (lexp), not the token expiration (exp).
func (token *LicenseToken) GraceDeadline() time.Time {
	return time.Unix(token.LicenseExpires, 0).Add(GracePeriod)
}

// expiredStatus returns the status of an expired token at now.
func (token *LicenseToken) expiredStatus(now time.Time) TokenStatus {
	if now.Before(token.GraceDeadline()) {
		return ExpiredInGracePeriod
	}
	return Expired
}

// validateSubject validates the licensed url
func (token *LicenseToken) validateSubject(appURL string) error {
	if appURL == "" {
		return fmt.Errorf("%w: %q", errInvalidAppURL, token.Subject)
	}

	// if token subject is an hmac hash then appURL should also be a hash and we can just compare them directly
	if strings.HasPrefix(token.Subject, "hmac:") {
		if subtle.ConstantTimeCompare([]byte(token.Subject), []byte(appURL)) != 1 {
			return fmt.Errorf("%w: instance %q, license %q", errNoMatchAppURL, appURL, token.Subject)
		}

		return nil
	}

	// Match the scheme, authority and path separately, so a ** in the host cannot match
	// across the path and accept a URL on another host, like https://evil.com/x.acme.com/.
	// The subject authority ends only at "/", because ? is a glob wildcard there, while the
	// app URL authority also ends at ? or #, so https://evil.com?.acme.com/ cannot match.
	subjectParts := splitURL(token.Subject, "/")
	var globs [len(subjectParts)]glob.Glob
	for i, part := range subjectParts {
		g, err := glob.Compile(part, '.', '/', ':')
		if err != nil {
			return fmt.Errorf("%w: %q", errInvalidAppURL, token.Subject)
		}
		globs[i] = g
	}

	for i, part := range splitURL(appURL, "/?#") {
		if !globs[i].Match(part) {
			return fmt.Errorf("%w: instance %q, license %q", errNoMatchAppURL, appURL, token.Subject)
		}
	}

	return nil
}

// splitURL splits a URL, or a URL glob pattern, into its scheme, its authority (host and port),
// and the rest (path, query and fragment), which starts at the first of authorityDelimiters.
// It does not use net/url because patterns like http*:// are not valid URLs.
func splitURL(s, authorityDelimiters string) [3]string {
	scheme, rest, _ := strings.Cut(s, "://")
	authority, path := rest, ""
	if i := strings.IndexAny(rest, authorityDelimiters); i >= 0 {
		authority, path = rest[:i], rest[i:]
	}
	return [3]string{scheme, authority, path}
}
