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

// declaredSchemas are the kinds and routes that declare a schema in CUE, as "<version>/<name>".
type declaredSchemas struct {
	kinds map[string]bool
	// responses holds the operation IDs of the routes that declare what they return.
	responses map[string]bool
}

// schemasInCUE reads the author's declaration: unification gives every kind and route a schema.
func schemasInCUE(api cue.Value) declaredSchemas {
	out := declaredSchemas{kinds: map[string]bool{}, responses: map[string]bool{}}
	addRoutes := func(version string, routes cue.Value) {
		paths, _ := routes.Fields()
		for paths != nil && paths.Next() {
			methods, _ := paths.Value().Fields()
			for methods != nil && methods.Next() {
				route := methods.Value()
				id, _ := route.LookupPath(cue.MakePath(cue.Str("operationId"))).String()
				if route.LookupPath(cue.MakePath(cue.Str("response"))).Exists() || route.LookupPath(cue.MakePath(cue.Str("responseKind"))).Exists() {
					out.responses[version+"/"+id] = true
				}
			}
		}
	}
	versions, _ := api.LookupPath(cue.MakePath(cue.Str("versions"))).Fields()
	for versions != nil && versions.Next() {
		version := versions.Selector().Unquoted()
		for _, scope := range []string{"namespaced", "cluster"} {
			addRoutes(version, versions.Value().LookupPath(cue.MakePath(cue.Str("routes"), cue.Str(scope))))
		}
		kinds, _ := versions.Value().LookupPath(cue.MakePath(cue.Str("kinds"))).List()
		for kinds.Next() {
			name, _ := kinds.Value().LookupPath(cue.MakePath(cue.Str("kind"))).String()
			if kinds.Value().LookupPath(cue.MakePath(cue.Str("schema"))).Exists() {
				out.kinds[version+"/"+name] = true
			}
			addRoutes(version, kinds.Value().LookupPath(cue.MakePath(cue.Str("routes"))))
		}
	}
	return out
}

// loadGoTypes sets the schema of each kind that has none in CUE from its Go type, and the types of
// the routes that Go declares.
func (p *Parser) loadGoTypes(api *codegen.GroupDefinition, inCUE declaredSchemas) error {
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
		request := codegen.GoTypesRequest{Package: pkg}
		for _, kind := range version.Kinds {
			// A data source's spec is defined by the SDK.
			if kind.Kind != "DataSource" && !inCUE.kinds[version.Name+"/"+kind.Kind] {
				request.Kinds = append(request.Kinds, kind.Kind)
			} else {
				request.Generated = append(request.Generated, kind.Kind)
			}
		}
		if err := api.EachRoute(func(name, _, _, _ string, route *codegen.CustomRoute) error {
			if name == version.Name && route.OperationID != "" {
				params, body, response := jennies.RouteTypeNames(route.OperationID)
				request.Payloads = append(request.Payloads, params, body, response)
			}
			return nil
		}); err != nil {
			return err
		}
		if p.GoTypes == nil {
			return fmt.Errorf("version %s: goTypes requires a Go type loader", version.Name)
		}
		loaded, err := p.GoTypes(request)
		if err != nil {
			return fmt.Errorf("goTypes %s (%s/%s): %w", pkg, api.FullGroup, version.Name, err)
		}
		if loaded.Package == nil {
			return fmt.Errorf("version %s: goTypes is set and every kind has a schema in CUE: remove goTypes, or the schema of the kinds that Go declares", version.Name)
		}
		version.GoPackage = loaded.Package
		if err := api.EachRoute(func(name, scope, path, method string, route *codegen.CustomRoute) error {
			if name != version.Name || route.OperationID == "" {
				return nil
			}
			if err := routeFromGo(route, loaded, inCUE.responses[name+"/"+route.OperationID]); err != nil {
				return fmt.Errorf("custom route %s %s of %s in version %s: %w", method, path, scope, name, err)
			}
			return nil
		}); err != nil {
			return err
		}
		for i := range version.Kinds {
			kind := &version.Kinds[i]
			t := loaded.Kinds[kind.Kind]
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

// routeFromGo sets the types of a route that its version's Go package declares.
func routeFromGo(route *codegen.CustomRoute, loaded *codegen.GoTypes, responseInCUE bool) error {
	params, body, response := jennies.RouteTypeNames(route.OperationID)
	route.Go = codegen.GoRoute{Params: loaded.Payloads[params], Body: loaded.Payloads[body], Response: loaded.Payloads[response]}
	isQuery := func(p codegen.CustomRouteParam) bool { return p.In == codegen.CustomRouteParamInQuery }
	switch {
	case route.Go.Params != nil && slices.ContainsFunc(route.Request.Parameters, isQuery):
		return fmt.Errorf("the Go type %s has the query parameters: remove them from request.parameters", params)
	case route.Go.Body != nil && route.Request.Body.Exists():
		return fmt.Errorf("the Go type %s is the request body: remove request.body", body)
	case route.Go.Response != nil && responseInCUE:
		return fmt.Errorf("the Go type %s is the response: remove response or responseKind", response)
	case route.Go.Response != nil && route.ResponseMetadata != (codegen.CustomRouteResponseMetadata{}):
		return fmt.Errorf("the Go type %s is the response: embed its metadata there, and remove responseMetadata", response)
	case route.Go.Response == nil && !responseInCUE:
		return fmt.Errorf("it has no response: declare the Go type %s in %s, or a response in CUE", response, loaded.Package.Path)
	}
	if route.Go.Params == nil {
		return nil
	}
	query, err := queryFromGo(route.Go.Params, route.Response.Context())
	if err != nil {
		return fmt.Errorf("%s: %w", params, err)
	}
	route.Request.Parameters = slices.Concat(route.Request.Parameters, query)
	return nil
}

// queryFromGo returns the fields of a Go struct as query parameters.
func queryFromGo(t *codegen.GoPayload, ctx *cue.Context) ([]codegen.CustomRouteParam, error) {
	if len(t.Embedded) > 0 {
		return nil, fmt.Errorf("it embeds %s: declare each query parameter as a field", strings.Join(t.Embedded, ", "))
	}
	schema, _ := t.Schemas[t.Name].(map[string]any)
	properties, _ := schema["properties"].(map[string]any)
	required, _ := schema["required"].([]any)
	var out []codegen.CustomRouteParam
	for _, name := range slices.Sorted(maps.Keys(properties)) {
		property := properties[name].(map[string]any)
		value := property
		if items, ok := property["items"].(map[string]any); ok {
			value = items
		}
		if format := value["format"]; !kindIsScalar(value["type"]) || format == "date-time" || format == "byte" {
			return nil, fmt.Errorf("field %s: a query parameter is a string, number or boolean, or a list of them", name)
		}
		w := cueWriter{}
		if err := w.schema(property); err != nil {
			return nil, fmt.Errorf("field %s: %w", name, err)
		}
		description, _ := property["description"].(string)
		param := codegen.CustomRouteParam{
			Name: name, In: codegen.CustomRouteParamInQuery, Description: description,
			Required: new(slices.Contains(required, any(name))), Schema: ctx.CompileString(w.String()), GoSchema: property,
		}
		if err := param.Schema.Err(); err != nil {
			return nil, fmt.Errorf("field %s: %w", name, err)
		}
		out = append(out, param)
	}
	return out, nil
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
