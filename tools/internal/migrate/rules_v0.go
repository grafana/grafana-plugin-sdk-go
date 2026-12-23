package migrate

// noteClientSecret replaces the service-account token that v0 apps call Grafana with.
const noteClientSecret = "Call Grafana with `grafanaclient` instead: make one client with `grafanaclient.New()` in `Configure`, " +
	"and pass each call the context of the request it is made for. A call in a handler acts as its caller; wrap the context " +
	"with `auth.AsApp` to act as the plugin in the request's namespace, and give background work a namespace with " +
	"`auth.WithRequestNamespace`. The plugin holds no token: drop the header built from the secret. Report it if the plugin " +
	"sends the secret to another service."

// noteAppURL is what to do with the Grafana URL that v0 gave a backend: v3 gives it none.
const noteAppURL = "v3 gives a backend no Grafana URL. Call Grafana's APIs with `grafanaclient`, which needs none: make one client with " +
	"`grafanaclient.New()` in `Configure`, and pass `NewRequest(ctx, method, path, body)` the path, such as " +
	"`/apis/iam.grafana.app/v0alpha1/namespaces/{namespace}/teams`, where `{namespace}` becomes the request's namespace. " +
	"Move each legacy `/api/` call to its `/apis/` equivalent. A plugin that needs the URL for anything else, such as links it builds " +
	"or a service of its own, waits for a multi-tenant way to get it: report the dependency."

