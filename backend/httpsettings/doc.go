// Package httpsettings turns a plugin instance's settings into options for its outbound
// connections: [httpclient.Options] for an HTTP client, and [proxy.Options] for Grafana's secure
// socks proxy.
//
// Build an HTTP client from a data source's settings with [DataSourceOptions] and [httpclient.New]:
//
//	opts, err := httpsettings.DataSourceOptions(ctx, settings)
//	if err != nil {
//		return nil, err
//	}
//	client, err := httpclient.New(opts)
//
// App plugins use [AppOptions] in the same way.
//
// This package is separate from package backend so that a plugin that makes no outbound HTTP
// requests does not link the HTTP client.
package httpsettings
