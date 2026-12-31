package codegen

// GoType describes a kind whose schema comes from Go types that the author wrote.
type GoType struct {
	// PackagePath is the import path of the package that declares the types.
	PackagePath string
	// Declared holds what the package declares outside the files generate writes: "Widget",
	// "NewWidget" and "Widget.DeepCopy", for a type, a function and a method.
	Declared map[string]bool
	// Fields are the kind's top-level fields other than its type and object metadata, such as
	// spec, status and secure.
	Fields []GoTypeField
	// Schemas are the OpenAPI schemas of the fields, by JSON name, and of the types they
	// reference, by Go name.
	Schemas map[string]any
	// Models are the struct types of the package that Schemas describes.
	Models []string
	// SecureKeys are the keys of a secure field that is a struct, with their descriptions.
	SecureKeys []GoSecureKey
	// Lookup resolves a dot-separated JSON path, such as spec.connection.name, to Go fields.
	Lookup func(path string) ([]GoPathField, error)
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
