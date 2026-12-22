// Package resource is a stub of grafana-app-sdk's resource package.
package resource

import "io"

// StaticMetadata is the stub of app-sdk's static metadata.
type StaticMetadata struct{ Namespace, Name string }

// Identifier is an object's namespace and name.
type Identifier struct{ Namespace, Name string }

// FullIdentifier identifies an object and its kind.
type FullIdentifier struct{ Namespace, Name, Group, Version, Kind, Plural string }

// Identifier returns the namespace and name.
func (m StaticMetadata) Identifier() Identifier { return Identifier{m.Namespace, m.Name} }

// Object is an app-sdk object.
type Object interface {
	GetStaticMetadata() StaticMetadata
	GetSpec() any
}

// Client is an app-sdk client.
type Client interface {
	Watch(namespace string) error
}

// KindEncoding is an app-sdk encoding.
type KindEncoding string

// KindEncodingJSON is JSON.
const KindEncodingJSON KindEncoding = "application/json"

// Schema describes a kind.
type Schema interface {
	// Plural returns the kind's plural name.
	Plural() string
}

// Kind is an app-sdk kind.
type Kind struct {
	Schema
	Codecs map[KindEncoding]Codec
}

// Codec reads and writes objects.
type Codec interface {
	Read(in io.Reader, into Object) error
	Write(out io.Writer, obj Object) error
}

// JSONCodec is the JSON codec.
type JSONCodec struct{}

// Read reads an object.
func (*JSONCodec) Read(io.Reader, Object) error { return nil }

// Write writes an object.
func (*JSONCodec) Write(io.Writer, Object) error { return nil }

// NewJSONCodec returns the JSON codec.
func NewJSONCodec() *JSONCodec { return &JSONCodec{} }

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

// Plural returns the plural.
func (*SimpleSchema) Plural() string { return "" }

// SimpleSchemaOption sets a schema option.
type SimpleSchemaOption func(*SimpleSchema)

// WithScope sets the scope.
func WithScope(scope SchemaScope) func(*SimpleSchema) { return nil }

// ClientGenerator builds clients for kinds.
type ClientGenerator interface {
	ClientFor(kind Kind) (Client, error)
}

// ListObject is a list of objects.
type ListObject interface{ GetItems() []Object }

// UntypedObject is an object of any kind.
type UntypedObject struct{ StaticMetadata }

// GetStaticMetadata returns the object's metadata.
func (o *UntypedObject) GetStaticMetadata() StaticMetadata { return o.StaticMetadata }

// GetSpec returns the object's spec.
func (o *UntypedObject) GetSpec() any { return nil }

// UntypedList is a list of untyped objects.
type UntypedList struct{}

// GetItems returns the items.
func (*UntypedList) GetItems() []Object { return nil }

// NewSimpleSchema returns a schema.
func NewSimpleSchema(group, version string, zeroVal Object, zeroList ListObject, opts ...SimpleSchemaOption) *SimpleSchema {
	return &SimpleSchema{}
}

// WithKind sets the kind.
func WithKind(kind string) func(*SimpleSchema) { return nil }

// WithPlural sets the plural.
func WithPlural(plural string) func(*SimpleSchema) { return nil }

// WithResource sets the resource.
func WithResource(resource string) func(*SimpleSchema) { return nil }

// SelectableField is a field selector.
type SelectableField struct{ FieldSelector string }

// WithSelectableFields sets the selectable fields.
func WithSelectableFields(fields []SelectableField) func(*SimpleSchema) { return nil }

// AdmissionAction is an admission action.
type AdmissionAction string

// The admission actions.
const (
	AdmissionActionCreate  AdmissionAction = "CREATE"
	AdmissionActionUpdate  AdmissionAction = "UPDATE"
	AdmissionActionDelete  AdmissionAction = "DELETE"
	AdmissionActionConnect AdmissionAction = "CONNECT"
)

// AdmissionUserInfo is the user of an admission request.
type AdmissionUserInfo struct{ Username string }

// AdmissionRequest is an admission request.
type AdmissionRequest struct {
	Action    AdmissionAction
	Kind      string
	Group     string
	Version   string
	UserInfo  AdmissionUserInfo
	Object    Object
	OldObject Object
}

// MutatingResponse is a mutating admission response.
type MutatingResponse struct{ UpdatedObject Object }
