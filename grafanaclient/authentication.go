package grafanaclient

import (
	"errors"
	"net/http"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginconfig/settings"
	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
)

// authenticationTransport selects credentials without falling back from a configured exchange.
func authenticationTransport(o options) (func(http.RoundTripper) http.RoundTripper, error) {
	if o.exchanger != nil {
		return auth.NewTransportWrapper(auth.TransportConfig{Audiences: o.audiences, RequireCaller: o.requireCaller, Exchanger: o.exchanger})
	}
	bearer := settings.Get(settings.APIAccessBearerToken)
	if bearer != "" {
		logging.DefaultLogger.Warn(settings.APIAccessBearerToken + " is deprecated: set " + settings.APIAccessTokenExchangeURL + " and " + settings.APIAccessCAPToken + " instead")
	}
	if settings.Get(settings.APIAccessTokenExchangeURL) != "" || settings.Get(settings.APIAccessCAPToken) != "" || bearer == "" {
		return auth.NewTransportWrapper(auth.TransportConfig{Audiences: o.audiences, RequireCaller: o.requireCaller})
	}
	if o.requireCaller {
		return nil, errors.New("WithRequireCaller requires token exchange; a static bearer token cannot delegate the caller")
	}
	return func(base http.RoundTripper) http.RoundTripper {
		return bearerTransport{token: bearer, next: base}
	}, nil
}

type bearerTransport struct {
	token string
	next  http.RoundTripper
}

func (t bearerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	for name := range req.Header {
		if strings.EqualFold(name, "Authorization") {
			delete(req.Header, name)
		}
	}
	req.Header.Set("Authorization", "Bearer "+t.token)
	return t.next.RoundTrip(req)
}
