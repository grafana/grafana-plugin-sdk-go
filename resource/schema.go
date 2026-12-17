package resource

import (
	"reflect"
	"strings"

	"k8s.io/apimachinery/pkg/runtime"
)

// Schema is an interface which represents an object schema for a particular group, version, and kind.
// It allows a user to create an empty/default instance of the associated go Object for that schema,
// and encapsulates methods for accessing information about the schema.
// When combined with read/write methods, it becomes a Kind.
type Schema interface {
	// Group returns the Schema group
	Group() string
	// Version returns the Schema version
	Version() string
	// Kind returns the Schema kind
	Kind() string
	// Resource returns the lowercase resource name used in the API path
	// (e.g. /apis/<group>/<version>/namespaces/<ns>/<resource>) and in the GroupVersionResource.
	Resource() string
	// ZeroValue returns the "zero-value", "default", or "empty" version of an Object of this Schema
	ZeroValue() runtime.Object
	// ZeroListValue returns a ListObject implementation which represents an empty (or appropriately "zero-value")
	// version of the Schema's List.
	ZeroListValue() ListObject
	// Namespaced returns whether the schema object is namespaced
	Namespaced() bool
	// SelectableFields returns a list of fully-qualified field selectors which can be used for querying
	SelectableFields() []SelectableField
}

// SelectableField is a struct which represents the FieldSelector string and function to retrieve the value of that
// FieldSelector from an Object. SelectableFields may be generic for all Object implementations,
// or specific to one or a set.
type SelectableField struct {
	FieldSelector string
	// FieldValueFunc is a function which returns the value of the FieldSelector in the provided Object,
	// or an error if the Object is not of the correct underlying type, or the value cannot be retrieved for any reason
	FieldValueFunc func(runtime.Object) (string, error)
}

// SimpleSchema is a simple implementation of Schema. It can be used for constructing simple Schemas,
// though the easiest way to define a schema is via codegen.
// TODO: codegen info
type SimpleSchema struct {
	group            string
	version          string
	kind             string
	resource         string
	namespaced       bool
	selectableFields []SelectableField
	zero             runtime.Object
	zeroList         ListObject
}

// Group returns the SimpleSchema's Group
func (s *SimpleSchema) Group() string {
	return s.group
}

// Version returns the SimpleSchema's Version
func (s *SimpleSchema) Version() string {
	return s.version
}

// Kind returns the SimpleSchema's Kind
func (s *SimpleSchema) Kind() string {
	return s.kind
}

// Resource returns the SimpleSchema's Resource if set with WithResource.
// Otherwise it returns the lowercased Kind plus "s".
func (s *SimpleSchema) Resource() string {
	if s.resource != "" {
		return s.resource
	}
	return strings.ToLower(s.kind) + "s"
}

// Namespaced returns whether the SimpleSchema's object is namespaced
func (s *SimpleSchema) Namespaced() bool {
	return s.namespaced
}

// ZeroValue returns a copy the SimpleSchema's zero-valued Object instance
// It can be used directly, as the returned interface is a copy.
func (s *SimpleSchema) ZeroValue() runtime.Object {
	return s.zero.DeepCopyObject()
}

// ZeroListValue returns a copy the SimpleSchema's zero-valued ListObject instance
// It can be used directly, as the returned interface is a copy.
func (s *SimpleSchema) ZeroListValue() ListObject {
	cpy, _ := s.zeroList.DeepCopyObject().(ListObject)
	return cpy
}

// SelectableFields returns the list of field selectors that can be used for querying this schema
// TODO: should this be in the kind instead of the schema?
func (s *SimpleSchema) SelectableFields() []SelectableField {
	return s.selectableFields
}

// SimpleSchemaOption is an options function that can be passed to NewSimpleSchema to modify the resulting output
type SimpleSchemaOption func(*SimpleSchema)

// WithResource returns a SimpleSchemaOption that sets the SimpleSchema's Resource: the lowercase
// resource name in the API path, such as "widgets".
// It only needs to be set when the resource served by the API is not the lowercased Kind plus "s".
func WithResource(resource string) func(*SimpleSchema) {
	return func(s *SimpleSchema) {
		s.resource = resource
	}
}

// WithKind returns a SimpleSchemaOption that sets the SimpleSchema's Kind to the provided string
// TODO: still unsure on whether kind should be optional?
// It feels non-idiomatic to grab the kind from the reflected type name
func WithKind(kind string) func(*SimpleSchema) {
	return func(s *SimpleSchema) {
		s.kind = kind
	}
}

// WithNamespaced returns a SimpleSchemaOption that sets whether the SimpleSchema's object is namespaced.
// A SimpleSchema is namespaced unless WithNamespaced(false) is passed.
func WithNamespaced(namespaced bool) func(*SimpleSchema) {
	return func(s *SimpleSchema) {
		s.namespaced = namespaced
	}
}

// WithSelectableFields returns a SimpleSchemaOption that sets the SimpleSchema's SelectableFields to the provided selectableFields
func WithSelectableFields(selectableFields []SelectableField) func(schema *SimpleSchema) {
	return func(s *SimpleSchema) {
		s.selectableFields = selectableFields
	}
}

// NewSimpleSchema returns a new SimpleSchema
func NewSimpleSchema(group, version string, zeroVal runtime.Object, zeroList ListObject, opts ...SimpleSchemaOption) *SimpleSchema {
	s := SimpleSchema{
		group:      group,
		version:    version,
		namespaced: true,
		zero:       zeroVal,
		zeroList:   zeroList,
	}
	for _, opt := range opts {
		opt(&s)
	}
	if s.kind == "" {
		t := reflect.TypeOf(zeroVal)
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		s.kind = t.Name()
	}
	return &s
}
