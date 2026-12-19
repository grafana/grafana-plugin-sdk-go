package cuekind

import (
	"list"
	"strings"
	"struct"
	"time"
)

// _kubeObjectMetadata is metadata found in a kubernetes object's metadata field.
// It is not exhaustive and only includes fields which may be relevant to a kind's implementation,
// As it is also intended to be generic enough to function with any API Server.
_kubeObjectMetadata: {
	uid:                string
	creationTimestamp:  string & time.Time
	deletionTimestamp?: string & time.Time
	finalizers: [...string]
	resourceVersion: string
	generation:      int64
	labels: {
		[string]: string
	}
}

#KindsConfig: {
	// Kind go package grouping.
	// Allowed values are "group" and "kind". Dictates the packaging of go kinds, where "group" places all kinds
	// with the same group in the same package, and "kind" creates separate packages per kind
	// (packaging will always end with the version).
	grouping: "group" | *"kind"
}

#DefinitionsConfig: {
	// Whether to generate plugin.api.json, containing all versioned API manifests.
	genManifest: bool | *true
	// Default directory for plugin.api.json.
	// Only applicable if genManifest is true.
	path: string | *"definitions"
	// Legacy encoding setting; plugin.api.json is always JSON.
	// Allowed values are "json" and "yaml"
	encoding: *"json" | "yaml"
	// Legacy setting retained for an actionable error; use pluginManifestPath.
	manifestFileName: string | *""
	// Output JSON path for a single PluginManifest. Empty uses <path>/plugin.api.json.
	pluginManifestPath: string | *""
	// Whether to include kind schemas in the generated API definition.
	// Set this to false to exclude schemas (for example, when working around recursive type limitations).
	manifestSchemas: bool | *true
}

#CodegenConfig: {
	// Whether to generate go code.
	// Set this to false for frontend-only apps which have no go module: when false, no go files
	// are generated, and neither a go.mod nor the `go` binary is required to run codegen.
	// TypeScript and PluginManifest JSON generation are unaffected.
	goEnabled: bool | *true
	// Whether to generate TypeScript for this plugin.
	tsEnabled: bool | *true
	// Module name found in go.mod.
	// If absent it will be inferred from ./go.mod.
	goModule: string | *""
	// Relative path for generated Go code from the Go module root.
	// It only needs to be present if goGenPath is an absolute path, or is not a relative path from the module root.
	goModGenPath: string | *""
	// Path to directory where generated Go code will reside.
	goGenPath: string | *"pkg/apis/"
	// Path to directory where generated TypeScript code will reside.
	tsGenPath: string | *"plugin/src/generated/"
	// Whether to run post-processing on generated files after they are written to disk.
	// Post-processing includes code generation based on +k8s comments on types.
	// This can fail if dependencies required by the generated code are absent from go.mod.
	enableK8sPostProcessing: bool | *false
	// Generate operator state code.
	enableOperatorStatusGeneration: bool | *true
}

Config: {
	definitions: #DefinitionsConfig
	codegen:     #CodegenConfig
	kinds:       #KindsConfig
	// Selectors for PluginManifest roots. AppManifest roots are not accepted.
	manifestSelectors: [...string] | *["plugin"]
}

Schema: {
	// metadata is the Kubernetes object metadata (metav1.ObjectMeta in Go). Kinds cannot add fields to it:
	// keep plugin values in spec, or in annotations under the plugin's own keys.
	// Grafana keeps who created and updated an object, and when, in annotations
	// (grafana.app/createdBy, grafana.app/updatedBy, grafana.app/updatedTimestamp).
	metadata: close(_kubeObjectMetadata)

	spec: _

	// cuetsy is not happy creating spec with the MinFields constraint directly
	_specIsNonEmpty: spec & struct.MinFields(0)
}

