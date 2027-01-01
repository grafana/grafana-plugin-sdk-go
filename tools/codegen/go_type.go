package codegen

// GoTypesRequest asks for the types that one local Go package declares.
type GoTypesRequest struct {
	// Package is its path from the module root, such as ./pkg/apis/widgets/v1.
	Package string
	// Kinds have to be declared there.
	Kinds []string
	// Generated are the other kinds of the version. The types can use the Go types that generate
	// writes for them.
	Generated []string
	// Payloads are the type names of route parameters, bodies and responses. The package need not
	// declare them.
	Payloads []string
}

// GoTypes are the types found for a GoTypesRequest, by name. Payloads has only those the package
// declares.
type GoTypes struct {
	Package  *GoPackage
	Kinds    map[string]*GoType
	Payloads map[string]*GoPayload
}

// GoRoute holds the Go types of a custom route. Each is nil when CUE declares it, or the route has none.
type GoRoute struct {
	Params, Body, Response *GoPayload
}

// GoPayload describes a Go struct that a route reads or returns.
type GoPayload struct {
	// Name is the name of its schema, which is its Go name without an alias.
	Name string
	// Schemas are the OpenAPI schemas of the type and of those it refers to, by name. The version's
	// kinds are left out: they are described as the API returns them.
	Schemas map[string]any
	// Kinds are the kinds of the version that the schemas refer to.
	Kinds []string
	// Embedded are the Go structs whose fields the type has.
	Embedded []string
}

// GoType describes a kind whose schema comes from Go types that the author wrote.
type GoType struct {
	// Package declares the type. The kinds of a package share it.
	Package *GoPackage
	// Fields are the kind's top-level fields other than its type and object metadata, such as
	// spec, status and secure.
	Fields []GoTypeField
	// Schemas are the OpenAPI schemas of the fields, by JSON name, and of the types they
	// reference, by Go name.
	Schemas map[string]any
	// Models are the struct types of the package that the kind's fields use.
	Models []string
	// Copyable reports whether Package.Files writes the deep copy methods of the kind and its
	// list. It does not when a field has no fixed type, such as any.
	Copyable bool
	// SecureKeys are the keys of a secure field that is a struct, with their descriptions.
	SecureKeys []GoSecureKey
	// Lookup resolves a dot-separated JSON path, such as spec.connection.name, to Go fields.
	Lookup func(path string) ([]GoPathField, error)
}

// GoPackage describes the package that declares a version's kinds.
type GoPackage struct {
	// Path is the package's import path.
	Path string
	// Declared holds what the package declares outside the files generate writes: "Widget",
	// "NewWidget" and "Widget.DeepCopy", for a type, a function and a method.
	Declared map[string]bool
	// Models are the package's struct types that GetOpenAPIDefinitions describes besides those of
	// the kinds: what its routes use, and what its openapi-gen tags select.
	Models []string
	// Files returns the files that Kubernetes' generators write for the package, by name: the deep
	// copy methods its author did not write, and with openAPI also GetOpenAPIDefinitions.
	Files func(kinds []GoPackageKind, openAPI bool) (map[string][]byte, error)
}

// GoPackageKind is a kind whose object generate completes in its author's package.
type GoPackageKind struct {
	Kind string
	// SecureMap reports whether generate writes an object with a map of secure values.
	SecureMap bool
}

// GoTypeField is a top-level field of a kind.
type GoTypeField struct {
	JSONName string
	Name     string
	// Type is the Go type name. ImportPath is empty for local types.
	Type       string
	ImportPath string
}

// GoSecureKey is one key of a kind's secure values.
type GoSecureKey struct {
	Key         string
	Description string
}

// GoPathField is one step of a path through Go types.
type GoPathField struct {
	Name    string
	Pointer bool
	// Kind is string, bool, int or time for a field that has a value, and empty for a struct.
	Kind string
}

// Field returns the top-level field with a JSON name.
func (t *GoType) Field(jsonName string) (GoTypeField, bool) {
	for _, f := range t.Fields {
		if f.JSONName == jsonName {
			return f, true
		}
	}
	return GoTypeField{}, false
}

// GoPackageAt returns the package that declares the version's Go types when generate writes to the
// same one, at an import path. Only then can generate add methods to the types.
func (v Version) GoPackageAt(path string) *GoPackage {
	if v.GoPackage != nil && v.GoPackage.Path == path {
		return v.GoPackage
	}
	return nil
}
