// Package migrate checks and moves plugin code to the current v3 SDK.
//
// The rules for each source SDK are data: the old package or name, what it
// becomes in v3, and the section of the migration guide that explains it.
package migrate

import (
	"slices"
	"strings"
)

// Action is what a plugin does with a use of the source SDK.
type Action string

const (
	// ActionMove is the same API under a new import path or name.
	ActionMove Action = "move"
	// ActionRewrite is an expression with a one-to-one replacement, such as
	// obj.GetStaticMetadata().Name, which is obj.GetName().
	ActionRewrite Action = "rewrite"
	// ActionManual needs a change by hand.
	ActionManual Action = "manual"
	// ActionMissing has no v3 equivalent yet.
	ActionMissing Action = "missing"
	// ActionDrop has no v3 equivalent, and the app loses it if it moves to v3, such as a
	// watcher or reconciler. The app can move only if it can do without.
	ActionDrop Action = "drop"
	// ActionBlocked is what v3 does not support yet, such as plugin SDK v0's streams. The plugin
	// can move once v3 does.
	ActionBlocked Action = "blocked"
	// ActionStay means the plugin should stay on the source SDK.
	ActionStay Action = "stay"
	// ActionKeep is a fallback: a name of grafana-app-sdk that works with v3 through app-sdk's
	// adapters, such as a custom route handler's request that plugin/appadapter serves. Nothing
	// changes; the file keeps app-sdk's import for it until the code moves to v3.
	ActionKeep Action = "keep"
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
	// To is the v3 import path or name, for ActionMove, or the replacement, for ActionRewrite.
	To string
	// Action is what to do with a use.
	Action Action
	// Note says what to do, for actions other than ActionMove.
	Note string
	// Guide is the section of the guide that explains the change: an anchor in the source's
	// guide, such as "#imports", or the URL of a section in another guide.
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
	packages []Rule // by import path
	symbols  map[string]Rule
	// owns reports whether an import path belongs to a source SDK. Packages it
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
	if s.owns(path) {
		return Rule{
			Name:   path,
			Action: ActionUnmapped,
			Note:   "Not covered by the migration rules. Report it (see the porting guide).",
		}, true
	}
	return Rule{}, false
}

// rules are the migration rules for both source SDKs. A plugin on plugin SDK v0 often uses
// grafana-app-sdk too, for kinds and clients, so one migration moves both.
var rules = newRules()

func newRules() *source {
	packages, symbols := appSDKRules()
	for _, list := range [][]Rule{packages, symbols} {
		for i, r := range list {
			if strings.HasPrefix(r.Guide, "#") {
				list[i].Guide = appSDKGuide + r.Guide
			}
		}
	}
	v0Packages, v0Symbols := v0Rules()
	s := &source{
		packages: slices.Concat(packages, v0Packages),
		symbols:  make(map[string]Rule, len(symbols)+len(v0Symbols)),
		// Packages of either SDK without a rule are reported as not covered.
		owns: func(path string) bool { return isAppSDK(path) || isV0(path) },
	}
	for _, r := range slices.Concat(symbols, v0Symbols) {
		s.symbols[r.Name] = r
	}
	return s
}

