// Package migrate checks and moves plugin code to the current v3 SDK.
//
// The rules for each source SDK are data: the old package or name, what it
// becomes in v3, and the section of the migration guide that explains it.
package migrate

import "strings"

// Action is what a plugin does with a use of the source SDK.
type Action string

const (
	// ActionMove is the same API under a new import path or name.
	ActionMove Action = "move"
	// ActionManual needs a change by hand.
	ActionManual Action = "manual"
	// ActionMissing has no v3 equivalent yet.
	ActionMissing Action = "missing"
	// ActionDrop has no v3 equivalent, and the app loses it if it moves to v3, such as a
	// watcher or reconciler. The app can move only if it can do without.
	ActionDrop Action = "drop"
	// ActionStay means the plugin should stay on the source SDK.
	ActionStay Action = "stay"
	// ActionUnmapped is a package of the source SDK that the rules do not cover.
	ActionUnmapped Action = "unmapped"
)

// Rule maps a package or a name of the source SDK to v3.
type Rule struct {
	// Name is an import path, or an import path ending in "/..." for a subtree; or
	// "<import path>.<Name>" for a package-level name; or
	// "<import path>.<Type>.<Member>" for a field or method; or "*.<Method>" for a
	// method of that name on any type.
	Name string
	// To is the v3 import path or name, for ActionMove.
	To string
	// Action is what to do with a use.
	Action Action
	// Note says what to do, for actions other than ActionMove.
	Note string
	// Guide is the anchor of the guide section that explains the change, such as "#imports".
	Guide string
}

const (
	v3Path     = "github.com/grafana/grafana-plugin-sdk-go/v3"
	appSDKPath = "github.com/grafana/grafana-app-sdk"
	v0Path     = "github.com/grafana/grafana-plugin-sdk-go"

	guideBase   = "https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/"
	appSDKGuide = guideBase + "from-app-sdk.md"
	v0Guide     = guideBase + "from-plugin-sdk-v0.md"
)

// source is the rule set for one SDK that plugins migrate from.
type source struct {
	name     string // the --from value
	title    string // the SDK's name, for reports
	guide    string // the URL of its guide
	packages []Rule // by import path
	symbols  map[string]Rule
	// owns reports whether an import path belongs to the source SDK. Packages it
	// owns that have no rule are reported as ActionUnmapped.
	owns func(path string) bool
}

// isV0 reports whether path is a package of plugin SDK v0.
func isV0(path string) bool {
	if path != v0Path && !strings.HasPrefix(path, v0Path+"/") {
		return false
	}
	rest := strings.TrimPrefix(path, v0Path)
	return rest != "/v3" && !strings.HasPrefix(rest, "/v3/") && !strings.HasPrefix(rest, "/tools/v3")
}

// isAppSDK reports whether path is a package of grafana-app-sdk, in any of its modules.
func isAppSDK(path string) bool {
	return path == appSDKPath || strings.HasPrefix(path, appSDKPath+"/")
}

// isSDKModule reports whether a module path is one of the SDKs themselves, whose own imports of
// grafana-app-sdk or plugin SDK v0 are not the plugin's to change.
func isSDKModule(path string) bool {
	return isAppSDK(path) || path == v0Path || strings.HasPrefix(path, v0Path+"/")
}

// packageRule returns the rule for an import path: an exact rule, or else the
// longest "/..." rule that covers it. ok is false if the path is not the
// source SDK's and no rule covers it.
func (s *source) packageRule(path string) (Rule, bool) {
	best, bestLen := Rule{}, -1
	for _, r := range s.packages {
		if r.Name == path {
			return r, true
		}
		if prefix, ok := strings.CutSuffix(r.Name, "/..."); ok &&
			(path == prefix || strings.HasPrefix(path, prefix+"/")) && len(prefix) > bestLen {
			best, bestLen = r, len(prefix)
		}
	}
	if bestLen >= 0 {
		return best, true
	}
	if isV0(path) {
		return Rule{
			Name:   path,
			Action: ActionManual,
			Note:   "Plugin SDK v0 cannot be linked with v3. Port this use with the plugin SDK v0 guide.",
		}, true
	}
	if s.owns(path) {
		return Rule{
			Name:   path,
			Action: ActionUnmapped,
			Note:   "Not covered by the migration rules. Report it (see the porting guide).",
		}, true
	}
	return Rule{}, false
}

// appSDK is the rule set for grafana-app-sdk.
var appSDK = newAppSDKSource()