SchemaWithOperatorState: Schema & {
	status: _ & {
		#OperatorState: {
			// lastEvaluation is the ResourceVersion last evaluated
			lastEvaluation: string
			// state describes the state of the lastEvaluation.
			// It is limited to three possible states for machine evaluation.
			state: "success" | "in_progress" | "failed"
			// descriptiveState is an optional more descriptive state field which has no requirements on format
			descriptiveState?: string
			// details contains any extra information that is operator-specific
			details?: {
				[string]: _
			}
		}

		// operatorStates is a map of operator ID to operator state evaluations.
		// Any operator which consumes this kind SHOULD add its state evaluation information to this field.
		operatorStates?: {
			[string]: #OperatorState
		}
		// additionalFields is reserved for future use
		additionalFields?: {
			[string]: _
		}
	}
}

#AdmissionCapability: {
	operations: [...string]
}
// #CustomRouteParam is a parameter of a route, described as OpenAPI's parameter object describes it:
// https://swagger.io/docs/specification/v3_0/describing-parameters/
#CustomRouteParam: {
	// name is the name of the parameter. A path parameter's name is a parameter in the route's path.
	name: =~"^[A-Za-z0-9][A-Za-z0-9_.-]*$"
	// in is where the parameter is.
	in: "path" | "query" | "header" | "cookie"
	// description documents the parameter in the generated OpenAPI.
	description?: string
	// required is whether the request has to carry the parameter. A path parameter always does, so it
	// cannot be false there; the others default to not required.
	required?: bool
	// deprecated marks the parameter as one that should no longer be used.
	deprecated?: bool
	// example is an example value for the parameter, which has to satisfy schema.
	example?: _
	// schema is the type of the parameter, such as int, or int | *10 for a default. It is a string
	// when it is not declared.
	schema?: _
}
#CustomRouteRequest: {
	// parameters are the parameters of the route. A parameter with in: "query" defines a query
	// parameter, so a route declares those here, or in query, and not both.
	parameters?: [...#CustomRouteParam]
	// query is the schema of the query parameters, whose fields are the parameters.
	// Deprecated: declare them in parameters, with in: "query".
	query?: _
	body?:  _
}
#CustomRouteResponse: _
#CustomRouteResponseMetadata: {
	typeMeta:   bool | *true
	listMeta:   bool | *false
	objectMeta: bool | *false
}
#CustomRoute: {
	// operationId identifies the route. It is the operationId of the generated OpenAPI operation,
	// so it must be unique among the routes of a version, and it names the generated Go types and
	// client method, so it should say what the route does (for example, addStar). A route must
	// declare it, or the deprecated name.
	operationId?: =~"^[A-Za-z][A-Za-z0-9_]*$"
	// name is the deprecated spelling of operationId, which wins when both are declared. It has to
	// start with a Kubernetes verb, which operationId does not.
	name?: =~"^(get|log|read|replace|patch|delete|deletecollection|watch|connect|proxy|list|create|patch)([A-Za-z0-9]+)$"
	summary?: string
	description?: string
	request:  #CustomRouteRequest
	response: #CustomRouteResponse
	// responseKind is the name of a kind in the same version whose resource the route returns, as the
	// standard Kubernetes calls for that kind do: it references the kind's schema instead of defining
	// a response, and the generated client returns the kind's Go type instead of a generated one. A
	// route that declares it does not declare a response.
	responseKind?: =~"^[A-Za-z][A-Za-z0-9]*$"
	// responseMetadata allows codegen to include kubernetes metadata in the generated response object.
	// It is also copied into the APIDefinition responseMetadata for use in kube-OpenAPI generation.
	responseMetadata: #CustomRouteResponseMetadata
	// extensions are all openAPI extensions that you wish to apply to this route.
	extensions: {
		[=~"^x-(.+)$"]: _
		"x-grafana-proxy"?: #ProxyTarget
	}
	// authz declares the authorization attributes which are checked for this route.
	// If present, each provided field is emitted as an openAPI extension on the route
	// (x-grafana-declared-authz-resource, x-grafana-declared-authz-subresource, x-grafana-declared-authz-verb).
	// If absent, no authz extensions are added to the route.
	authz?: #CustomRouteAuthz
	// allowMissingParent serves the route of an object even when no object is stored under its
	// name, which a route of an object does not do otherwise (it answers 404). It is for a name
	// the app answers itself, or whose object only exists once it is written. It is emitted as
	// the openAPI extension x-grafana-allow-missing-parent.
	allowMissingParent?: bool
	// longRunning declares that the route's requests may last as long as a watch, so the host's
	// request timeout does not end them. It is for a route that streams its response or waits for
	// longer than the timeout, which is 60 seconds in Grafana. Such a route should send its response
	// headers as soon as it starts, since a proxy in front of the host may bound how long it waits
	// for them. It is emitted as the openAPI extension x-grafana-long-running.
	longRunning?: bool
}
#ProxyTarget: {
	// The path and method come from the operation, not the proxy target.
	reqRole?: "" | "None" | "Viewer" | "Editor" | "Admin" | "none" | "viewer" | "editor" | "admin"
	reqAction?: string
	// An omitted URL uses the data source URL. Templates are evaluated at runtime.
	url?: string
	urlParams?: [...#ProxyNameContent]
	headers?: [...#ProxyNameContent]
	authType?: "" | "azure" | "gce" | "jwt"
	tokenAuth?: #ProxyTokenAuth
	jwtTokenAuth?: #ProxyTokenAuth
	body?: _
}
#ProxyNameContent: {
	name: string & strings.MinRunes(1)
	content: string
}
#ProxyTokenAuth: {
	url?: string
	scopes?: [...string]
	params?: [string]: string
}
#CustomRouteAuthz: {
	// resource is the resource the authz check is performed against.
	resource: string
	// subresource is the subresource the authz check is performed against, if applicable.
	subresource?: string
	// verb is the verb the authz check is performed with, if it differs from the one implied by the route's method.
	verb?: #CustomRouteAuthzVerb
}
// #CustomRouteAuthzVerb is the set of kubernetes verbs which an authz check can be performed with.
#CustomRouteAuthzVerb: "get" | "list" | "watch" | "create" | "update" | "patch" | "delete" | "deletecollection"
#CustomRoutePath:   string
#CustomRouteMethod: "GET" | "POST" | "PUT" | "DELETE" | "PATCH" | "*"
#CustomRouteCapability: {
	[#CustomRoutePath]: {
		[#CustomRouteMethod]: #CustomRoute
	}
}
#AdditionalPrinterColumns: {
	// name is a human readable name for the column.
	name: string
	// type is an OpenAPI type definition for this column.
	// See https://github.com/OAI/OpenAPI-Specification/blob/master/versions/2.0.md#data-types for details.
	type: string
	// format is an optional OpenAPI type definition for this column. The 'name' format is applied
	// to the primary identifier column to assist in clients identifying column is the resource name.
	// See https://github.com/OAI/OpenAPI-Specification/blob/master/versions/2.0.md#data-types for details.
	format?: string
	// description is a human readable description of this column.
	description?: string
	// priority is an integer defining the relative importance of this column compared to others. Lower
	// numbers are considered higher priority. Columns that may be omitted in limited space scenarios
	// should be given a priority greater than 0.
	priority?: int32
	// jsonPath is a simple JSON path (i.e. with array notation) which is evaluated against
	// each custom resource to produce the value for this column.
	jsonPath: string
}
#NamingStrategy: {
	// mode is the strategy. "owner" names objects for their owner: user-<id>, team-<id> or namespace.
	mode: "owner"
	// owner holds the settings of the "owner" strategy.
	owner: #OwnerNamingStrategy
}
// #OwnerNamingStrategy is the naming strategy of a kind whose objects are named for their owner.
#OwnerNamingStrategy: {
	// owners are the kinds of owner a name can have: user-<id>, team-<id> or namespace.
	owners: [...("user" | "team" | "namespace")] & [_, ...]
	// allowOrgAdmin lets an org admin do anything to the kind, whoever owns the object.
	allowOrgAdmin: bool | *false
}
// #SearchField describes a field exposed for search indexing and querying.
// The type and capabilities values, and which capabilities are valid on which
// type, are defined by the searchfields package
// (github.com/grafana/grafana-plugin-sdk-go/v3/searchfields), the shared source of
// truth for both the SDK codegen validator and the runtime search backend.
#SearchField: {
	// name is the field name as it appears in search documents and queries.
	name: string
	// path is the JSON path within the resource that supplies this field's value
	// (for example "spec.email"). When omitted, the field is populated by a custom
	// document builder rather than read directly from the resource.
	path?: string
	// type is the value type of the field.
	type: "string" | "int64" | "double" | "boolean" | "date"
	// array indicates that the field holds a list of values of the given type.
	array?: bool | *false
	// capabilities lists what the field can be used for at query time, such as
	// filtering, full-text search, sorting, or faceting.
	capabilities: [...("filter" | "text" | "partial" | "sort" | "facet" | "retrieve" | "unranked")]
	// emitZeroIfAbsent indexes the type's zero value when path resolves to nothing,
	// so sort and range queries see every document. Without it, a document missing
	// the path omits the field entirely.
	emitZeroIfAbsent?: bool | *false
	// description is a human readable description of the field.
	description?: string
}

