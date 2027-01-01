package gotypes

import (
	"fmt"
	"go/ast"
	"maps"
	"path"
	"reflect"
	"slices"
	"strings"

	"k8s.io/gengo/v2/types"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
)

const refPrefix = "#/components/schemas/"

func (u *universe) kind(kind string, definitions map[string]map[string]any) (*codegen.GoType, error) {
	members, err := u.members(kind)
	if err != nil {
		return nil, err
	}
	out := &codegen.GoType{Schemas: map[string]any{}}
	roots := map[string]types.Member{}
	for _, m := range members {
		name := jsonName(m)
		field := codegen.GoTypeField{JSONName: name, Name: m.Name, Type: m.Type.Name.Name}
		if m.Type.Name.Package != u.pkg.Path {
			field.ImportPath = m.Type.Name.Package
		}
		out.Fields = append(out.Fields, field)
		roots[name] = m
		if name == "secure" {
			if out.SecureKeys, err = secureKeys(m.Type); err != nil {
				return nil, err
			}
			continue
		}
		if t := underlying(m.Type); t.Kind != types.Struct {
			return nil, fmt.Errorf("field %s is a %s: a kind's top-level fields are structs", m.Name, m.Type)
		}
	}
	names := schemaNames(u.pkg.Path, definitions)
	add := func(goName string) (map[string]any, []string) {
		schema := clean(definitions[goName], names).(map[string]any)
		return schema, references(definitions[goName])
	}
	// The kind's fields are named as they are for kinds written in CUE, and the types they reference
	// by their Go names.
	var queue []string
	for _, f := range out.Fields {
		if f.JSONName == "secure" {
			continue
		}
		goName := underlying(roots[f.JSONName].Type).Name.String()
		schema, refs := add(goName)
		out.Schemas[f.JSONName] = schema
		queue = append(queue, refs...)
	}
	for len(queue) > 0 {
		goName := queue[0]
		queue = queue[1:]
		name := names[goName]
		if _, ok := out.Schemas[name]; ok {
			continue
		}
		if name == kind {
			return nil, fmt.Errorf("its fields refer to %s itself", goName)
		}
		schema, refs := add(goName)
		out.Schemas[name] = schema
		queue = append(queue, refs...)
	}
	models := map[types.Name]*types.Type{}
	for _, m := range members {
		u.reach(m.Type, models)
	}
	for name := range models {
		if name.Package == u.pkg.Path {
			out.Models = append(out.Models, name.Name)
		}
	}
	slices.Sort(out.Models)
	out.Copyable = u.copyableKind(kind, members)
	out.Lookup = func(p string) ([]codegen.GoPathField, error) { return lookup(roots, p) }
	return out, nil
}

// payload describes a struct that routes use.
func (u *universe) payload(t *types.Type, definitions map[string]map[string]any, kinds []string) *codegen.GoPayload {
	names := schemaNames(u.pkg.Path, definitions)
	out := &codegen.GoPayload{Name: names[t.Name.String()], Schemas: map[string]any{}}
	isKind := func(goName string) bool {
		name, ok := strings.CutPrefix(goName, u.pkg.Path+".")
		return ok && slices.Contains(kinds, name)
	}
	for queue := []string{t.Name.String()}; len(queue) > 0; queue = queue[1:] {
		name := names[queue[0]]
		if isKind(queue[0]) {
			if !slices.Contains(out.Kinds, name) {
				out.Kinds = append(out.Kinds, name)
			}
			continue
		}
		if _, ok := out.Schemas[name]; ok {
			continue
		}
		out.Schemas[name] = clean(definitions[queue[0]], names)
		queue = append(queue, references(definitions[queue[0]])...)
	}
	for _, m := range t.Members {
		if m.Embedded {
			out.Embedded = append(out.Embedded, m.Name)
		}
	}
	return out
}

// secureKeys returns the keys of a secure struct. A map of secure values has none: the kind
// declares its keys in CUE.
func secureKeys(t *types.Type) ([]codegen.GoSecureKey, error) {
	t = underlying(t)
	switch t.Kind {
	case types.Map:
		return nil, nil
	case types.Struct:
	default:
		return nil, fmt.Errorf("secure is a %s: use a struct or a map of secure values", t)
	}
	var out []codegen.GoSecureKey
	for _, m := range t.Members {
		name := jsonName(m)
		if name == "" {
			continue
		}
		var lines []string
		for _, line := range m.CommentLines {
			if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "+") {
				lines = append(lines, line)
			}
		}
		out = append(out, codegen.GoSecureKey{Key: name, Description: strings.Join(lines, " ")})
	}
	return out, nil
}

