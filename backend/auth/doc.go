// Package auth checks the access tokens Grafana sends with a request on behalf
// of a user, and exchanges them for tokens to call other services as that user.
//
// The SDK checks every plugin protocol v2 call that has an X-Access-Token
// header, and every v3 request. A handler gets the caller with types.AuthInfoFrom.
// To call Grafana, use the backend/grafana package. For another service, give an
// http.Client NewTransport, or use TokenFor.
//
// Settings configure this. backend.Manage reads them from the environment.
package auth