// #KindSearch controls which search endpoints are served for a kind.
#KindSearch: {
	// endpoint controls whether the kind serves the /search endpoint.
	endpoint: bool | *true
	// trash controls whether the kind serves the /trash endpoint,
	// which lists deleted resources of the kind.
	trash: bool | *true
	// hybrid controls whether the kind serves the /search/hybrid endpoint,
	// which combines lexical and semantic search.
	//
	// Defaults off, unlike the two above: serving it requires embeddings for the
	// kind, which cost money to generate and must also be enabled on the server.
	hybrid: bool | *false
	// global controls whether the kind is included in the namespace-wide search index,
	// which searches across all included kinds at once.
	//
	// Defaults off: before opting in, check how the kind's documents are authorized,
	// since they are returned next to documents of other kinds.
	global: bool | *false
}

// #HealthCheck configures backend health check support
#HealthCheck: {
	// enable the /health route.
	endpoint: bool | *true

	// The details schema
	details: _
}

// #QueryData enables the query endpoint (only supported for datasources)
#QueryData: {
	// Enable the /query route.
	endpoint: bool | *true
}

// #KindExtensions declares how other Grafana features treat a kind.
// TODO: allow untyped keys for app-defined extensions, such as "kgatlas.ext.grafana.app", next to the typed ones.
#KindExtensions: {
	// provisioning declares whether provisioning (Git Sync) manages this kind.
	provisioning?: #KindProvisioning
	// ui declares how user interfaces display this kind.
	ui?: #KindUI
}