// appSDKRules returns the rules for grafana-app-sdk.
func appSDKRules() (packages, symbols []Rule) {
	const p = appSDKPath
	moved := func(name, to, guide string) Rule {
		return Rule{Name: p + name, To: v3Path + to, Action: ActionMove, Guide: guide}
	}
	rule := func(name string, action Action, note, guide string) Rule {
		return Rule{Name: name, Action: action, Note: note, Guide: guide}
	}
	rewrite := func(name, to string) Rule {
		return Rule{Name: name, To: to, Action: ActionRewrite, Guide: "#objects-and-metadata"}
	}
	// field rewrites a call of a method without arguments as a read of the v3 field to.
	field := func(name, to string) Rule {
		return Rule{Name: name, To: "." + to, Action: ActionRewrite, Note: "A field of v3's `resource.Kind`.", Guide: "#objects-and-metadata"}
	}
	// each is a rule for each name in package pkg.
	each := func(pkg string, action Action, note, guide string, names ...string) []Rule {
		out := make([]Rule, 0, len(names))
		for _, n := range names {
			out = append(out, rule(p+"/"+pkg+"."+n, action, note, guide))
		}
		return out
	}
	symbolMove := func(name, to, guide string) Rule {
		return Rule{Name: p + name, To: v3Path + to, Action: ActionMove, Guide: guide}
	}
	const (
		noEvents    = "Native v3 delivers no resource events yet. Retain existing watchers with app-sdk plugin.Run, or appadapter.Runnable around the configured App runner in v3 RunOpts.Runnables. This keeps app-sdk dependencies and watch clients. For a fully native port, leave it unwired with TODO(resourcebus) and record what the app loses."
		noOperator  = "The app runs its own operator or informers, which v3 does not have."
		restConfig  = "Build the client for Grafana with `grafanaclient.New`: v3 needs no `rest.Config`."
		noApp       = "Build dependencies and handlers in `Configure` and call `plugin.Run(Configure)`."
		noCodec     = "Objects are always JSON: use `resource.ReadJSON` and `resource.WriteJSON`."
		noStore     = "Use the generated `<Kind>Client` or `resourceclient.Client`."
		noAdmission = "Move a check or default that depends only on the object to a Risor rule in the kind's `hooks` " +
			"(`mutation`, `validation`), which Grafana runs without calling the plugin. Serve the rest from `RunOpts.Handlers.Admission`: " +
			"a `pluginproto.AdmissionServiceServer`, whose `AdmissionReview` reads the object as JSON and returns whether it is allowed, with the mutated object. migrate writes one for the kinds " +
			"whose hooks plugin.cue declares with engine `plugin`, when their validators and mutators are functions or methods of the module."
		admissionRequest = "Admission takes a `pluginproto.AdmissionReviewRequest`: the operation, the kind, and the object and old object as JSON " +
			"(`GetObjectBytes`, `GetOldObjectBytes`). The caller is in the context: `types.AuthInfoFrom(ctx)`."
		mutatingResponse = "Return a `pluginproto.AdmissionReviewResponse` that is `Allowed`, with the whole mutated object as JSON in `ObjectBytes`."
		routeHandler     = "Serve routes from an `http.Handler` and read the call with `routes.RequestFromContext(ctx)`, " +
			"or implement the interfaces that `config.codegen.goServerEnabled` generates for CUE routes."
		routeMap = "Declare the routes in plugin.cue, enable `config.codegen.goServerEnabled`, and implement the generated interfaces. " +
			"Register them on an `http.ServeMux` with the generated `Register…Routes`, and set `RunOpts.Handlers.CallRoute` to `routes.NewHandler(mux)`. " +
			"Routes that only read and write the app's own kinds can go: Grafana serves the kinds under `/apis/<group>/<version>/`."
		accessor   = "Use the `metav1.Object` methods, `resource.IdentifierOf` or `resource.FullIdentifierOf`, or `resource.Accessor(obj)`."
		tracer     = "Removed: `plugin.Run` sets up tracing. Use `otel.Tracer(name)`."
		kubeConfig = "Call `grafanaclient.New`, then `resourceclient.NewClientRegistry`."
		buildGen   = "Call `grafanaclient.New`, then `resourceclient.NewClientRegistry`. `migrate` does this for `x := plugin.BuildClientGenerator(…)`, " +
			"and for the call given to the app's own function, in a function that returns an error, and keeps `x` only for the uses that must stay app-sdk's."
		customRoute = "Serve routes with `routes.NewHandler` in `RunOpts.Handlers.CallRoute`. Read the call with `routes.RequestFromContext(ctx)`. " +
			"For CUE routes, enable `config.codegen.goServerEnabled` and implement the generated interfaces. " +
			"For go-restful services, name their package in the version's `goRestful`, which generates their OpenAPI."
		runners     = "Register background tasks in `RunOpts.Runnables`: each is a `plugin.Runnable` (`Target`, `Run`, `HealthCheck`), and `plugin.Run` owns their lifecycle. Declare each target and description in `Manifest.Runnables`; Target names use 1-15 lowercase letters, digits or hyphens, starting and ending with a letter or digit; all and none are reserved."
		manifestLoc = "Load the whole PluginManifest with manifestio.Load or manifestio.Read, or use generated PluginManifest(). API groups are manifest.GroupDefinition values in Manifest.APIs."
		annotations = "Use `resource.Accessor(obj)` and the `resource.AnnoKey…` constants."
		noCRDs      = "CRDs are not in v3."
		idToken     = "Removed: the caller is in the context (`types.AuthInfoFrom(ctx)`), and `grafanaclient` exchanges tokens for outgoing calls."
	)

	packages = []Rule{
		moved("/app", "/manifest", "#imports"),
		rule(p+"/app/appmanifest/v1alpha1", ActionMissing, "AppManifest `v1alpha1` is not in v3. Use `v1alpha2`.", "#not-in-v3"),
		rule(p+"/app/appmanifest/v1alpha2", ActionManual, "AppManifest wire types remain in app-sdk. Use manifest --app-manifest to import legacy JSON into plugin.api.json, or app-sdk/app/pluginmanifest for programmatic conversion.", "#api-definitions-and-legacy-manifests"),
		rule(p+"/app/manifestdata", ActionManual, "The SDK no longer declares the legacy AppManifest resource. Use your plugin’s generated PluginManifest; use manifest --app-manifest to import legacy JSON.", "#api-definitions-and-legacy-manifests"),
		rule(p+"/codegen/...", ActionManual, "Generate code with the v3 CLI, `github.com/grafana/grafana-plugin-sdk-go/tools/v3/cmd/grafana-plugin-sdk`.", "#kinds-and-code-generation"),
		rule(p+"/cmd/...", ActionManual, "Generate code with the v3 CLI, `github.com/grafana/grafana-plugin-sdk-go/tools/v3/cmd/grafana-plugin-sdk`.", "#kinds-and-code-generation"),
		rule(p+"/health", ActionManual, "Set `RunOpts.Handlers.CheckHealth`, and give each runner a `HealthCheck`.", "#background-work-and-health"),
		moved("/k8s", "/resourceclient", "#resource-clients"),
		rule(p+"/k8s/cache", ActionStay, "Informer caches are not in v3.", "#not-in-v3"),
		moved("/logging", "/logging", "#imports"),
		moved("/metrics", "/metrics", "#imports"),
		rule(p+"/operator/...", ActionDrop, "Watchers and reconcilers: "+noEvents, "#not-in-v3"),
		moved("/plugin", "/plugin", "#imports"),
		rule(p+"/plugin/appadapter", ActionKeep, "app-sdk's adapters serve app-sdk code on v3, and keep app-sdk in the plugin. "+
			"Use them only for what v3 does not have yet, such as watchers and reconcilers (`Runnable`), and port the rest to v3 handlers and runnables.", "#background-work-and-health"),
		moved("/plugin/genproto/grafana/plugin/v3", "/genproto/v3/plugin", "#imports"),
		rule(p+"/plugin/httpadapter", ActionMissing, "Serve the `http.Handler` as a route with `routes.NewHandler`.", "#not-in-v3"),
		// Earlier app-sdk versions served an app's routes over plugin SDK v0's CallResource.
		rule(p+"/plugin/router", ActionMissing, "Serve the routes from an `http.ServeMux` with `routes.NewHandler` in `RunOpts.Handlers.CallRoute`. "+
			"Routes that only read and write the app's own kinds can go: Grafana serves the kinds under `/apis/<group>/<version>/`.", "#routes-and-admission"),
		rule(p+"/plugin/kubeconfig", ActionMissing, "The settings carry no kubeconfig in v3. Call `grafanaclient.New`, then `resourceclient.NewClientRegistry`.", "#resource-clients"),
		moved("/resource", "/resource", "#objects-and-metadata"),
		rule(p+"/resourcebus/...", ActionMissing, noEvents, "#not-in-v3"),
		moved("/routes", "/routes", "#imports"),
		moved("/searchfields", "/searchfields", "#imports"),
		rule(p+"/simple", ActionManual, noApp, "#what-changes"),
		rule(p+"/simple.NewApp", ActionManual, "`migrate` rewrites a function with the results `(app.App, error)` that returns "+
			"`simple.NewApp(simple.AppConfig{…})` to return `plugin.RunOpts`: the `Handler` goes to `routes.NewHandler` and runnables to `RunOpts.Runnables`, "+
			"and validators, mutators and route maps stay, unused, with notes on their v3 handlers. Elsewhere, build the `plugin.Handlers` by hand. "+
			noApp, "#app-wiring"),
		rule("k8s.io/client-go/...", ActionStay, "v3 has no Kubernetes client: calls to Grafana go through `resourceclient` over plain HTTP.", "#not-in-v3"),
		rule("k8s.io/client-go/rest", ActionManual, restConfig, "#imports"),
		rule("k8s.io/client-go/tools/clientcmd", ActionManual, restConfig, "#imports"),
		rule("sigs.k8s.io/controller-runtime/...", ActionStay, "Controllers and operators are not in v3.", "#not-in-v3"),
		rule("k8s.io/apiextensions-apiserver/...", ActionStay, "CRDs are not in v3.", "#not-in-v3"),
	}

	symbols = []Rule{
		// Resource events: the app moves only if it can do without them.
		rule(p+"/simple.AppManagedKind.Watcher", ActionDrop, noEvents, "#not-in-v3"),
		rule(p+"/simple.AppManagedKind.Reconciler", ActionDrop, noEvents, "#not-in-v3"),
		rule(p+"/simple.AppUnmanagedKind", ActionDrop, noEvents, "#not-in-v3"),
		rule(p+"/simple.AppInformerConfig", ActionDrop, noEvents, "#not-in-v3"),
		rule(p+"/simple.InformerSupplier", ActionDrop, noEvents, "#not-in-v3"),
		rule(p+"/resource.Client.GetInto", ActionManual, "Use `Get` and take the returned result. Drop the destination argument.", "#resource-clients"),
		rule(p+"/resource.Client.CreateInto", ActionManual, "Use `Create` and take the returned result. Drop the destination argument.", "#resource-clients"),
		rule(p+"/resource.Client.UpdateInto", ActionManual, "Use `Update` and take the returned result. Drop the destination argument.", "#resource-clients"),
		rule(p+"/resource.Client.PatchInto", ActionManual, "Use `Patch` and take the returned result. Drop the destination argument.", "#resource-clients"),
		rule(p+"/resource.Client.ListInto", ActionManual, "Use `List` and take the returned result. Drop the destination argument.", "#resource-clients"),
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
		rule(p+"/app.Permissions", ActionManual, "Move permissions into PluginManifest.Access and role declarations into PluginManifest.Roles.Declare, with explicit groups.", "#api-definitions-and-legacy-manifests"),
		rule(p+"/app.ManifestRole", ActionManual, "Move permissions into PluginManifest.Access and role declarations into PluginManifest.Roles.Declare, with explicit groups.", "#api-definitions-and-legacy-manifests"),
		rule(p+"/app.ManifestRoleKind", ActionManual, "Move permissions into PluginManifest.Access and role declarations into PluginManifest.Roles.Declare, with explicit groups.", "#api-definitions-and-legacy-manifests"),
		rule(p+"/app.ManifestVersion", ActionManual, "Use manifest.VersionDefinition. Put routes under OpenAPI and each schema in KindDefinition.Versions.", "#api-definitions-and-legacy-manifests"),
		rule(p+"/app.ResolvedKind", ActionManual, "Read kind := group.Kinds[name] and kind.Versions[version] directly.", "#api-definitions-and-legacy-manifests"),
		rule(p+"/app.ManifestVersionKindExtensions", ActionManual, "Move provisioning and UI to manifest.KindDefinition.Capabilities.", "#api-definitions-and-legacy-manifests"),
		rule(p+"/app.ManifestVersionKind", ActionManual, "Use manifest.KindDefinition.Capabilities for shared settings and manifest.VersionedKindDefinition for schemas and field mappings.", "#api-definitions-and-legacy-manifests"),
		symbolMove("/app.VersionSchema", "/manifest.RawSchema", "#api-definitions-and-legacy-manifests"),
		symbolMove("/app.VersionSchemaFromMap", "/manifest.RawSchemaFromMap", "#api-definitions-and-legacy-manifests"),
		symbolMove("/app.ManifestKindNamingStrategy", "/manifest.NamingStrategy", "#api-definitions-and-legacy-manifests"),
		symbolMove("/app.ManifestKindNamingStrategyOwner", "/manifest.OwnerNamingStrategy", "#api-definitions-and-legacy-manifests"),
		symbolMove("/app.ManifestResourceEmbed", "/manifest.ResourceEmbed", "#api-definitions-and-legacy-manifests"),
		symbolMove("/app.ManifestRoleBindings", "/manifest.RoleBindings", "#api-definitions-and-legacy-manifests"),
		symbolMove("/app.ManifestRolePermissionSetAdmin", "/manifest.PermissionSetAdmin", "#api-definitions-and-legacy-manifests"),
		symbolMove("/app.ManifestRolePermissionSetEditor", "/manifest.PermissionSetEditor", "#api-definitions-and-legacy-manifests"),
		symbolMove("/app.ManifestRolePermissionSetViewer", "/manifest.PermissionSetViewer", "#api-definitions-and-legacy-manifests"),
		symbolMove("/app.ManifestVersionKindAdditionalPrinterColumn", "/manifest.AdditionalPrinterColumn", "#api-definitions-and-legacy-manifests"),
		symbolMove("/app.ManifestVersionKindEmbed", "/manifest.Embed", "#api-definitions-and-legacy-manifests"),
		symbolMove("/app.ManifestVersionKindEmbedField", "/manifest.EmbedField", "#api-definitions-and-legacy-manifests"),
		symbolMove("/app.ManifestVersionKindHealth", "/manifest.Health", "#api-definitions-and-legacy-manifests"),
		symbolMove("/app.ManifestVersionKindProvisioning", "/manifest.Provisioning", "#api-definitions-and-legacy-manifests"),
		symbolMove("/app.ManifestVersionKindQuery", "/manifest.Query", "#api-definitions-and-legacy-manifests"),
		symbolMove("/app.ManifestVersionKindSearch", "/manifest.Search", "#api-definitions-and-legacy-manifests"),
		symbolMove("/app.ManifestVersionKindSearchField", "/manifest.SearchField", "#api-definitions-and-legacy-manifests"),
		symbolMove("/app.ManifestVersionKindSecureValue", "/manifest.SecureValue", "#api-definitions-and-legacy-manifests"),
		symbolMove("/app.ManifestVersionKindStorage", "/manifest.Storage", "#api-definitions-and-legacy-manifests"),
		symbolMove("/app.ManifestVersionKindUI", "/manifest.UI", "#api-definitions-and-legacy-manifests"),
		symbolMove("/app.ManifestVersionOpenAPIComponents", "/manifest.OpenAPIComponents", "#api-definitions-and-legacy-manifests"),
		symbolMove("/app.ManifestVersionOpenAPI", "/manifest.VersionOpenAPI", "#api-definitions-and-legacy-manifests"),
		rule(p+"/app.ManifestVersionRoutes", ActionManual, "Use manifest.VersionDefinition.OpenAPI for version routes and reusable components. Keep object routes in manifest.VersionedKindDefinition.Routes. Use version.ResolvedPaths(group.Kinds) for the combined paths.", "#api-definitions-and-legacy-manifests"),
		rule(p+"/app.ManifestOperatorInfo", ActionStay, noOperator, "#not-in-v3"),
		rule(p+"/app.ManifestOperatorWebhookProperties", ActionStay, noOperator, "#not-in-v3"),
		rule(p+"/app.ManifestKind", ActionManual, "Use manifest.KindDefinition in GroupDefinition.Kinds and manifest.VersionedKindDefinition in KindDefinition.Versions, keyed by version.", "#api-definitions-and-legacy-manifests"),
		rule(p+"/app.ManifestKindVersion", ActionManual, "Use manifest.KindDefinition in GroupDefinition.Kinds and manifest.VersionedKindDefinition in KindDefinition.Versions, keyed by version.", "#api-definitions-and-legacy-manifests"),
		rule(p+"/app.ManifestData", ActionManual, "Use manifest.GroupDefinition for API data; move roles and bindings into PluginManifest.Roles.Declare and .Bindings, and extra permissions into Access.Kinds and .Delegated with explicit groups.", "#api-definitions-and-legacy-manifests"),
		rule(p+"/app.OpenAPIExtensionAuthzSubresource", ActionManual, "Remove the extension. Declared checks use only the resource and verb.", "#routes-and-admission"),
		rule(p+"/routes.ExtensionAuthzSubresource", ActionManual, "Remove the extension. Declared checks use only the resource and verb.", "#routes-and-admission"),
		rule(p+"/app.ManifestRole.Routes", ActionManual, "Declare the route authz resource and verb. Grant matching kind permissions.", "#api-definitions-and-legacy-manifests"),
		rule(p+"/app.ManifestRoleBindings.Additional", ActionManual, "Additional role bindings are deferred; only viewer, editor and admin bindings are supported.", "#api-definitions-and-legacy-manifests"),
		rule(p+"/app.Manifest", ActionManual, manifestLoc, "#api-definitions-and-legacy-manifests"),
		rule(p+"/app.NewEmbeddedManifest", ActionManual, manifestLoc, "#api-definitions-and-legacy-manifests"),
		rule(p+"/app.Config", ActionManual, noApp, "#imports"),
		rule(p+"/app.Provider", ActionManual, noApp, "#imports"),
		rule(p+"/app.App", ActionManual, noApp, "#imports"),
		rule(p+"/app.NewAPIServerManifest", ActionManual, "Load the whole PluginManifest with manifestio.Load or manifestio.Read.", "#imports"),
		rule(p+"/app.NewOnDiskManifest", ActionManual, "Load the whole PluginManifest with manifestio.Load or manifestio.Read.", "#imports"),
		rule(p+"/app.ManifestLocation", ActionManual, "Load the whole PluginManifest; per-group manifest wrappers are removed.", "#imports"),
		rule(p+"/app.SpecificConfig", ActionManual, "Declare the app's process settings in `plugin.config` in plugin.cue, or as a Go struct, and take that type in `Configure`: `plugin.Run(Configure)` loads and validates them first. Settings read with `os.Getenv` move there too, under `GF_PLUGIN_APP_<FIELD_PATH>` names; list the old variable in the field's `legacyEnvVar` tag to keep reading it.", "#process-settings"),
		rule(p+"/app.ErrNotImplemented", ActionManual, "Removed: leave the handler unset in `RunOpts.Handlers`.", "#what-changes"),
		rule(p+"/app.GetCRDOpenAPISchema", ActionMissing, noCRDs, "#not-in-v3"),
		rule(p+"/app.ManifestLocationFilePath", ActionManual, manifestLoc, "#imports"),
		rule(p+"/app.ManifestLocationType", ActionManual, manifestLoc, "#imports"),
		rule(p+"/plugin.WithKubeConfig", ActionManual, kubeConfig, "#imports"),
		rule(p+"/plugin.WithClientGenerator", ActionManual, kubeConfig, "#imports"),
		rule(p+"/plugin.BuildClientGenerator", ActionManual, buildGen, "#resource-clients"),
		rule(p+"/plugin.BuildKubeConfig", ActionManual, kubeConfig, "#imports"),
		rule(p+"/plugin.BuildKubeConfigWithOptions", ActionManual, kubeConfig, "#imports"),
		rule(p+"/plugin.KubeConfigOptions", ActionManual, kubeConfig, "#imports"),
		rule(p+"/plugin.WithPluginID", ActionManual, "Set the required ID in `RunOpts.Manifest` (`manifest.PluginManifest`). Use `manifestdata.PluginManifest()` or load plugin.api.json with `manifestio.Load` or `manifestio.Read`.", "#background-work-and-health"),
		rule(p+"/plugin.Run", ActionManual, "Call `plugin.Run(Configure)`, where `Configure` takes a generated or hand-written config struct or `plugin.StandardConfig` and returns `(plugin.RunOpts, error)`. Set `RunOpts.Manifest` from `manifestdata.PluginManifest()` or load the JSON manifest. Use `WithPartialRoutes(report)` when loading to omit invalid routes with diagnostics. Set Server true for handlers and match Runnables to the declared tasks.", "#what-changes"),
		{Name: p + "/k8s.ParseKubernetesError", To: v3Path + "/resourceclient.ParseAPIError", Action: ActionMove, Guide: "#resource-clients"},
		rule(p+"/k8s.NewClientRegistry", ActionManual, "Pass the client from `grafanaclient.New`: `resourceclient.NewClientRegistry(client, resourceclient.DefaultClientConfig())`.", "#resource-clients"),
		rule(p+"/plugin.RunOption", ActionManual, "Plugin configuration is in `plugin.RunOpts`, returned by `Configure`. Launch target selection uses `plugin.WithTargets(...)`, passed to `plugin.Run` or `opts.Run`.", "#what-changes"),
		rule(p+"/plugin.EnvVarTarget", ActionManual, "Pass `plugin.WithTargets(...)` to `plugin.Run` or `opts.Run`, or set `GF_APP_TARGET` (`env.AppTarget`).", "#background-work-and-health"),
		symbolMove("/plugin.TokenExchangeAudiences", "/manifest.TokenExchangeAudiences", "#imports"),
		rule(p+"/plugin.NewLogger", ActionManual, "Removed. The default logger writes plugin JSON under go-plugin and slog text otherwise.", "#imports"),
		rule(p+"/plugin.PluginLogger", ActionManual, "Removed. The default logger writes plugin JSON under go-plugin and slog text otherwise.", "#imports"),
		rule(p+"/plugin.WithAppFunc", ActionManual, "Move the v2 handlers to routes and a v3 health check.", "#imports"),
		rule(p+"/plugin.WithManageOpts", ActionManual, "Move the v2 handlers to routes and a v3 health check.", "#imports"),
		rule(p+"/simple.SetTraceProvider", ActionManual, tracer, "#imports"),
		rule(p+"/k8s.SetTracer", ActionManual, tracer, "#imports"),
	}
	symbols = append(symbols, each("metrics", ActionManual, "Register collectors with `metrics.Register` on `prometheus.DefaultRegisterer`.", "#imports",
		"Provider", "Exporter", "ExporterConfig")...)
	symbols = append(symbols, each("k8s", ActionManual, noteDeclareConversions, "#conversions", "Converter", "RawKind")...)
	symbols = append(symbols, each("app", ActionManual, noteDeclareConversions, "#conversions", "ConversionRequest", "RawObject")...)

	symbols = append(symbols, each("app", ActionManual, "Declare mutation and validation under plugin.apis.<group>.kinds.<Kind>.hooks in CUE, or use manifest.AdmissionHook on manifest.KindDefinition.Hooks.", "#routes-and-admission",
		"AdmissionCapabilities", "MutationCapability", "ValidationCapability")...)
	// Routes.
	symbols = append(symbols, rule(p+"/app.RouteHandlerProvider", ActionManual, customRoute, "#what-changes"))
	symbols = append(symbols, each("app", ActionManual, routeHandler, "#routes-and-admission",
		"CustomRouteRequest", "CustomRouteResponseWriter")...)
	symbols = append(symbols,
		rule(p+"/simple.AppManagedKind.CustomRoutes", ActionManual, routeMap, "#routes-and-admission"),
		rule(p+"/simple.AppConfig.VersionedCustomRoutes", ActionManual, routeMap, "#routes-and-admission"))
	symbols = append(symbols, each("k8s", ActionManual, customRoute, "#what-changes",
		"CustomRouteHandler", "NewCustomRouteHandler", "CustomRouteHandlerConfig")...)
	symbols = append(symbols, rule(p+"/k8s.CustomRouteCaller", ActionManual, "Use the generated client's route methods, or `resourceclient.CustomRouteClient`.", "#resource-clients"))
	symbols = append(symbols, each("resource", ActionManual,
		"Read the call with `routes.RequestFromContext(ctx)`, or take the parameters of the interface `goServerEnabled` generates.", "#routes-and-admission",
		"RouteRequestInfo", "WithRouteRequestInfo", "RouteRequestInfoFrom")...)

	// Runners.
	symbols = append(symbols, each("app", ActionManual, runners, "#background-work-and-health",
		"Runnable", "MultiRunner", "NewMultiRunner", "SingletonRunner", "NewSingletonRunner", "DynamicMultiRunner", "NewDynamicMultiRunner",
		"NamedRunnerProvider", "RunnableCollectorDefaultErrorHandler", "ErrOtherRunStopped", "ErrRunnerExitTimeout")...)

	// Connecting to Grafana.
	symbols = append(symbols, each("k8s", ActionManual, idToken, "#background-work-and-health",
		"ContextWithIDToken", "IDTokenFromContext")...)
	symbols = append(symbols, each("k8s", ActionManual, kubeConfig, "#imports",
		"NewTokenExchangeRestConfig", "NewTokenExchangeRemoteRestConfig", "RemoteRestConfig", "TokenExchangeCredentials",
		"RemoteServiceTarget", "TLSConfig", "NewClientWithRESTInterface")...)

	// Kind metadata and factories.
	symbols = append(symbols, each("resource", ActionManual,
		"Use the generated `<Kind>Kind()` or a `resource.Kind` literal with explicit `Resource`, `NewObject` and `NewList`. Set `ClusterScoped: true` for cluster resources.", "#objects-and-metadata",
		"Schema", "SimpleSchema", "SimpleSchemaOption", "NewSimpleSchema", "WithKind", "WithScope", "WithPlural", "WithResource", "WithSelectableFields", "SchemaScope", "NamespacedScope", "ClusterScope", "Kind.Schema", "Kind.ZeroValue", "Kind.ZeroListValue")...)
	// v3's resource.Kind has fields where app-sdk's Schema has methods.
	for _, typ := range []string{"Schema", "SimpleSchema"} {
		for method, f := range map[string]string{"Group": "Group", "Version": "Version", "Kind": "Kind", "Plural": "Resource"} {
			symbols = append(symbols, field(p+"/resource."+typ+"."+method, f))
		}
	}
	symbols = append(symbols, each("resource", ActionManual,
		"Use a generated object or `resource.TypedSpecStatusObject`. Pass native objects directly to `resource.Accessor`.", "#objects-and-metadata",
		"TypedObject", "UnstructuredWrapper", "NewUnstructuredWrapper", "WrappedObject", "WrappedObjectType", "NewWrappedObject")...)
	symbols = append(symbols, each("resource", ActionManual, noCodec, "#objects-and-metadata", "WireFormat", "WireFormatUnknown", "WireFormatJSON")...)
	symbols = append(symbols, each("resource", ActionManual, "Use a slice of `resource.Kind`.", "#what-changes",
		"SchemaGroup", "SimpleSchemaGroup", "NewSimpleSchemaGroup", "KindCollection")...)
	symbols = append(symbols, each("resource", ActionManual, accessor, "#objects-and-metadata",
		"StaticMetadata", "CommonMetadata", "ObjectMetadataOption")...)
	symbols = append(symbols, each("resource", ActionManual, annotations, "#objects-and-metadata",
		"AnnotationPrefix", "AnnotationUpdateTimestamp", "ReadGrafanaAnnotation", "WriteGrafanaAnnotation",
		"GetGrafanaAnnotationField", "SanitizeAnnotationFieldName", "ErrAnnotationMissing")...)
	symbols = append(symbols, each("resource", ActionManual, `Use the subresource's name as a string, such as "status".`, "#objects-and-metadata",
		"SubresourceName", "MapSubresourceCatalog")...)
	symbols = append(symbols, each("resource", ActionDrop, "The clients have no `Watch`. "+noEvents, "#not-in-v3",
		"WatchEvent", "WatchOptions", "WatchResponse")...)
	symbols = append(symbols, each("resource", ActionManual, noStore, "#objects-and-metadata",
		"StoreListOptions", "SimpleStoreMetadata", "SimpleStoreObject")...)
	symbols = append(symbols, each("k8s", ActionMissing, noCRDs, "#not-in-v3",
		"NewManager", "ResourceManager", "CustomResourceDefinition", "CustomResourceDefinitionSpec")...)
	symbols = append(symbols, rule(p+"/resource.RegisterSchemaOptions", ActionMissing, noCRDs, "#not-in-v3"))

	symbols = append(symbols, []Rule{

		// Generated app-sdk manifest type associations are not used by Grafana Router.
		rule(p+"/app/manifestdata.GoTypeAssociator", ActionManual, "Regenerate manifests and use PluginManifest(); Grafana Router does not need Go type associations.", "#manifest-type-associations"),
		rule(p+"/app/manifestdata.NewGoTypeAssociator", ActionManual, "Use PluginManifest() for registration and generated kind helpers directly.", "#manifest-type-associations"),

		// Admission.
		rule(p+"/resource.AdmissionRequest", ActionManual, admissionRequest, "#routes-and-admission"),
		rule(p+"/app.AdmissionRequest", ActionManual, admissionRequest, "#routes-and-admission"),
		rule(p+"/resource.MutatingResponse", ActionManual, mutatingResponse, "#routes-and-admission"),
		rule(p+"/app.MutatingResponse", ActionManual, mutatingResponse, "#routes-and-admission"),
		rule(p+"/simple.AppManagedKind.Validator", ActionManual, "Port its `ValidateFunc`. "+noAdmission, "#routes-and-admission"),
		rule(p+"/simple.AppManagedKind.Mutator", ActionManual, "Port its `MutateFunc`. "+noAdmission, "#routes-and-admission"),
		rule(p+"/simple.Validator", ActionManual, "Port its `ValidateFunc`. "+noAdmission, "#routes-and-admission"),
		rule(p+"/simple.Mutator", ActionManual, "Port its `MutateFunc`. "+noAdmission, "#routes-and-admission"),
		rule(p+"/simple.KindValidator", ActionManual, "Port the `Validate` method. "+noAdmission, "#routes-and-admission"),
		rule(p+"/simple.KindMutator", ActionManual, "Port the `Mutate` method. "+noAdmission, "#routes-and-admission"),
		rule(p+"/resource.ValidatingAdmissionController", ActionManual, noAdmission, "#routes-and-admission"),
		rule(p+"/resource.MutatingAdmissionController", ActionManual, noAdmission, "#routes-and-admission"),
		rule(p+"/resource.SimpleValidatingAdmissionController", ActionManual, noAdmission, "#routes-and-admission"),
		rule(p+"/resource.SimpleMutatingAdmissionController", ActionManual, noAdmission, "#routes-and-admission"),
	}...)
	symbols = append(symbols, each("resource", ActionManual,
		"Use the request's `GetOperation()`: `pluginproto.AdmissionReviewRequest_OPERATION_CREATE`, `_UPDATE` or `_DELETE`.", "#routes-and-admission",
		"AdmissionAction", "AdmissionActionCreate", "AdmissionActionUpdate", "AdmissionActionDelete", "AdmissionActionConnect")...)
	symbols = append(symbols, rule(p+"/resource.AdmissionUserInfo", ActionManual,
		"The caller is in the context: `types.AuthInfoFrom(ctx)`.", "#routes-and-admission"))
	symbols = append(symbols, rule(p+"/resource.AdmissionError", ActionManual,
		"Deny the request with an `AdmissionReviewResponse` whose `Error` is a `pluginproto.StatusResult` with the status code and reason.", "#routes-and-admission"))
	symbols = append(symbols, each("app", ActionManual, noAdmission, "#routes-and-admission",
		"ValidatingAdmissionController", "MutatingAdmissionController")...)
	symbols = append(symbols, each("k8s", ActionManual, noAdmission, "#imports",
		"NewWebhookServer", "WebhookServer", "WebhookServerConfig", "WebhookHandler", "WebhookHandlerConfig", "ConfigureWebhookHandler",
		"OpinionatedMutatingAdmissionController", "OpinionatedValidatingAdmissionController", "SimpleAdmissionError", "ManifestRequiresWebhooks")...)

	symbols = append(symbols, []Rule{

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

		// Object metadata, on generated kinds as well as app-sdk's own types. Both are a
		// metav1.Object in v3.
		rewrite("*.GetStaticMetadata().Name", "obj.GetName()"),
		rewrite("*.GetStaticMetadata().Namespace", "obj.GetNamespace()"),
		rewrite("*.GetStaticMetadata().Identifier().Name", "obj.GetName()"),
		rewrite("*.GetStaticMetadata().Identifier().Namespace", "obj.GetNamespace()"),
		rewrite("*.GetStaticMetadata().Identifier()", "resource.IdentifierOf(obj)"),
		rewrite("*.GetStaticMetadata().FullIdentifier()", "resource.FullIdentifierOf(obj)"),
		rewrite("*.GetStaticMetadata().Group", "resource.FullIdentifierOf(obj).Group"),
		rewrite("*.GetStaticMetadata().Version", "resource.FullIdentifierOf(obj).Version"),
		rewrite("*.GetStaticMetadata().Kind", "resource.FullIdentifierOf(obj).Kind"),
		rule("*.GetStaticMetadata", ActionManual, accessor, "#objects-and-metadata"),
		rule("*.SetStaticMetadata", ActionManual, "Use `SetName`, `SetNamespace` and `SetGroupVersionKind` on the typed object.", "#objects-and-metadata"),
		rule("*.GetCommonMetadata", ActionManual, accessor, "#objects-and-metadata"),
		rule("*.SetCommonMetadata", ActionManual, accessor, "#objects-and-metadata"),
	}...)

	return packages, symbols
}
