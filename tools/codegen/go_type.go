package codegen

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
	// Tagged are the struct types that the package's openapi-gen tags select, such as options and
	// results that no kind uses.
	Tagged []string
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
	// Type is the field's Go type, as written in the package that declares it.
	Type string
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
	for _, kind := range v.Kinds {
		if kind.Go != nil && kind.Go.Package.Path == path {
			return kind.Go.Package
		}
	}
	return nil
}
