package cuekind

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/ast"
	"cuelang.org/go/cue/literal"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/jennies"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

// kindsWithSchema returns the kinds that declare a schema, as "<version>/<Kind>". It reads the
// author's declaration: unification gives every kind a schema.
func kindsWithSchema(api cue.Value) map[string]bool {
	out := map[string]bool{}
	versions, _ := api.LookupPath(cue.MakePath(cue.Str("versions"))).Fields()
	for versions != nil && versions.Next() {
		kinds, _ := versions.Value().LookupPath(cue.MakePath(cue.Str("kinds"))).List()
		for kinds.Next() {
			name, _ := kinds.Value().LookupPath(cue.MakePath(cue.Str("kind"))).String()
			if kinds.Value().LookupPath(cue.MakePath(cue.Str("schema"))).Exists() {
				out[versions.Selector().Unquoted()+"/"+name] = true
			}
		}
	}
	return out
}

// loadGoTypes sets the schema of each kind that has none in CUE from its Go type.
func (p *Parser) loadGoTypes(api *codegen.GroupDefinition, inCUE map[string]bool) error {
	for _, version := range api.SortedVersions() {
		if version.GoTypes == nil {
			continue
		}
		pkg, ok := version.GoTypes.(string)
		if !ok {
			if !filepath.IsLocal(p.GoGenPath) {
				return fmt.Errorf("version %s: goTypes: true requires a codegen.goGenPath inside the module: set goTypes to the package's path", version.Name)
			}
			pkg = "./" + filepath.ToSlash(filepath.Join(p.GoGenPath, jennies.GetGeneratedGoTypePath(api.Group, version.Name)))
			version.GoTypes = pkg
		}
		var names []string
		for _, kind := range version.Kinds {
			// A data source's spec is defined by the SDK.
			if kind.Kind != "DataSource" && !inCUE[version.Name+"/"+kind.Kind] {
				names = append(names, kind.Kind)
			}
		}
		if len(names) == 0 {
			return fmt.Errorf("version %s: goTypes is set and every kind has a schema in CUE: remove goTypes, or the schema of the kinds that Go declares", version.Name)
		}
		if p.GoTypes == nil {
			return fmt.Errorf("version %s: goTypes requires a Go type loader", version.Name)
		}
		loaded, err := p.GoTypes(pkg, names)
		if err != nil {
			return fmt.Errorf("goTypes %s (%s/%s): %w", pkg, api.FullGroup, version.Name, err)
		}
		for i := range version.Kinds {
			kind := &version.Kinds[i]
			t := loaded[kind.Kind]
			if t == nil {
				continue
			}
			kind.Go = t
			// operatorState is the only way a kind without a schema gets a status.
			if kind.Schema.LookupPath(cue.MakePath(cue.Str("status"))).Exists() {
				return fmt.Errorf("kind %s in version %s: operatorState adds to a status written in CUE: declare the fields in the Go status instead", kind.Kind, version.Name)
			}
			if err := secureFromGo(kind); err != nil {
				return fmt.Errorf("kind %s in version %s: %w", kind.Kind, version.Name, err)
			}
			source, err := cueSource(t)
			if err != nil {
				return fmt.Errorf("kind %s in version %s: %w", kind.Kind, version.Name, err)
			}
			schema := kind.Schema.Context().CompileString(source)
			if err := schema.Err(); err != nil {
				return fmt.Errorf("kind %s in version %s: Go schema: %w", kind.Kind, version.Name, err)
			}
			kind.Schema = schema.FillPath(cue.MakePath(cue.Str("metadata")), kind.Schema.LookupPath(cue.MakePath(cue.Str("metadata"))))
			if err := kind.Schema.Err(); err != nil {
				return fmt.Errorf("kind %s in version %s: Go schema: %w", kind.Kind, version.Name, err)
			}
			// CUE kinds are checked before unification.
			if kind.Schema.LookupPath(cue.ParsePath("spec.metadata").Optional()).Exists() {
				return fmt.Errorf("kind %s in version %s: spec.metadata is not allowed, resource metadata belongs at the top level", kind.Kind, version.Name)
			}
		}
	}
	return nil
}

// secureFromGo takes the kind's secure keys from its Go type. A map of secure values has no keys, so
// the kind declares them in CUE.
func secureFromGo(kind *codegen.VersionedKind) error {
	field, ok := kind.Go.Field("secure")
	inCUE := len(kind.SecureValues) > 0
	switch {
	case !ok && inCUE && kind.Go.Package.Declared[kind.Kind]:
		return fmt.Errorf("it declares secure keys, and its Go type has no secure field")
	case !ok:
		return nil
	case kind.Go.SecureKeys == nil && !inCUE:
		return fmt.Errorf("its Go field %s is a map: declare the keys with secure", field.Name)
	case kind.Go.SecureKeys != nil && inCUE:
		return fmt.Errorf("the Go field %s has the secure keys: remove secure", field.Name)
	}
	for _, key := range kind.Go.SecureKeys {
		kind.SecureValues = append(kind.SecureValues, sdkmanifest.SecureValue{Key: key.Key, Description: key.Description})
	}
	return nil
}