// #KindProvisioning declares whether provisioning (Git Sync) manages a kind.
#KindProvisioning: {
	// enabled declares whether provisioning manages resources of this kind.
	enabled: bool | *true
}

// #KindUI declares how user interfaces display a kind.
#KindUI: {
	// icon is the name of a Grafana UI icon for the kind.
	icon?: string
	// route is the path of the page of one resource, such as "/a/my-app/widgets/{name}".
	// User interfaces replace {name} with the name of the resource.
	route?: string
	// createRoute is the path of the page that creates a resource of the kind, such as "/a/my-app/widgets/new".
	createRoute?: string
	// label is the English name of the kind as it reads inside a sentence, such as "widget".
	// Without it, user interfaces use kind.
	label?: string
	// labelPlural is the plural of label, such as "widgets". Without it, user interfaces use pluralName.
	labelPlural?: string
}

// #KindEmbed defines the embedding document independently of search fields.
// Kinds with a custom embedding builder omit this section.
#KindEmbed: {
	// fields supplies inputs, in declaration order, used only to generate the text to be embedded.
	// Declaring an embedding field does not enable filtering embeddings by that field.
	fields: [...#EmbedField]
}

// #ResourceEmbed configures declarative embeddings across all API versions of a resource.
#ResourceEmbed: {
	// reembedVersion is a manual revision for requesting re-embedding of existing resources.
	// Increase it when a backfill is needed; changing the declared inputs does not require a bump by itself.
	reembedVersion: int & >0
}