func newAppSDKSource() *source {
	const p = appSDKPath
	moved := func(name, to, guide string) Rule {
		return Rule{Name: p + name, To: v3Path + to, Action: ActionMove, Guide: guide}
	}
	rule := func(name string, action Action, note, guide string) Rule {
		return Rule{Name: name, Action: action, Note: note, Guide: guide}
	}
	const (
		noEvents    = "v3 delivers no resource events yet. Port only if the app can do without it: leave it unwired with a `TODO(resourcebus)` comment, and say in the plan what the app loses."
		noOperator  = "The app runs its own operator or informers, which v3 does not have."
		restConfig  = "Build the client for Grafana with `grafanaclient.New`: v3 needs no `rest.Config`."
		noApp       = "There is no `app.App` in v3: construct the dependencies and handlers, then call `plugin.Run`."
		noCodec     = "Objects are always JSON: use `resource.ReadJSON` and `resource.WriteJSON`. `resource.Kind` has only its `Schema`."
		noStore     = "Use the generated `<Kind>Client` or `resourceclient.Client`."
		noAdmission = "Implement `pluginproto.AdmissionServiceServer` with the generated requests and responses, and set `Config.Handlers.Admission`."
		accessor    = "Use the `metav1.Object` methods, `resource.IdentifierOf` or `resource.FullIdentifierOf`, or `resource.Accessor(obj)`."
		tracer      = "Removed: `plugin.Run` sets up tracing. Use `otel.Tracer(name)`."
	)

	packages := []Rule{
		moved("/app", "/app", "#imports"),
		rule(p+"/app/appmanifest/v1alpha1", ActionMissing, "AppManifest `v1alpha1` is not in v3. Use `v1alpha2`.", "#not-in-v3"),
		moved("/app/appmanifest/v1alpha2", "/apis/appmanifest/v1alpha2", "#imports"),
		moved("/app/manifestdata", "/apis/manifestdata", "#imports"),
		rule(p+"/codegen/...", ActionManual, "Generate code with the v3 CLI, `github.com/grafana/grafana-plugin-sdk-go/tools/v3/cmd/grafana-plugin-sdk`.", "#kinds-and-code-generation"),
		rule(p+"/cmd/...", ActionManual, "Generate code with the v3 CLI, `github.com/grafana/grafana-plugin-sdk-go/tools/v3/cmd/grafana-plugin-sdk`.", "#kinds-and-code-generation"),
		rule(p+"/health", ActionManual, "Set `Config.Handlers.Health`, and give each runner a `HealthCheck`.", "#background-work-and-health"),
		moved("/k8s", "/resourceclient", "#resource-clients"),
		rule(p+"/k8s/cache", ActionStay, "Informer caches are not in v3.", "#not-in-v3"),
		moved("/logging", "/logging", "#imports"),
		moved("/metrics", "/metrics", "#imports"),
		rule(p+"/operator/...", ActionDrop, "Watchers and reconcilers: "+noEvents, "#not-in-v3"),
		moved("/plugin", "/plugin", "#imports"),
		rule(p+"/plugin/appadapter", ActionManual, noApp, "#what-changes"),
		moved("/plugin/genproto/grafana/plugin/v3", "/genproto/v3/plugin", "#imports"),
		rule(p+"/plugin/httpadapter", ActionMissing, "Serve the `http.Handler` as a route with `routes.NewRouteHandler`.", "#not-in-v3"),
		moved("/resource", "/resource", "#objects-and-metadata"),
		rule(p+"/resourcebus/...", ActionMissing, noEvents, "#not-in-v3"),
		moved("/routes", "/routes", "#imports"),
		moved("/searchfields", "/searchfields", "#imports"),
		rule(p+"/simple", ActionManual, noApp, "#what-changes"),
		rule("k8s.io/client-go/...", ActionStay, "v3 has no Kubernetes client: calls to Grafana go through `resourceclient` over plain HTTP.", "#not-in-v3"),
		rule("k8s.io/client-go/rest", ActionManual, restConfig, "#imports"),
		rule("k8s.io/client-go/tools/clientcmd", ActionManual, restConfig, "#imports"),
		rule("sigs.k8s.io/controller-runtime/...", ActionStay, "Controllers and operators are not in v3.", "#not-in-v3"),
		rule("k8s.io/apiextensions-apiserver/...", ActionStay, "CRDs are not in v3.", "#not-in-v3"),
	}

	symbols := []Rule{
		// Resource events: the app moves only if it can do without them.
		rule(p+"/simple.AppManagedKind.Watcher", ActionDrop, noEvents, "#not-in-v3"),
		rule(p+"/simple.AppManagedKind.Reconciler", ActionDrop, noEvents, "#not-in-v3"),
		rule(p+"/simple.AppUnmanagedKind", ActionDrop, noEvents, "#not-in-v3"),
		rule(p+"/simple.AppInformerConfig", ActionDrop, noEvents, "#not-in-v3"),
		rule(p+"/simple.InformerSupplier", ActionDrop, noEvents, "#not-in-v3"),
		rule(p+"/resource.Client.Watch", ActionDrop, "The clients have no `Watch`. "+noEvents, "#not-in-v3"),
		rule(p+"/resource.TypedClient.Watch", ActionDrop, "The clients have no `Watch`. "+noEvents, "#not-in-v3"),
		rule(p+"/resource.NamespacedClient.Watch", ActionDrop, "The clients have no `Watch`. "+noEvents, "#not-in-v3"),

		// Running an operator or informers.
		rule(p+"/operator.New", ActionStay, noOperator, "#not-in-v3"),
		rule(p+"/operator.Operator", ActionStay, noOperator, "#not-in-v3"),
		rule(p+"/operator.NewRunner", ActionStay, noOperator, "#not-in-v3"),
		rule(p+"/operator.Runner", ActionStay, noOperator, "#not-in-v3"),
		rule(p+"/operator.Informer", ActionStay, noOperator, "#not-in-v3"),
		rule(p+"/operator.BuildInformer", ActionStay, noOperator, "#not-in-v3"),
		rule(p+"/operator.InformerController", ActionStay, noOperator, "#not-in-v3"),
		rule(p+"/operator.NewInformerController", ActionStay, noOperator, "#not-in-v3"),
		rule(p+"/operator.NewKubernetesBasedInformer", ActionStay, noOperator, "#not-in-v3"),
		rule(p+"/operator.NewCustomCacheInformer", ActionStay, noOperator, "#not-in-v3"),
		rule(p+"/operator.NewMemcachedInformer", ActionStay, noOperator, "#not-in-v3"),
		rule(p+"/operator.NewConcurrentInformer", ActionStay, noOperator, "#not-in-v3"),
		rule(p+"/operator.NewPeriodicInformer", ActionStay, noOperator, "#not-in-v3"),
		rule(p+"/operator.NewListerWatcher", ActionStay, noOperator, "#not-in-v3"),

		// App wiring.
		rule(p+"/app.Config", ActionManual, noApp, "#imports"),
		rule(p+"/app.Provider", ActionManual, noApp, "#imports"),
		rule(p+"/app.App", ActionManual, noApp, "#imports"),
		rule(p+"/app.NewAPIServerManifest", ActionManual, "Removed: use the generated `LocalManifest()` where manifest data is needed.", "#imports"),
		rule(p+"/app.NewOnDiskManifest", ActionManual, "Removed: use the generated `LocalManifest()` where manifest data is needed.", "#imports"),
		rule(p+"/app.ManifestLocation", ActionManual, "Removed: `app.Manifest` holds only `ManifestData`.", "#imports"),
		rule(p+"/plugin.WithKubeConfig", ActionManual, "Call `grafanaclient.New`, then `resourceclient.NewClientRegistry`.", "#imports"),
		rule(p+"/plugin.WithClientGenerator", ActionManual, "Call `grafanaclient.New`, then `resourceclient.NewClientRegistry`.", "#imports"),
		rule(p+"/plugin.NewLogger", ActionManual, "Removed: the default logger writes the plugin log format.", "#imports"),
		rule(p+"/plugin.WithAppFunc", ActionManual, "Move the v2 handlers to routes and a v3 health check.", "#imports"),
		rule(p+"/plugin.WithManageOpts", ActionManual, "Move the v2 handlers to routes and a v3 health check.", "#imports"),
		rule(p+"/simple.SetTraceProvider", ActionManual, tracer, "#imports"),
		rule(p+"/k8s.SetTracer", ActionManual, tracer, "#imports"),
		rule(p+"/metrics.Provider", ActionManual, "Register collectors with `metrics.Register` on `prometheus.DefaultRegisterer`.", "#imports"),
		rule(p+"/k8s.Converter", ActionManual, "Implement `pluginproto.ConversionServiceServer` and set `Config.Handlers.Conversion`.", "#imports"),
		rule(p+"/k8s.RawKind", ActionManual, "Implement `pluginproto.ConversionServiceServer` and set `Config.Handlers.Conversion`.", "#imports"),

		// Admission.
		rule(p+"/resource.AdmissionRequest", ActionManual, noAdmission, "#imports"),
		rule(p+"/resource.ValidatingAdmissionController", ActionManual, noAdmission, "#imports"),
		rule(p+"/resource.MutatingAdmissionController", ActionManual, noAdmission, "#imports"),
		rule(p+"/resource.SimpleValidatingAdmissionController", ActionManual, noAdmission, "#imports"),
		rule(p+"/resource.SimpleMutatingAdmissionController", ActionManual, noAdmission, "#imports"),

		// Stores and clients.
		rule(p+"/resource.Store", ActionManual, noStore, "#objects-and-metadata"),
		rule(p+"/resource.NewStore", ActionManual, noStore, "#objects-and-metadata"),
		rule(p+"/resource.TypedStore", ActionManual, noStore, "#objects-and-metadata"),
		rule(p+"/resource.NewTypedStore", ActionManual, noStore, "#objects-and-metadata"),
		rule(p+"/resource.SimpleStore", ActionManual, noStore, "#objects-and-metadata"),
		rule(p+"/resource.NewSimpleStore", ActionManual, noStore, "#objects-and-metadata"),
		rule(p+"/resource.ClientGenerator", ActionManual, "Removed: build a `resourceclient.ClientRegistry`, and regenerate clients to use their `FromRegistry` constructors.", "#resource-clients"),
		rule(p+"/resource.Manager", ActionMissing, "CRD registration is not in v3.", "#not-in-v3"),
		rule(p+"/resource.SubresourceStatus", ActionManual, `Use the string "status".`, "#objects-and-metadata"),
		{Name: p + "/resource.TypedClient", To: v3Path + "/resourceclient.TypedClient", Action: ActionMove, Guide: "#resource-clients"},
		{Name: p + "/resource.NewTypedClient", To: v3Path + "/resourceclient.NewTypedClient", Action: ActionMove, Guide: "#resource-clients"},
		{Name: p + "/resource.NamespacedClient", To: v3Path + "/resourceclient.NamespacedClient", Action: ActionMove, Guide: "#resource-clients"},
		{Name: p + "/resource.NewNamespaced", To: v3Path + "/resourceclient.NewNamespaced", Action: ActionMove, Guide: "#resource-clients"},
		{Name: p + "/resource.UpdateObject", To: v3Path + "/resourceclient.UpdateObject", Action: ActionMove, Guide: "#resource-clients"},
		{Name: p + "/resource.ErrMissingResourceVersion", To: v3Path + "/resourceclient.ErrMissingResourceVersion", Action: ActionMove, Guide: "#resource-clients"},

		// Codecs.
		rule(p+"/resource.Codec", ActionManual, noCodec, "#objects-and-metadata"),
		rule(p+"/resource.KindEncoding", ActionManual, noCodec, "#objects-and-metadata"),
		rule(p+"/resource.KindEncodingJSON", ActionManual, noCodec, "#objects-and-metadata"),
		rule(p+"/resource.KindEncodingYAML", ActionManual, noCodec, "#objects-and-metadata"),
		rule(p+"/resource.JSONCodec", ActionManual, noCodec, "#objects-and-metadata"),
		rule(p+"/resource.NewJSONCodec", ActionManual, noCodec, "#objects-and-metadata"),
		rule(p+"/resource.PassthroughJSONCodec", ActionManual, noCodec, "#objects-and-metadata"),
		rule(p+"/resource.NewPassthroughJSONCodec", ActionManual, noCodec, "#objects-and-metadata"),
		rule(p+"/resource.Kind.Codecs", ActionManual, noCodec, "#objects-and-metadata"),
		rule(p+"/resource.Kind.Codec", ActionManual, noCodec, "#objects-and-metadata"),
		rule(p+"/resource.Kind.Read", ActionManual, noCodec, "#objects-and-metadata"),
		rule(p+"/resource.Kind.Write", ActionManual, noCodec, "#objects-and-metadata"),

		// Object metadata, on generated kinds as well as app-sdk's own types.
		rule("*.GetStaticMetadata", ActionManual, accessor, "#objects-and-metadata"),
		rule("*.SetStaticMetadata", ActionManual, "Use `SetName`, `SetNamespace` and `SetGroupVersionKind` on the typed object.", "#objects-and-metadata"),
		rule("*.GetCommonMetadata", ActionManual, accessor, "#objects-and-metadata"),
		rule("*.SetCommonMetadata", ActionManual, accessor, "#objects-and-metadata"),
	}

	s := &source{
		name:     "app-sdk",
		title:    "grafana-app-sdk",
		guide:    appSDKGuide,
		packages: packages,
		symbols:  make(map[string]Rule, len(symbols)),
		owns:     isAppSDK,
	}
	for _, r := range symbols {
		s.symbols[r.Name] = r
	}
	return s
}