// schemaNames names each schema after its Go type. Types with the same name in several packages
// are told apart by their package, except the kinds' own.
func schemaNames(pkg string, definitions map[string]map[string]any) map[string]string {
	short := func(goName string) string { return goName[strings.LastIndex(goName, ".")+1:] }
	count := map[string]int{}
	for goName := range definitions {
		count[short(goName)]++
	}
	out := make(map[string]string, len(definitions))
	for goName := range definitions {
		name := short(goName)
		dir := strings.TrimSuffix(goName, "."+name)
		if count[name] > 1 && dir != pkg {
			name = strings.NewReplacer(".", "", "-", "").Replace(path.Base(path.Dir(dir))+path.Base(dir)) + name
		}
		out[goName] = name
	}
	return out
}

// references lists the Go types a schema refers to, in a fixed order.
func references(value any) []string {
	var out []string
	switch value := value.(type) {
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(value)) {
			if ref, ok := value[key].(string); ok && key == "$ref" {
				out = append(out, goName(ref))
				continue
			}
			out = append(out, references(value[key])...)
		}
	case []any:
		for _, item := range value {
			out = append(out, references(item)...)
		}
	}
	return out
}

func goName(ref string) string {
	return strings.NewReplacer("~1", "/", "%2F", "/", "~0", "~").Replace(strings.TrimPrefix(ref, "#/"))
}

// clean copies a schema that openapi-gen wrote with its references renamed. openapi-gen gives each
// required field the zero value of its Go type as a default. Those are left out: they
// would make a required field optional.
func clean(value any, names map[string]string) any {
	switch value := value.(type) {
	case []any:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = clean(item, names)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(value))
		for key, item := range value {
			switch key {
			case "properties":
				// The keys are field names, not schema keywords.
				properties := make(map[string]any)
				for name, property := range item.(map[string]any) {
					properties[name] = clean(property, names)
				}
				out[key] = properties
			case "default":
				if !isZero(item) {
					out[key] = item
				}
			case "enum", "example":
				out[key] = item
			case "$ref":
				out[key] = refPrefix + names[goName(item.(string))]
			default:
				out[key] = clean(item, names)
			}
		}
		// OpenAPI 3.0 ignores what is beside a $ref.
		if ref, ok := out["$ref"]; ok && len(out) > 1 {
			delete(out, "$ref")
			out["allOf"] = []any{map[string]any{"$ref": ref}}
		}
		return out
	}
	return value
}

func isZero(value any) bool {
	if m, ok := value.(map[string]any); ok {
		return len(m) == 0
	}
	return value == nil || reflect.ValueOf(value).IsZero()
}

func lookup(roots map[string]types.Member, p string) ([]codegen.GoPathField, error) {
	parts := strings.Split(strings.TrimPrefix(p, "."), ".")
	root := roots[parts[0]]
	t := root.Type
	if t == nil || len(parts) < 2 {
		return nil, fmt.Errorf("invalid selectable field path: %s", p)
	}
	out := []codegen.GoPathField{{Name: root.Name}}
	for _, part := range parts[1:] {
		m, embedded, ok := field(t, part)
		if !ok {
			return nil, fmt.Errorf("invalid selectable field path: %s: %s has no field %s", p, t, part)
		}
		out = append(out, embedded...)
		step := codegen.GoPathField{Name: m.Name}
		t = m.Type
		if t.Kind == types.Pointer {
			step.Pointer = true
			t = t.Elem
		}
		step.Kind = valueKind(t)
		out = append(out, step)
	}
	if out[len(out)-1].Kind == "" {
		return nil, fmt.Errorf("invalid selectable field path: %s: %s is not a string, bool, integer or time", p, t)
	}
	return out, nil
}

// field finds a struct's field by its JSON name. It also returns the embedded structs that lead to it.
func field(t *types.Type, name string) (types.Member, []codegen.GoPathField, bool) {
	t = underlying(t)
	if t.Kind == types.Pointer {
		t = underlying(t.Elem)
	}
	for _, m := range t.Members {
		if tag, _ := jsonTag(m); m.Embedded && tag == "" {
			if found, embedded, ok := field(m.Type, name); ok {
				// The outer struct can have another field with the same Go name. Other packages cannot
				// name an unexported struct, only the fields it promotes.
				if pointer := m.Type.Kind == types.Pointer; pointer || ast.IsExported(m.Name) {
					embedded = append([]codegen.GoPathField{{Name: m.Name, Pointer: pointer}}, embedded...)
				}
				return found, embedded, true
			}
			continue
		}
		if jsonName(m) == name {
			return m, nil, true
		}
	}
	return types.Member{}, nil, false
}

func valueKind(t *types.Type) string {
	if t.Name == (types.Name{Package: metav1Path, Name: "Time"}) {
		return "time"
	}
	t = underlying(t)
	if t.Kind != types.Builtin {
		return ""
	}
	switch name := t.Name.Name; {
	case name == "string", name == "bool":
		return name
	case strings.HasPrefix(name, "int"), strings.HasPrefix(name, "uint"):
		return "int"
	}
	return ""
}
