package jennies

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"reflect"
	"strconv"
	"strings"

	"golang.org/x/tools/go/ast/astutil"
)

// addQueryValues writes scalar query parameters directly. Derive field names and types from
// the generated Go declaration, so CUE naming, optional fields and integer widths stay aligned.
// Other types retain QueryValues' JSON semantics, including custom marshalers.
func addQueryValues(source []byte, name string) ([]byte, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "params.go", source, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	var fields *ast.FieldList
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.TypeSpec)
		if ok && spec.Name.Name == name {
			if st, ok := spec.Type.(*ast.StructType); ok {
				fields = st.Fields
			}
		}
		return true
	})
	var body strings.Builder
	supported := fields != nil
	usesStrconv := false
	if fields != nil {
		for _, field := range fields.List {
			code, numeric, ok := queryField(field)
			if !ok {
				supported = false
				break
			}
			body.WriteString(code)
			usesStrconv = usesStrconv || numeric
		}
	}
	astutil.AddImport(fset, file, "net/url")
	var method string
	if supported {
		if strings.Contains(body.String(), "utf8.ValidString(") {
			astutil.AddImport(fset, file, "unicode/utf8")
			astutil.AddImport(fset, file, "fmt")
		}
		if usesStrconv {
			astutil.AddImport(fset, file, "strconv")
		}
		method = fmt.Sprintf("\nfunc (p %s) queryValues() (url.Values, error) {\n values := url.Values{}\n%s return values, nil\n}\n", name, body.String())
	} else {
		astutil.AddImport(fset, file, "github.com/grafana/grafana-plugin-sdk-go/v3/resourceclient")
		method = fmt.Sprintf("\nfunc (p %s) queryValues() (url.Values, error) { return resourceclient.QueryValues(p) }\n", name)
	}
	var out bytes.Buffer
	if err := format.Node(&out, fset, file); err != nil {
		return nil, err
	}
	out.WriteString(method)
	return format.Source(out.Bytes())
}

func queryField(field *ast.Field) (code string, usesStrconv, supported bool) {
	if len(field.Names) != 1 {
		return "", false, false
	}
	name := field.Names[0].Name
	options := ""
	if field.Tag != nil {
		tag, err := strconv.Unquote(field.Tag.Value)
		if err != nil {
			return "", false, false
		}
		if jsonName, ok := reflect.StructTag(tag).Lookup("json"); ok {
			jsonName, options, _ = strings.Cut(jsonName, ",")
			if strings.HasPrefix(jsonName, "'") {
				return "", false, false
			}
			if jsonName == "-" {
				return "", false, true
			}
			if jsonName != "" {
				name = jsonName
			}
		}
	}
	// Keep uncommon JSON options on the generic path.
	for option := range strings.SplitSeq(options, ",") {
		if option != "" && option != "omitempty" && option != "omitzero" {
			return "", false, false
		}
	}
	expr := "p." + field.Names[0].Name
	typ := field.Type
	prefix, suffix := "", ""
	if ptr, ok := typ.(*ast.StarExpr); ok {
		prefix = "if " + expr + " != nil {\n"
		suffix = "}\n"
		expr = "(*" + expr + ")"
		typ = ptr.X
	}
	if array, ok := typ.(*ast.ArrayType); ok {
		// Fixed arrays and nested arrays keep the generic encoder.
		if array.Len != nil {
			return "", false, false
		}
		typ = array.Elt
		prefix += "for _, value := range " + expr + " {\n"
		suffix = "}\n" + suffix
		expr = "value"
	}
	ident, ok := typ.(*ast.Ident)
	if !ok {
		return "", false, false
	}
	encoded := expr
	zero := ""
	switch ident.Name {
	case "string":
		zero = `""`
	case "bool":
		encoded, zero, usesStrconv = "strconv.FormatBool("+expr+")", "false", true
	case "int", "int8", "int16", "int32", "int64":
		encoded, zero, usesStrconv = "strconv.FormatInt(int64("+expr+"), 10)", "0", true
	case "uint", "uint8", "uint16", "uint32", "uint64":
		// A []byte is a JSON string rather than a JSON array.
		if ident.Name == "uint8" && expr == "value" {
			return "", false, false
		}
		encoded, zero, usesStrconv = "strconv.FormatUint(uint64("+expr+"), 10)", "0", true
	default:
		return "", false, false
	}
	// JSON v2 omitempty omits empty strings, but keeps false and zero. Slice
	// elements keep zero values. A nonnil pointer is not zero for omitzero.
	if (prefix == "" && strings.Contains(options, "omitzero")) || (expr != "value" && ident.Name == "string" && strings.Contains(options, "omitempty")) {
		prefix += "if " + expr + " != " + zero + " {\n"
		suffix = "}\n" + suffix
	}
	validation := ""
	if ident.Name == "string" {
		validation = fmt.Sprintf("if !utf8.ValidString(%s) { return nil, fmt.Errorf(\"query parameter %%q: invalid UTF-8\", %q) }\n", expr, name)
	}
	return prefix + validation + fmt.Sprintf("values.Add(%q, %s)\n", name, encoded) + suffix, usesStrconv, true
}
