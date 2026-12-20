// Package auth authenticates incoming plugin requests and outgoing API calls.
//
// The SDK checks every plugin protocol v2 call that has an X-Access-Token
// header, and every v3 request. A handler gets the caller with types.AuthInfoFrom.
// To call Grafana, use grafanaclient. It automatically uses the
// caller's identity when present and the plugin's identity for background work.
// AsApp makes a handler's calls act as the plugin, for work it does on the
// app's own behalf.
// NewTransportWrapper supports integrations that supply their own HTTP clients,
// such as rest.Config.WrapTransport. WithRequestNamespace lets v3 integrations
// attach the namespace read from the request before calling a handler.
// Background work also needs WithRequestNamespace, unless it explicitly uses
// WithAllNamespaces to request every namespace the plugin's credentials permit.
//
// Settings configure incoming authentication. plugin.Run resolves them
// from shared settings and host inputs. Outgoing clients read their connection settings
// and credentials when constructed.
package auth