// noteFeatureToggles replaces the feature toggles that v0 read from the Grafana config.
const noteFeatureToggles = "Read toggles with the OpenFeature client from `featureflags.New()`, made once at startup: " +
	"`client.Boolean(ctx, flag, false, openfeature.EvaluationContext{})`. Pass the handler's context: each evaluation targets the request's namespace."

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
		config = "Declare application settings in CUE or Go and receive them in `Configure`. Launch variable names are in `env`. " +
			"Call Grafana with `grafanaclient`, which needs neither `AppURL` nor `PluginAppClientSecret`, and read feature toggles with `featureflags.New()`."
	)
	move := func(name, to string) Rule {
		return Rule{Name: p + name, To: v3Path + to, Action: ActionMove, Guide: moved}
	}
	manual := func(name, note, guide string) Rule {
		return Rule{Name: p + name, Action: ActionManual, Note: note, Guide: guide}
	}

	packages = []Rule{
		// v3's backend keeps the data responses and error sources. The names it does not have, such as
		// PluginContext, the settings types and the v2 handlers, have rules of their own.
		move("/backend", "/backend"),
		manual("/backend/app", "`app.Manage` becomes `plugin.Run(Configure)`, and the v2 handlers become routes and a health check.", apps),
		manual("/backend/datasource", "`datasource.Manage` becomes `plugin.Run(Configure)`, with `RunOpts.Handlers.QueryChunkedData` and `RunOpts.Handlers.CheckHealth`.", moved),
		manual("/backend/instancemgmt", "Call `opts.ManageInstances(groupResource, factory)` to cache handlers by parent revision. Set optional cache defaults with `opts.InstanceDefaults = plugin.InstanceConfig{...}`. Wire instance cleanup with `Instance.Close`: v3 does not call `Dispose()`, and migrate sets `Close` where a factory returns a value that has it.", moved),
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
		manual("/config", "Removed: there is no Grafana config in the context. Declare application settings in CUE or Go and receive them in `Configure`; "+
			"call Grafana with `grafanaclient`, read feature toggles with `featureflags.New()`, and HTTP and proxy settings with `httpsettings`.", moved),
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
	// Streams have no v3 service yet: a plugin that uses them waits for one.
	for _, n := range []string{"StreamHandler", "SubscribeStreamHandler", "PublishStreamHandler", "RunStreamHandler",
		"SubscribeStreamRequest", "PublishStreamRequest", "RunStreamRequest", "StreamSender", "StreamPacketSender"} {
		symbols = append(symbols, Rule{Name: p + "/backend." + n, Action: ActionBlocked, Guide: moved,
			Note: "No v3 service for streams yet: report the dependency. The plugin can move once v3 serves streams, or without them."})
	}
	// The fields of a v0 request that a v3 request does not have.
	user := "The caller is `types.AuthInfoFrom(ctx)`, with its UID, name and groups. v3 has no email or org role for the caller yet: report it if the plugin needs them."
	factory := "Use `plugin.InstanceFactoryFunc`, which takes the settings object and returns a `plugin.Instance` with the handlers and `Close`. " +
		"migrate without --check rewrites the functions that return `(instancemgmt.Instance, error)`."
	settings := "The settings object is the request's resource (`GetResource()`): read what v0 called `JSONData` with `backend.SettingsJSONData`, and the decrypted secure values with `GetDecryptedSecureValues()`."
	jsonData := "Read it with `backend.SettingsJSONData(obj)`: an app's settings are the spec of its Settings object, and a data source's the `spec.jsonData` of its DataSource. " +
		"migrate without --check rewrites the reads on the settings parameter of a factory, or of a function of the plugin that takes the settings."
	rewritesSettings := "migrate without --check rewrites the calls on the settings parameter of a factory, or of a function of the plugin that takes the settings."
	httpOptions := "Use `httpsettings.Options(obj)` with the settings object: it reads the HTTP settings from an app's Settings `spec` or a data source's `spec.jsonData`, and the decrypted secure values. " + rewritesSettings
	symbols = append(symbols,
		manual("/backend.PluginContext.User", user, moved),
		manual("/backend.User", user, moved),
		manual("/backend.PluginContext.OrgID", "Removed: the request's namespace names the tenant.", moved),
		manual("/backend.PluginContext.AppInstanceSettings", settings, moved),
		manual("/backend.PluginContext.DataSourceInstanceSettings", settings, moved),
		manual("/backend.PluginContext.GrafanaConfig", config, moved),
		manual("/backend.AppInstanceSettings.JSONData", jsonData, moved),
		manual("/backend.AppInstanceSettings.DecryptedSecureJSONData", settings, moved),
		manual("/backend.DataSourceInstanceSettings.JSONData", jsonData, moved),
		manual("/backend.DataSourceInstanceSettings.DecryptedSecureJSONData", settings, moved),
		manual("/backend.AppInstanceSettings.HTTPClientOptions", httpOptions, moved),
		manual("/backend.DataSourceInstanceSettings.HTTPClientOptions", httpOptions, moved),
		manual("/backend.DataSourceInstanceSettings.ProxyClient", "Use `httpsettings.ProxyClient(obj)` with the settings object. "+rewritesSettings, moved),
		manual("/backend.DataSourceInstanceSettings.ProxyOptionsFromContext", "Use `httpsettings.ProxyOptions(obj)` with the settings object. "+rewritesSettings, moved),
		manual("/backend.DataSourceInstanceSettings.ProxyOptions", "Use `httpsettings.ProxyOptions(obj)` with the settings object: "+
			"the shared proxy settings come from the environment, not a `proxy.ClientCfg`.", moved),
		manual("/config.GrafanaCfg.PluginAppClientSecret", noteClientSecret, moved),
		manual("/backend.GrafanaCfg.PluginAppClientSecret", noteClientSecret, moved),
		Rule{Name: p + "/config.GrafanaCfg.AppURL", Action: ActionBlocked, Note: noteAppURL, Guide: moved},
		Rule{Name: p + "/backend.GrafanaCfg.AppURL", Action: ActionBlocked, Note: noteAppURL, Guide: moved},
		manual("/config.GrafanaCfg.FeatureToggles", noteFeatureToggles, moved),
		manual("/backend.GrafanaCfg.FeatureToggles", noteFeatureToggles, moved),
		manual("/config.GrafanaCfg.OpenFeature", noteFeatureToggles, moved),
		manual("/backend.SetupPluginEnvironment", "Remove the call: `plugin.Run` sets up the plugin's environment. migrate without --check does this.", moved),
		Rule{Name: p + "/backend/log.Logger.FromContext", To: "WithContext", Action: ActionMove, Guide: moved},
		Rule{Name: p + "/backend.Logger", To: v3Path + "/logging.DefaultLogger", Action: ActionMove, Guide: moved},
		Rule{Name: p + "/backend/resource/httpadapter.New", To: v3Path + "/routes.NewHandler", Action: ActionMove, Guide: apps},
	)
	symbols = append(symbols,
		manual("/backend/instancemgmt.InstanceDisposer", "Set `plugin.Instance.Close` explicitly; wrap Dispose() in a func() error that returns nil.", v0Guide+"#startup-and-instance-cleanup"),
		manual("/backend/app.Manage", "Use `plugin.Run(Configure)`, and register the factory for the app's settings with `opts.ManageInstances`. "+
			"migrate without --check does this for a call without options, with a factory that is a function or a function literal.", apps),
		manual("/backend/datasource.Manage", "Use `plugin.Run(Configure)`, and register the factory for the data source's settings with `opts.ManageInstances`. "+
			"migrate without --check does this for a call without options, with a factory that is a function or a function literal.", moved),
		manual("/backend/app.InstanceFactoryFunc", factory, v0Guide+"#startup-and-instance-cleanup"),
		manual("/backend/datasource.InstanceFactoryFunc", factory, v0Guide+"#startup-and-instance-cleanup"),
		manual("/backend/instancemgmt.Instance", factory, v0Guide+"#startup-and-instance-cleanup"),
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
