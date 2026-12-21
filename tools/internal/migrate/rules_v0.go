package migrate

// v0Rules returns the rules for plugin SDK v0, which apps on grafana-app-sdk also use for their
// v2 handlers, settings and logging. Their guide links point at the plugin SDK v0 guide.
func v0Rules() (packages, symbols []Rule) {
	const (
		p     = v0Path
		moved = v0Guide + "#where-things-moved"
		apps  = v0Guide + "#apps-move-the-v2-handlers"
		route = "Serve it as a route: set `RunOpts.Handlers.CallRoute`, often with `routes.NewHandler(http.Handler)`, or use `plugin.CallRouteHandlerFunc` with the generated streaming signature. " +
			"To describe the routes in plugin.api.json, declare them in CUE, where `config.codegen.goServerEnabled` generates typed handlers for them, " +
			"or build them as go-restful services and name their package in the version's `goRestful`."
		health = "Set `RunOpts.Handlers.CheckHealth`. `plugin.CheckHealthHandlerFunc` adapts a function."
		config = "Declare application settings in CUE or Go and receive them in `Configure`. Launch variable names are in `env`."
	)
	move := func(name, to string) Rule {
		return Rule{Name: p + name, To: v3Path + to, Action: ActionMove, Guide: moved}
	}
	manual := func(name, note, guide string) Rule {
		return Rule{Name: p + name, Action: ActionManual, Note: note, Guide: guide}
	}

	packages = []Rule{
		manual("/backend", "v3's `backend` keeps the data responses and error sources, but has no `PluginContext`, "+
			"settings types or v2 handlers. The names below say where each use goes.", moved),
		manual("/backend/app", "`app.Manage` becomes `plugin.Run(Configure)`, and the v2 handlers become routes and a health check.", apps),
		manual("/backend/datasource", "`datasource.Manage` becomes `plugin.Run(Configure)`, with `RunOpts.Handlers.QueryChunkedData` and `RunOpts.Handlers.CheckHealth`.", moved),
		manual("/backend/instancemgmt", "Call `opts.ManageInstances(groupResource, factory)` to cache handlers by parent revision. Set optional cache defaults with `opts.InstanceDefaults = plugin.InstanceConfig{...}`. Wire instance cleanup explicitly with `Instance.Close`; a handler's `Dispose()` is not discovered.", moved),
		manual("/backend/resource/httpadapter", "Serve the `http.Handler` as a route with `routes.NewHandler`.", apps),
		manual("/backend/auth", "Environment names are in `env`. Declare application settings in CUE or Go and receive them in `Configure`.", moved),
		manual("/backend/tracing", "Use `otel.Tracer(\"<package path>\")`: `plugin.Run` sets up the provider.", moved),
		manual("/backend/useragent", config, moved),
		move("/backend/log", "/logging"),
		move("/backend/httpclient", "/backend/httpclient"),
		move("/backend/gtime", "/backend/gtime"),
		move("/backend/proxy", "/backend/proxy"),
		move("/data", "/data"),
		move("/data/converters", "/data/converters"),
		move("/data/framestruct", "/data/framestruct"),
		move("/data/sqlutil", "/data/sqlutil"),
		move("/data/utils/maputil", "/data/utils/maputil"),
		move("/build/buildinfo", "/buildinfo"),
		{Name: p + "/build", To: "github.com/grafana/grafana-plugin-sdk-go/tools/v3/build", Action: ActionMove, Guide: moved},
		manual("/experimental/pluginschema", "Removed: declare the plugin's APIs in CUE under a `plugin` root, and generate plugin.api.json with the v3 CLI.", moved),
		manual("/experimental/schemabuilder", "Removed: declare the plugin's APIs in CUE under a `plugin` root, and generate plugin.api.json with the v3 CLI.", moved),
		manual("/experimental/status", "Use the error-source helpers in `backend`.", moved),
		manual("/experimental/featuretoggles", "Use `featureflags.New()`, an OpenFeature client.", moved),
		{Name: p + "/experimental/...", Action: ActionMissing, Note: "Removed from v3. Report it if the plugin needs it.", Guide: moved},
		manual("/genproto/pluginv2", "v3 serves only the `grafana.plugin.v3` services.", moved),
	}

	backend := func(note, guide string, names ...string) []Rule {
		rules := make([]Rule, len(names))
		for i, n := range names {
			rules[i] = manual("/backend."+n, note, guide)
		}
		return rules
	}
	env := func(from, to string) Rule {
		return Rule{Name: p + "/backend/auth." + from, To: v3Path + "/env." + to, Action: ActionMove, Guide: moved}
	}
	symbols = append(symbols, backend("Removed: the request carries the namespace and the settings object.", moved,
		"PluginContext", "PluginConfigFromContext", "WithPluginContext")...)
	symbols = append(symbols, backend("Removed: settings are a versioned object sent with each request (`GetResource()`). "+
		"`httpsettings` reads its `jsonData` and decrypted secure values.", moved,
		"AppInstanceSettings", "DataSourceInstanceSettings")...)
	symbols = append(symbols, backend("Use pluginproto.StatusResult for admission and conversion responses. Return a gRPC status for a failed call.", moved, "StatusResult")...)
	symbols = append(symbols, backend(route, apps,
		"CallResourceHandler", "CallResourceHandlerFunc", "CallResourceRequest", "CallResourceResponse", "CallResourceResponseSender")...)
	symbols = append(symbols, backend(health, apps,
		"CheckHealthHandler", "CheckHealthHandlerFunc", "CheckHealthRequest", "CheckHealthResult",
		"HealthStatusOk", "HealthStatusError", "HealthStatusUnknown")...)
	symbols = append(symbols, backend("Set `RunOpts.Handlers.QueryChunkedData` to a `pluginproto.DataServiceServer`, or use `plugin.QueryChunkedDataHandlerFunc`. Rewrite unary QueryData to stream chunks.", moved,
		"QueryDataHandler", "QueryDataHandlerFunc", "QueryDataRequest",
		"QueryChunkedDataHandler", "QueryChunkedDataHandlerFunc", "QueryChunkedDataRequest")...)
	symbols = append(symbols, backend("Use `plugin.Run(Configure)`, where `Configure` takes a generated or hand-written config struct or `plugin.StandardConfig` and returns `(plugin.RunOpts, error)` with Manifest and the handlers set. Use `manifestdata.PluginManifest()` or load plugin.api.json with manifestio.Load or manifestio.Read. Set Manifest.Server true for handlers and declare background tasks in Manifest.Runnables.", moved,
		"Serve", "ServeOpts")...)
	symbols = append(symbols, backend(config, moved, "GrafanaConfig", "GrafanaConfigFromContext", "UserAgent")...)
	symbols = append(symbols,
		manual("/backend/instancemgmt.InstanceDisposer", "Set `plugin.Instance.Close` explicitly; wrap Dispose() in a func() error that returns nil.", v0Guide+"#startup-and-instance-cleanup"),
		manual("/backend/app.Manage", "Use `plugin.Run(Configure)`.", apps),
		manual("/backend/datasource.Manage", "Use `plugin.Run(Configure)` with `RunOpts.Handlers.QueryChunkedData` and `RunOpts.Handlers.CheckHealth`.", moved),
		manual("/backend/auth.GetEnv", "Declare application settings in CUE or Go and receive them in `Configure`. SDK clients load shared settings automatically.", moved),
		env("EnvVarAPIAccessRouterURL", "APIAccessRouterURL"),
		env("EnvVarAPIAccessCAFile", "APIAccessCAFile"),
		env("EnvVarAPIAccessInsecureTLS", "APIAccessInsecureTLS"),
		env("EnvVarAPIAccessCAPToken", "APIAccessCAPToken"),
		env("EnvVarAPIAccessTokenExchangeURL", "APIAccessTokenExchangeURL"),
		env("EnvVarAPIAccessBearerToken", "APIAccessBearerToken"),
	)
	return packages, symbols
}
