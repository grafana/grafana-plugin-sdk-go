// Package httpsettings turns a versioned settings resource into options for its outbound
// connections: [httpclient.Options] for an HTTP client, and [proxy.Options] for Grafana's secure
// socks proxy.
//
// Build an HTTP client from a request's ResourceObject with [Options] and [httpclient.New]:
//
//	opts, err := httpsettings.Options(req.GetResource())
//	if err != nil {
//		return nil, err
//	}
//	client, err := httpclient.New(opts)
//
// The settings of an app are the spec of its Settings, and those of a data source the spec.jsonData
// of its DataSource. Secure values come from ResourceObject.decrypted_secure_values.
//
// This package is separate from package backend so that a plugin that makes no outbound HTTP
// requests does not link the HTTP client.
package httpsettings