// cueSource writes a Go type's schemas as CUE, for the generators that read a kind's schema as a
// CUE value: search and selectable fields, TypeScript and clients. The manifest carries the OpenAPI
// schemas themselves.
func cueSource(t *codegen.GoType) (string, error) {
	w := cueWriter{}
	fields := map[string]bool{}
	for _, f := range t.Fields {
		if f.JSONName == "secure" {
			continue
		}
		fields[f.JSONName] = true
	}
	for _, name := range slices.Sorted(maps.Keys(t.Schemas)) {
		schema, ok := t.Schemas[name].(map[string]any)
		if !ok {
			return "", fmt.Errorf("schema %s is not an object", name)
		}
		label := "#" + name
		if fields[name] {
			label = quoteLabel(name)
		}
		w.comment(schema)
		w.write(label + ": ")
		if err := w.schema(schema); err != nil {
			return "", fmt.Errorf("schema %s: %w", name, err)
		}
		w.write("\n")
	}
	prefix := ""
	if w.time {
		prefix = "import \"time\"\n\n"
	}
	return prefix + w.String(), nil
}

type cueWriter struct {
	strings.Builder
	time bool
}

func (w *cueWriter) write(parts ...string) {
	for _, part := range parts {
		_, _ = w.WriteString(part)
	}
}

func quoteLabel(name string) string {
	if ast.IsValidIdent(name) && !strings.HasPrefix(name, "_") && !strings.HasPrefix(name, "#") {
		return name
	}
	return literal.Label.Quote(name)
}

func (w *cueWriter) comment(schema map[string]any) {
	description, _ := schema["description"].(string)
	if description == "" {
		return
	}
	for line := range strings.Lines(description) {
		w.write("// " + strings.TrimRight(line, "\n") + "\n")
	}
}

//nolint:gocyclo // one case for each form openapi-gen writes
func (w *cueWriter) schema(s map[string]any) error {
	if all, ok := s["allOf"].([]any); ok && len(all) == 1 && s["$ref"] == nil {
		return w.schema(all[0].(map[string]any))
	}
	if ref, ok := s["$ref"].(string); ok {
		w.write("#" + strings.TrimPrefix(ref, "#/components/schemas/"))
		return nil
	}
	if enum, ok := s["enum"].([]any); ok && len(enum) > 0 {
		return w.literals(enum, s["default"])
	}
	var err error
	switch kind := s["type"]; {
	case kind == "string" && s["format"] == "date-time":
		w.time = true
		w.write("string & time.Time")
	case kind == "string":
		w.write("string")
		if pattern, ok := s["pattern"].(string); ok {
			w.write(" & =~" + literal.String.Quote(pattern))
		}
	case kind == "boolean":
		w.write("bool")
	case kind == "integer":
		format, _ := s["format"].(string)
		if !slices.Contains([]string{"int32", "int64"}, format) {
			format = "int"
		}
		w.write(format)
		w.bounds(s)
	case kind == "number":
		w.write(map[bool]string{true: "float32", false: "float64"}[s["format"] == "float"])
		w.bounds(s)
	case kind == "array":
		w.write("[...")
		if items, ok := s["items"].(map[string]any); ok {
			err = w.schema(items)
		} else {
			w.write("_")
		}
		w.write("]")
	case s["x-kubernetes-int-or-string"] == true:
		w.write("int | string")
	case kind == "object" && s["properties"] == nil:
		w.write("{[string]: ")
		if values, ok := s["additionalProperties"].(map[string]any); ok {
			err = w.schema(values)
		} else {
			w.write("_")
		}
		w.write("}")
	case kind == "object":
		return w.object(s)
	default:
		w.write("_")
	}
	if value, ok := s["default"]; ok && err == nil && kindIsScalar(s["type"]) {
		var raw []byte
		if raw, err = json.Marshal(value); err == nil {
			w.write(" | *" + string(raw))
		}
	}
	return err
}

func kindIsScalar(kind any) bool {
	return kind == "string" || kind == "boolean" || kind == "integer" || kind == "number"
}

func (w *cueWriter) literals(values []any, defaultValue any) error {
	for i, value := range values {
		if i > 0 {
			w.write(" | ")
		}
		if value == defaultValue {
			w.write("*")
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return err
		}
		w.write(string(raw))
	}
	return nil
}

func (w *cueWriter) bounds(s map[string]any) {
	for _, bound := range []struct{ key, op string }{{"minimum", ">="}, {"maximum", "<="}} {
		if value, ok := s[bound.key].(float64); ok {
			w.write(" & " + bound.op + strconv.FormatFloat(value, 'f', -1, 64))
		}
	}
}

func (w *cueWriter) object(s map[string]any) error {
	required, _ := s["required"].([]any)
	properties := s["properties"].(map[string]any)
	w.write("{\n")
	for _, name := range slices.Sorted(maps.Keys(properties)) {
		property := properties[name].(map[string]any)
		w.comment(property)
		w.write(quoteLabel(name))
		if !slices.Contains(required, any(name)) {
			w.write("?")
		}
		w.write(": ")
		if err := w.schema(property); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		w.write("\n")
	}
	if s["x-kubernetes-preserve-unknown-fields"] == true {
		w.write("...\n")
	}
	w.write("}")
	return nil
}