// #EmbedField supplies text for the embedding document without exposing a search field.
#EmbedField: {
	// name labels this input in the embedding document.
	name: string
	// path supplies a string or string array from the resource, using the same
	// dot-separated paths and [*] projections as searchFields.
	path: string & strings.MinRunes(1)
}

// Kind represents an arbitrary kind which can be used for code generation
Kind: S={
	kind:  =~"^([A-Z][a-zA-Z0-9-]{0,61}[a-zA-Z0-9])$"
	group: =~"^([a-z][a-z0-9-.]{0,61}[a-z0-9])$"
	// manifestGroup is a group shortname used for package naming in codegen
	// TODO: remove this when all jenny pipelines use the manifest, or keep around for convenience?
	manifestGroup: string
	// scope determines whether resources of this kind exist globally ("Cluster") or
	// within Kubernetes namespaces.
	scope: "Cluster" | *"Namespaced"
	// userReadable controls whether end users can read cluster-scoped resources of this kind.
	// Only meaningful when scope is "Cluster". Service identities are always allowed full access via normal authorization.
	userReadable: bool | *false
	// folderScoped controls whether resources of this kind are scoped to folders.
	// Only meaningful when scope is "Namespaced"; for cluster-scoped kinds the field is ignored.
	// Defaults to true (folder-scoped).
	folderScoped: bool | *true
	// validation determines whether there is code-based validation for this kind.
	validation: #AdmissionCapability | *{
		operations: []
	}
	// mutation determines whether there is code-based mutation for this kind.
	mutation: #AdmissionCapability | *{
		operations: []
	}
	// conversion determines whether there is code-based conversion for this kind.
	conversion: bool | *false
	// conversionWebhookProps is a temporary way of specifying the service webhook information
	// which will be migrated away from once manifests are used in the codegen pipeline
	conversionWebhookProps: {
		url: string | *""
	}
	machineName:       strings.ToLower(strings.Replace(S.kind, "-", "_", -1))
	pluralName:        =~"^([A-Z][a-zA-Z0-9-]{0,61}[a-zA-Z])$" | *(S.kind + "s")
	pluralMachineName: strings.ToLower(strings.Replace(S.pluralName, "-", "_", -1))
	// resource is the lowercase name the kind is served under in the API path
	// (/apis/<group>/<version>/namespaces/<ns>/<resource>). It defaults to the lowercased pluralName
	// (which, unlike pluralMachineName, keeps any '-'), and must be a valid DNS-1123 label.
	resource: =~"^[a-z0-9]([-a-z0-9]*[a-z0-9])?$" | *strings.ToLower(S.pluralName)
	// codegen contains properties specific to generating code using tooling. At the root level of the kind, it sets
	// the defaults for the `codegen` field in all entries in `versions`. 
	// Valus set in `versions[x]: codegen` will overwrite the value set here.
	codegen: {
		// ts is the section for TypeScript codegen
		ts: {
			// enabled indicates whether front-end TypeScript code should be generated for this kind's schema
			enabled: bool | *S._codegen.ts.enabled
			// config is code generation configuration specific to TypeScript.
			// Currently, these config options are passed directly to grafana/cog when generating TypeScript
			config: {
				// importsMap associates package names to their import path.
				importsMap: {
					[string]: string
				}
				// enumsAsUnionTypes generates enums as a union of values instead of using
				// an actual `enum` declaration.
				// If EnumsAsUnionTypes is false, an enum will be generated as:
				// "`ts
				// enum Direction {
				//   Up = "up",
				//   Down = "down",
				//   Left = "left",
				//   Right = "right",
				// }
				// "`
				// If EnumsAsUnionTypes is true, the same enum will be generated as:
				// "`ts
				// type Direction = "up" | "down" | "left" | "right";
				// "`
				enumsAsUnionTypes: bool | *false
			} | *S._codegen.ts.config
		}
		// go is the section for go codegen
		go: {
			// enabled indicates whether back-end Go code should be generated for this kind's schema
			enabled: bool | *S._codegen.go.enabled
			config: {} | *S._codegen.go.config
		}
	}

	// secure declares the keys used in the top-level secure value map.
	// A key of "*" accepts any key, validated as an inline secure value.
	secure?: [...{key: string, description?: string}]
	schema: _
	selectableFields: [...string]
	// additionalPrinterColumns is a list of additional columns to be printed in kubectl output
	additionalPrinterColumns?: [...#AdditionalPrinterColumns]
	// searchFields is a list of fields exposed for search indexing and querying
	searchFields?: [...#SearchField]
	// listKeys controls whether generic list-keys endpoints are served for this kind.
	listKeys: bool | *true
	// fixedNames are names of objects of this kind that are never stored: the app
	// answers requests for them itself. A route at exactly <plural>/<name>, declared
	// at the version level, is allowed for each; it would otherwise be rejected for
	// shadowing the kind's own resource. A name is a Kubernetes object name.
	fixedNames?: [...=~"^[a-z0-9]([-a-z0-9]*[a-z0-9])?$"]
	// namingStrategy declares what the name of an object of this kind means, and that access
	// to the object follows from it instead of from the folder the object is in.
	namingStrategy?: #NamingStrategy
	// Enable a health check endpoint. App Settings and DataSources must declare health explicitly.
	health?: #HealthCheck
	if (S.kind == "Settings" && S.resource == "app") || (S.kind == "DataSource" && S.resource == "datasources") {
		health!: #HealthCheck & {endpoint: true}
	}
	// enable the query endpoint
	query?: #QueryData
	if S.kind == "DataSource" && S.resource == "datasources" {
		query!: #QueryData
	}
	if S.kind != "DataSource" || S.resource != "datasources" {
		query?: null // Conflicts with #QueryData when present on other kinds.
	}
	// search controls which search endpoints are served for this kind.
	// /search and /trash are served unless the kind opts out here; /search/hybrid
	// is not served and the kind is not in the global index unless the kind opts in.
	search: #KindSearch
	// embed defines the embedding document independently of search fields.
	embed?: #KindEmbed
	// extensions declares how other Grafana features, such as provisioning, treat this kind.
	extensions?: #KindExtensions
	// routes is a map of path patterns to custom routes that will be exposed as subresources for this kind.
	// entries here should not conflict with subresources (like spec and status) in the schema for the kind.
	routes?: #CustomRouteCapability

	_computedGroupKind: S.machineName+"."+group & =~"^([a-z][a-z0-9-.]{0,63}[a-z0-9])$"
}

Version: S={
	name: string
	// Marks this version as the API group's preferred version. At most one may be true.
	preferred?: bool
	// importOpenAPIFile optionally names a saved OpenAPI 3.0 document relative to the CUE source directory.
	// Its routes and schemas are included in manifests only; OpenAPI takes precedence over CUE.
	importOpenAPIFile?: string & !=""
	// Inline OpenAPI paths and components, relative to the version root.
	openapi?: {paths: [string]: _, components?: [string]: _}
	// served dictates whether this version is served by the apiserver
	served: bool | *true
	// codegen contains properties specific to generating code using tooling. At the root level of the version, it sets
	// the defaults for the `codegen` field in all entries in `kinds`.
	// Valus set in `kinds[x]: codegen` will overwrite the value set here.
	codegen: {
		// ts is the section for TypeScript codegen
		ts: {
			// enabled indicates whether front-end TypeScript code should be generated for this kind's schema
			enabled: bool | *true
			// config is code generation configuration specific to TypeScript.
			// Currently, these config options are passed directly to grafana/cog when generating TypeScript
			config: {
				// importsMap associates package names to their import path.
				importsMap: {
					[string]: string
				}
				// enumsAsUnionTypes generates enums as a union of values instead of using
				// an actual `enum` declaration.
				// If EnumsAsUnionTypes is false, an enum will be generated as:
				// "`ts
				// enum Direction {
				//   Up = "up",
				//   Down = "down",
				//   Left = "left",
				//   Right = "right",
				// }
				// "`
				// If EnumsAsUnionTypes is true, the same enum will be generated as:
				// "`ts
				// type Direction = "up" | "down" | "left" | "right";
				// "`
				enumsAsUnionTypes: bool | *false
			}
		}
		// go is the section for go codegen
		go: {
			// enabled indicates whether back-end Go code should be generated for this kind's schema
			enabled: bool | *true
			config: {}
		}
	}
	kinds: [...{
		group:         S.group
		manifestGroup: S.manifestGroup
		_codegen:      S.codegen
	} & Kind]
	// routes is a map of path patterns to custom routes that will be exposed as resources for this version.
	// entries here should not conflict with the plural names for any kinds for this version.
	routes?: {
		// namespaced is the map of namespaced custom routes (includes a namespace in the path)
		namespaced: #CustomRouteCapability
		// cluster is the map of cluster-scoped custom routes (no namespace in the path)
		cluster: #CustomRouteCapability
	}
}

#AccessKind: {
	group:    string
	resource: string
	actions: [...string]
}

