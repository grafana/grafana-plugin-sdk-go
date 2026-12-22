package kinds

import "strings"

// Shared properties, hooks and version-specific definitions of a kind.
#KindDefinition: {
	resource: string
	// Deprecated: emitted temporarily for older PluginManifest readers. Ignored on input.
	plural?: string
	// Omission makes this kind namespaced.
	clusterScoped?: #ClusterScopedKind
	// folderScoped controls whether resources of this kind are scoped to folders.
	// It defaults to true for namespaced kinds. Cluster-scoped kinds cannot enable it.
	folderScoped?: bool | *true
	// Schemas and field mappings keyed by concrete API version.
	versions: [string]: #VersionedKindDefinition
	capabilities?: #KindCapabilities
	hooks?: #KindHooks
	// fixedNames are names of objects of this kind that are never stored: the app
	// answers requests for them itself. A route at exactly <resource>/<name> is
	// allowed for each.
	fixedNames?: [...string]
	// namingStrategy declares what the name of an object of this kind means, and that
	// access to the object follows from it.
	namingStrategy?: #NamingStrategy
}

#VersionedKindDefinition: {
	selectableFields?: [...string]
	// additionalPrinterColumns are the columns Grafana's API server shows when it
	// lists objects of this kind as a table, as for kubectl get.
	additionalPrinterColumns?: [...#AdditionalPrinterColumn]
	searchFields?: [...#SearchField]
	// Embed defines the embedding document independently of search fields.
	embed?: #Embed

	// Schemas is the components.schemas section of an OpenAPI document describing this Kind.
	// DataSource uses DataSourceJsonData for the object in spec.jsonData.
	// Other kinds use the kind name for an object with a spec property.
	// Without it, the kind is an object whose spec holds any JSON object.
	// Other fields may be present to be referenced by $ref tags in a schema,
	// and references should lead with '#/components/schemas/' just as they would in a standard OpenAPI document.
	// If route responses in the `routes` section reference a definition in '#/components/schemas',
	// that schema definition must exist in this section.
	schemas?: #RawSchema
	// Health controls the health endpoint and its details schema.
	health?: #Health
	// Query enables the datasource query subresource.
	query?: #Query
	secure?: [...#SecureValue]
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

// #NamingStrategy declares what the name of an object of a kind means.
#NamingStrategy: {
	// mode is the strategy: "owner" names objects for their owner (user-<id>, team-<id> or namespace).
	mode: "owner"
	// owner holds the settings of the "owner" strategy.
	owner: #OwnerNamingStrategy
}
#OwnerNamingStrategy: {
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
	storage?:      #Storage
	search?:       #Search
	provisioning?: #Provisioning
	ui?:           #UI
}

#Storage: {
	// listKeys controls whether generic list-keys endpoints are served. Omission defaults to enabled.
	listKeys?: bool
}

// #Search declares which search endpoints are served for a kind.
#Search: {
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
#Embed: {
	// fields supplies inputs, in declaration order, used only to generate the text to be embedded.
	// Declaring an embedding field does not enable filtering embeddings by that field.
	fields: [...#EmbedField]
}

#Provisioning: {
	// enabled declares whether provisioning manages resources of this kind.
	enabled?: bool | *true
}
#UI: {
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
	// labelPlural is the plural of label, such as "widgets".
	labelPlural?: string
}
#ResourceEmbed: {
	// reembedVersion is a manual revision for requesting re-embedding of existing resources, shared by all API versions.
	// Increase it when a backfill is needed; changing the declared inputs does not require a bump by itself.
	reembedVersion: int & >0
}
#EmbedField: {
	// name labels this input in the embedding document.
	name: string
	// path supplies a string or string array from the resource, using the same
	// dot-separated paths and [*] projections as searchFields.
	path: string & strings.MinRunes(1)
}

#RawSchema: {
	[string]: _
}

#Query: {
	// Validation for query types
	queryTypes?: [...#QueryType]

	// Example queries
	examples?: [...#QueryExample]
}

#QueryType: {
	name: string & strings.MinRunes(1)
	description?: string
	discriminators?: [...#QueryDiscriminator]
	schema: #RawSchema
}

#QueryDiscriminator: {
	// Typically "queryType", but it can be anything in the request
	field: string & strings.MinRunes(1)
	value: string
}

#QueryExample: {
	name: string & strings.MinRunes(1)
	description?: string
	queryType?: string
	// A query as saved in a dashboard.
	saveModel: [string]: _
}

#Health: {
	// Details contains HealthCheckDetails and its referenced OpenAPI schemas.
	details?: #RawSchema
}
#SecureValue: {
	// Key used in the secure value map
	// "*" indicates that any key will be accepted
	key: string & strings.MinRunes(1)
	// Description explains how the secure value is used and where it should come from.
	// this text will be exposed in the openapi schema
	description?: string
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

// A discovery query returns this view of a kind. The manifest supplies the identifiers
// through the plugin ID, group and kind map key.
#KindDefinitionResponse: {
	apiVersion: "apps.grafana.app/v1alpha1"
	kind:       "KindDefinition"
	spec: {
		plugin: string
		group:  string
		kind:   string
		#KindDefinition
	}
}

#AdditionalPrinterColumn: {
	// name is a human readable name for the column.
	name: string
	// type is the OpenAPI type of the column, such as string, integer, number, boolean or date.
	type: string
	// format is an optional OpenAPI format for the column. The name format marks the
	// column that holds the object's name.
	format?: string
	// description is a human readable description of the column.
	description?: string
	// priority orders columns by importance: lower is more important. Columns that can be
	// left out when space is limited have a priority greater than 0.
	priority?: int32
	// jsonPath is a simple JSON path, with array notation, evaluated against each object
	// to produce the column's value.
	jsonPath: string
}
