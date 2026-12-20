// Package resource is a stub of grafana-app-sdk's resource package.
package resource

// StaticMetadata is the stub of app-sdk's static metadata.
type StaticMetadata struct{ Namespace, Name string }

// Identifier is an object's namespace and name.
type Identifier struct{ Namespace, Name string }

// Identifier returns the namespace and name.
func (m StaticMetadata) Identifier() Identifier { return Identifier{m.Namespace, m.Name} }

// Object is an app-sdk object.
type Object interface {
	GetStaticMetadata() StaticMetadata
}

// Client is an app-sdk client.
type Client interface {
	Watch(namespace string) error
}

// KindEncoding is an app-sdk encoding.
type KindEncoding string

// KindEncodingJSON is JSON.
const KindEncodingJSON KindEncoding = "application/json"

// Kind is an app-sdk kind.
type Kind struct{}

// Read reads an object.
func (Kind) Read(encoding KindEncoding) (Object, error) { return nil, nil }

// TypedClient is an app-sdk typed client.
type TypedClient[T Object] struct{ Client Client }

// NewTypedClient returns a TypedClient.
func NewTypedClient[T Object](c Client) *TypedClient[T] { return &TypedClient[T]{Client: c} }

// Store is an app-sdk store.
type Store struct{}

// SchemaScope is a kind's scope.
type SchemaScope string

// NamespacedScope and ClusterScope are the scopes.
const (
	NamespacedScope SchemaScope = "Namespaced"
	ClusterScope    SchemaScope = "Cluster"
)

// SimpleSchema is a schema.
type SimpleSchema struct{}

// SimpleSchemaOption sets a schema option.
type SimpleSchemaOption func(*SimpleSchema)

// WithScope sets the scope.
func WithScope(scope SchemaScope) SimpleSchemaOption { return nil }