#RoleKind: {
	// kind is a kind name, or a kind and one of its custom routes ("Kind/route").
	// The built-in status and scale subresources are not grantable.
	kind: =~"^([A-Z][a-zA-Z0-9-]{0,61}[a-zA-Z0-9])(/[^/]+)?$" & !~"(?i)/(status|scale)$"
	// permissionSet is a permission set (viewer, editor, admin) to associate with the kind.
	// It is mutually exclusive with verbs
	permissionSet?: string
	// verbs is a list of kubernetes verbs (get, list, watch, create, update, patch, delete, deletecollection).
	// It is mutually exclusive with PermissionSet
	verbs: [...string]
}

#Role: {
	title:       string & !=""
	description: string | *""
	kinds: [...#RoleKind]
	routes: [...string]
}

Manifest: S={
	appName: =~"^([a-z][a-z0-9-]*[a-z0-9])$"
	// embed configures declarative embeddings by resource name (the lowercase plural) within this app's group.
	// Each resource has one re-embedding version shared by all of its API versions.
	// Custom embedding builders omit their entry and define their content version in Go.
	embed?: {
		[string]: #ResourceEmbed
	}
	// appDisplayName is the display name of the app. Unlike the appName, it can contain any printable characters and will be shown in the UI.
	appDisplayName: string | *S.appName
	group:          strings.ToLower(strings.Replace(S.appName, "-", "", -1))
	versions: {
		[V=string]: {
			name:          V
			group:         S.fullGroup
			manifestGroup: S.group
		} & Version
	}
	_allVersions: [for key, _ in S.versions {key}]
	preferredVersion: string | *(list.Sort(S._allVersions, list.Descending)[0])
	extraPermissions: {
		// accessKinds are granted to the app's own identity, and delegated on tokens issued on behalf of a caller.
		accessKinds: [...#AccessKind]
		// delegatedAccessKinds are delegated on tokens issued on behalf of a caller only,
		// where they narrow what the caller may do. They are never granted to the app's own identity.
		delegatedAccessKinds: [...#AccessKind]
	}

	// operatorURL is the HTTPS URL of your operator, including port if non-standard (443).
	// If you do not deploy an operator, or if your operator does not expose an HTTPS server for webhooks, this can be omitted.
	// This is used to construct validation, mutations, or conversion webhooks for your deployment.
	// Deprecated: use operator.url instead. If both are set, they must have the same value.
	operatorURL?: string

	// operator contains information about the app's operator deployment, used to construct webhook configurations.
	operator?: {
		// url is the HTTPS URL of the operator, including port if non-standard (443).
		// If you do not deploy an operator, or if your operator does not expose an HTTPS server for webhooks, this can be omitted.
		url?: string
		// webhooks configures the paths the operator serves validation, mutation, and conversion webhooks on.
		// Override these if your operator serves webhooks on non-default paths.
		webhooks?: {
			conversionPath: string & =~"^/" | *"/convert"
			validationPath: string & =~"^/" | *"/validate"
			mutationPath:   string & =~"^/" | *"/mutate"
		}
	}

	// groupOverride is used to override the auto-generated group of "<group>.ext.grafana.app"
	// if present, this value is used for the full group instead.
	// groupOverride must have at least two parts (i.e. 'foo.bar'), but can be longer.
	// The length of fullGroup + kind name (for each kind) cannot exceed 62 characters
	groupOverride?: =~"^([a-z][a-z0-9-.]{0,61}[a-z0-9])$"

	// _computedGroups is a list of groups computed from information in the plugin trait.
	// The first element is always the "most correct" one to use.
	// This field could be inlined into `group`, but is separate for clarity.
	_computedGroups: [
		if S.groupOverride != _|_ {
			strings.ToLower(S.groupOverride)
		},
		strings.ToLower(strings.Replace(S.group, "_", "-", -1)) + ".ext.grafana.app",
	]

	// fullGroup is used as the API group name in the GVK.
	// It is computed from information in the plugin trait, using plugin.id unless groupName is specified.
	// The length of the computed group + the length of the name (plus 1) cannot exceed 63 characters.
	// This length restriction is checked via _computedGroupKind
	fullGroup: _computedGroups[0] & =~"^([a-z][a-z0-9-.]{0,61}[a-z0-9])$"

	_computedGroupKinds: [
		for x in S.kinds {
			let computed = S.machineName+"."+group & =~"^([a-z][a-z0-9-.]{0,63}[a-z0-9])$"
			if computed =~ "^([a-z][a-z0-9-.]{0,63}[a-z0-9])$" {
				computed
			}
		},
	]

	// Roles contains information for new user roles associated with this app.
	// It is a map of the role name (e.g. "dashboard:reader") to the set of permissions on resources managed by this app.
	// If unspecified, roles will be created for "reader", "editor", and "admin" automatically that include all kinds.
	// A role name must begin with the app name and a colon before (e.g. "<myapp>:editor")
	roles?: {
		[string & =~"^\(S.appName):[a-z0-9]+$"]: #Role
	}
	// RoleBindings binds the roles specified in Roles to groups.
	// Basic groups are "anonymous", "viewer", "editor", and "admin".
	// Additional groups are specified under "additional".
	// If left empty alongside empty roles, it will automatically assign the default generated roles to their appropriate groups
	// (none for anonymous, "reader" for viewer, "editor" for editor, and "admin" for admin)
	roleBindings?: {
		viewer: [...string]
		editor: [...string]
		admin: [...string]
		additional: {
			[string]: [...string]
		}
	}
}


// PluginManifest is the authoring model. The generator adds the versioned wire
// envelope and replaces each CUE API declaration with an APIDefinition document.
PluginManifest: close({
	id: string
	name?: string
	version?: string
	server: bool
	apis: {[string]: _}
	runnable?: [...close({
		target: string
		description?: string
	})]
	permissions?: [...close({
		action: string
		scope: string
	})]
})
