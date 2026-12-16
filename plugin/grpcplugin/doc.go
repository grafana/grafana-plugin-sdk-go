// Package grpcplugin connects plugin protocol v3 services to go-plugin.
//
// When NewClientV3 receives a token exchanger, it delegates the caller using
// AuthInfo from the request context. It prefers a signed access token, preserving
// an existing actor chain, and otherwise exchanges the caller's signed ID token.
// The result is sent in x-access-token; no separate ID token is needed because
// the exchanged access token carries the identity and delegated permissions.
// Missing caller credentials fail locally instead of using service credentials,
// except for the host's own service identity (ClientV3Options.IsServiceIdentity),
// which gets the host's service token. Tokens are only minted for the API groups
// the plugin serves (ClientV3Options.Groups), and are scoped to the request's
// namespace when it has a single one.
//
// Admission and route audiences come from the request's resource API group.
// Conversion derives the audience from object GVKs, which must have the same
// non-empty group; the conversion envelope's API group is not the audience.
// A nil client exchanger sends no credentials.
//
// NewInProcessClient serves plugin.Handlers in the host's own process, with the
// access token checks a plugin process makes. RegisterServices serves them on a
// host's own gRPC server.
//
// NewRouteHTTPHandler serves a plugin's routes over HTTP from a RouteClient, with
// the RouteInfo the host adds to the request context. UnimplementedClient and
// ClientFunc help hosts write their own clients: one that serves only some
// services, and one that finds the plugin's client, or an error, on each call.
//
// Experimental: Plugin protocol v3 is a work in progress. Its APIs and wire
// format may change or be removed without notice. Use it only for
// experimentation.
package grpcplugin
