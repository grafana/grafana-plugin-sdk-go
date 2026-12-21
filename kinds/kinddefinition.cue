package kinds

import "strings"

groupDefinition: schema: {
	// Shared properties, hooks and version-specific definitions of a kind.
	#KindDefinition: {
		resource:     string
		plural:       string
		// Omission makes this kind namespaced.
		clusterScoped?: #ClusterScopedKind
		// folderScoped controls whether resources of this kind are scoped to folders.
		// Only meaningful when namespaced is true; for cluster-scoped kinds the field is ignored.
		// Defaults to true (folder-scoped).
		folderScoped?: bool | *true
		// Schemas and field mappings keyed by concrete API version.
		versions: [string]: #VersionedKindDefinition
		capabilities?: #KindCapabilities
		hooks?: #KindHooks
		// fixedNames are names of objects of this kind that are never stored: the app
		// answers requests for them itself. A route at exactly <plural>/<name> is
		// allowed for each.
		fixedNames?: [...string]
		// namingStrategy declares what the name of an object of this kind means, and that
		// access to the object follows from it.
		namingStrategy?: #ManifestVersionKindNamingStrategy
	}

	#VersionedKindDefinition: {
		selectableFields?: [...string]
		searchFields?: [...#SearchField]
		// Embed defines the embedding document independently of search fields.
		embed?: #ManifestVersionKindEmbed

		// Schemas is the components.schemas section of an OpenAPI document describing this Kind.
		// It must contain an entry matching the kind name.
		// Other fields may be present to be referenced by $ref tags in a schema,
		// and references should lead with '#/components/schemas/' just as they would in a standard OpenAPI document.
		// If route responses in the `routes` section reference a definition in '#/components/schemas',
		// that schema definition must exist in this section.
		schemas: #ManifestVersionKindSchema
		// Health controls the health endpoint and its details schema.
		health?: #ManifestVersionKindHealth
		// Query enables the datasource query subresource.
		query?: #ManifestVersionKindQuery
		secure?: [...#SecureValue]
		additionalPrinterColumns?: [...#AdditionalPrinterColumns]
		// Routes is a map of subresource route path to spec3.PathProps description of the route.
		// Currently the spec3.PathProps is not explicitly typed, but typing will be enfoced in the future.
		// Invalid payloads will not be parsed correctly and may cause undefined behavior.
		routes?: {
			[string]: _
		}
	}

	#ClusterScopedKind: {
		// Allow end users to get and list this cluster-scoped kind.
		userReadable: bool | *false
	}

	// #ManifestVersionKindNamingStrategy declares what the name of an object of a kind means.
	#ManifestVersionKindNamingStrategy: {
		// mode is the strategy: "owner" names objects for their owner (user-<id>, team-<id> or namespace).
		mode: "owner"
		// owner holds the settings of the "owner" strategy.
		owner?: #ManifestVersionKindNamingStrategyOwner
	}
	#ManifestVersionKindNamingStrategyOwner: {
		// owners are the kinds of owner a name can have.
		owners: [...("user" | "team" | "namespace")]
		// allowOrgAdmin lets an org admin do anything to the kind, whoever owns the object.
		allowOrgAdmin?: bool
	}

	#KindHooks: {
		mutation?: #AdmissionHook
		validation?: [...#AdmissionHook]
		conversions?: [...#ObjectConversion]
	}
	// A plugin rule without source and target is the default for this kind.
	#ObjectConversion: {
		source?:      string
		target?:      string
		description?: string
		engine:       string
		script?:      string
	}

	#AdmissionOperation: "CREATE" | "UPDATE" | "DELETE" | "CONNECT" | "*" @cog(kind="enum",memberNames="create|update|delete|connect|all")
	#AdmissionHook: {
		operations: [...#AdmissionOperation]
		default?: #HookHandler
		versions?: [string]: #HookHandler
	}
	#HookHandler: {
		engine: string
		description?: string
		script?: string
		field?: string
		message?: string
	}

	// KindCapabilities applies to every version of this kind.
	#KindCapabilities: {
		embed?:         #ResourceEmbed
		storage?:      #ManifestVersionKindStorage
		search?:       #ManifestVersionKindSearch
		provisioning?: #ManifestVersionKindProvisioning
		ui?:           #ManifestVersionKindUI
	}

	#ManifestVersionKindStorage: {
		// listKeys controls whether generic list-keys endpoints are served. Omission defaults to enabled.
		listKeys?: bool
	}

	// #ManifestVersionKindSearch declares which search endpoints are served for a kind.
	#ManifestVersionKindSearch: {
		// endpoint declares whether the kind serves the /search endpoint.
		endpoint?: bool | *true
		// trash declares whether the kind serves the /trash endpoint,
		// which lists deleted resources of the kind.
		trash?: bool | *true
		// hybrid declares whether the kind serves the /search/hybrid endpoint.
		hybrid?: bool | *false
		// global declares whether the kind is included in the namespace-wide search index.
		global?: bool | *false
	}

	// Kinds with a custom embedding builder omit this section.
	#ManifestVersionKindEmbed: {
		// fields supplies inputs, in declaration order, used only to generate the text to be embedded.
		// Declaring an embedding field does not enable filtering embeddings by that field.
		fields: [...#ManifestVersionKindEmbedField]
	}

	#ManifestVersionKindProvisioning: {
		// enabled declares whether provisioning manages resources of this kind.
		enabled?: bool | *true
	}
	#ManifestVersionKindUI: {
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
		// labelPlural is the plural of label, such as "widgets". Without it, user interfaces use plural.
		labelPlural?: string
	}
	#ResourceEmbed: {
		// reembedVersion is a manual revision for requesting re-embedding of existing resources, shared by all API versions.
		// Increase it when a backfill is needed; changing the declared inputs does not require a bump by itself.
		reembedVersion: int & >0
	}
	#ManifestVersionKindEmbedField: {
		// name labels this input in the embedding document.
		name: string
		// path supplies a string or string array from the resource, using the same
		// dot-separated paths and [*] projections as searchFields.
		path: string & strings.MinRunes(1)
	}

	#ManifestVersionKindSchema: {
		[string]: _
	}

	#ManifestVersionKindQuery: {
		endpoint?: bool | *true
	}

	#ManifestVersionKindHealth: {
		endpoint?: bool | *true
		// Details contains HealthCheckDetails and its referenced OpenAPI schemas.
		details?: #ManifestVersionKindSchema
	}
	#SecureValue: {
		// Key used in the secure value map
		// "*" indicates that any key will be accepted
		key: string
		// Description explains how the secure value is used and where it should come from.
		// this text will be exposed in the openapi schema
		description?: string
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
}

// A discovery query returns this view of a kind. The manifest supplies the identifiers
// through the plugin ID, group and kind map key.
#KindDefinitionResponse: {
	apiVersion: "app.grafana.app/v1alpha1"
	kind:       "KindDefinition"
	spec: {
		plugin: string
		group:  string
		kind:   string
		groupDefinition.schema.#KindDefinition
	}
}
