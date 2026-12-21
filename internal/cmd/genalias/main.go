// Command genalias writes a file of //go:fix inline aliases for every exported
// declaration of a Go package. A package that moved keeps its old import path
// with these aliases for a while, so that go fix -inline moves callers to the
// new one.
//
//	go run ./internal/cmd/genalias -import <new import path> -alias <name> -pkg <old package name> -out aliases_gen.go
package main

import (
	"bytes"
	"flag"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/printer"
	"go/token"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

func main() {
	importPath := flag.String("import", "", "import path of the package to alias")
	alias := flag.String("alias", "", "name to import that package as (default: its last path element)")
	pkg := flag.String("pkg", "", "package name of the output file")
	out := flag.String("out", "", "output file")
	kindPrefix := flag.String("kind-prefix", "", "kind name added to declarations when moving into a group package")
	flag.Parse()
	if *alias == "" {
		*alias = filepath.Base(*importPath)
	}
	if err := run(*importPath, *alias, *pkg, *out, *kindPrefix); err != nil {
		fmt.Fprintln(os.Stderr, "genalias:", err) //nolint:revive // Nothing to do if stderr fails.
		os.Exit(1)
	}
}

func run(importPath, alias, pkg, out, kindPrefix string) error {
	if importPath == "" || pkg == "" || out == "" {
		return fmt.Errorf("-import, -pkg and -out are required")
	}
	listed, err := exec.Command("go", "list", "-f", "{{.Dir}}", importPath).Output() // #nosec G204 -- arguments come from go:generate lines in this module
	if err != nil {
		return fmt.Errorf("go list %s: %w", importPath, err)
	}
	src, err := generate(strings.TrimSpace(string(listed)), importPath, alias, pkg, kindPrefix)
	if err != nil {
		return err
	}
	return os.WriteFile(out, src, 0o600)
}

// Generate returns the alias file for the non-test Go files in dir, the
// directory of the package importPath.
func Generate(dir, importPath, alias, pkg string) ([]byte, error) {
	return generate(dir, importPath, alias, pkg, "")
}

func generate(dir, importPath, alias, pkg, kindPrefix string) ([]byte, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	slices.Sort(files)
	d := &decls{kindPrefix: kindPrefix, alias: alias, fset: token.NewFileSet(), imports: map[string]string{alias: importPath}}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		if err := d.addFile(f); err != nil {
			return nil, err
		}
	}
	src, err := format.Source(d.render(importPath, pkg))
	if err != nil {
		return nil, fmt.Errorf("format: %w", err)
	}
	return src, nil
}

// decls holds the exported declarations of the source package, rendered as aliases.
type decls struct {
	kindPrefix string
	alias      string
	fset       *token.FileSet
	imports    map[string]string
	types      []string
	consts     []string
	vars       []string
	funcs      []string
}

// oldName keeps the object, list and object constructor names intact.
// Other declarations gained the kind prefix when they moved into a shared package.
func (d *decls) oldName(name string) string {
	prefix := d.kindPrefix
	if prefix == "" || name == prefix || name == prefix+"List" || name == "New"+prefix {
		return name
	}
	if rest, ok := strings.CutPrefix(name, "New"+prefix); ok {
		return "New" + rest
	}
	return strings.TrimPrefix(name, prefix)
}

func (d *decls) addFile(path string) error {
	file, err := parser.ParseFile(d.fset, path, nil, parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	if strings.HasSuffix(file.Name.Name, "_test") {
		return nil
	}
	fileImports := map[string]string{}
	for _, im := range file.Imports {
		p, err := strconv.Unquote(im.Path.Value)
		if err != nil {
			return err
		}
		name := filepath.Base(p)
		if im.Name != nil {
			name = im.Name.Name
		}
		fileImports[name] = p
	}
	for _, decl := range file.Decls {
		switch decl := decl.(type) {
		case *ast.GenDecl:
			if err := d.addGenDecl(decl, fileImports); err != nil {
				return err
			}
		case *ast.FuncDecl:
			if err := d.addFunc(decl, fileImports); err != nil {
				return err
			}
		default:
		}
	}
	return nil
}

func (d *decls) addGenDecl(decl *ast.GenDecl, fileImports map[string]string) error {
	for _, spec := range decl.Specs {
		switch spec := spec.(type) {
		case *ast.TypeSpec:
			if !spec.Name.IsExported() {
				continue
			}
			t, err := d.typeAlias(spec, fileImports)
			if err != nil {
				return err
			}
			d.types = append(d.types, t)
		case *ast.ValueSpec:
			for _, n := range spec.Names {
				switch {
				case !n.IsExported():
				case decl.Tok == token.CONST:
					d.consts = append(d.consts, fmt.Sprintf("// %s is [%s.%s].\n//\n//go:fix inline\nconst %s = %s.%s\n\n", d.oldName(n.Name), d.alias, n.Name, d.oldName(n.Name), d.alias, n.Name))
				default:
					d.vars = append(d.vars, fmt.Sprintf("\t// %s is [%s.%s].\n\t%s = %s.%s\n", d.oldName(n.Name), d.alias, n.Name, d.oldName(n.Name), d.alias, n.Name))
				}
			}
		default:
		}
	}
	return nil
}

// typeAlias renders a type alias. A generic type keeps its type parameters:
// type T[P C] = alias.T[P].
func (d *decls) typeAlias(spec *ast.TypeSpec, fileImports map[string]string) (string, error) {
	name := spec.Name.Name
	params, args := "", ""
	if spec.TypeParams != nil {
		d.addImports(spec.TypeParams, fileImports)
		var fields []string
		for _, f := range spec.TypeParams.List {
			constraint, err := d.print(f.Type)
			if err != nil {
				return "", err
			}
			fields = append(fields, strings.Join(identNames(f.Names), ", ")+" "+constraint)
		}
		params = "[" + strings.Join(fields, ", ") + "]"
		args = "[" + strings.Join(fieldNames(spec.TypeParams), ", ") + "]"
	}
	return fmt.Sprintf("// %s is [%s.%s].\n//\n//go:fix inline\ntype %s%s = %s.%s%s\n\n", d.oldName(name), d.alias, name, d.oldName(name), params, d.alias, name, args), nil
}

// addFunc adds a wrapper for a package-level function. Unqualified names in
// its signature are the source package's own types, which the output aliases,
// so a function whose signature uses an unexported one is skipped.
func (d *decls) addFunc(decl *ast.FuncDecl, fileImports map[string]string) error {
	if decl.Recv != nil || !decl.Name.IsExported() {
		return nil
	}
	typeParams := map[string]bool{}
	for _, n := range fieldNames(decl.Type.TypeParams) {
		typeParams[n] = true
	}
	if usesUnexported(decl.Type, typeParams) {
		return nil
	}
	d.addImports(decl.Type, fileImports)

	var args []string
	for i, p := range decl.Type.Params.List {
		if len(p.Names) == 0 {
			p.Names = []*ast.Ident{ast.NewIdent(fmt.Sprintf("p%d", i))}
		}
		for j, n := range p.Names {
			if n.Name == "_" {
				p.Names[j] = ast.NewIdent(fmt.Sprintf("p%d_%d", i, j))
			}
			a := p.Names[j].Name
			if _, ok := p.Type.(*ast.Ellipsis); ok {
				a += "..."
			}
			args = append(args, a)
		}
	}
	if d.kindPrefix != "" {
		ast.Inspect(decl.Type, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				return false
			case *ast.Ident:
				n.Name = d.oldName(n.Name)
			}
			return true
		})
	}
	sig, err := d.print(decl.Type)
	if err != nil {
		return err
	}
	name := decl.Name.Name
	call := d.alias + "." + name
	if decl.Type.TypeParams != nil {
		call += "[" + strings.Join(fieldNames(decl.Type.TypeParams), ", ") + "]"
	}
	body := fmt.Sprintf("%s(%s)", call, strings.Join(args, ", "))
	if decl.Type.Results != nil {
		body = "return " + body
	}
	d.funcs = append(d.funcs, fmt.Sprintf("// %s calls [%s.%s].\n//\n//go:fix inline\nfunc %s%s {\n\t%s\n}\n\n",
		d.oldName(name), d.alias, name, d.oldName(name), strings.TrimPrefix(sig, "func"), body))
	return nil
}

// addImports records the imports of the packages that node names.
func (d *decls) addImports(node ast.Node, fileImports map[string]string) {
	ast.Inspect(node, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if x, ok := sel.X.(*ast.Ident); ok {
				if p, ok := fileImports[x.Name]; ok {
					d.imports[x.Name] = p
				}
			}
		}
		return true
	})
}

func (d *decls) print(node ast.Node) (string, error) {
	var b bytes.Buffer
	if err := printer.Fprint(&b, d.fset, node); err != nil {
		return "", err
	}
	return b.String(), nil
}

func (d *decls) render(importPath, pkg string) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "// Code generated by genalias from %s. DO NOT EDIT.\n\n", importPath)
	fmt.Fprintf(&b, "package %s\n\nimport (\n", pkg)
	for _, n := range slices.Sorted(maps.Keys(d.imports)) {
		if path := d.imports[n]; n == filepath.Base(path) {
			fmt.Fprintf(&b, "\t%q\n", path)
		} else {
			fmt.Fprintf(&b, "\t%s %q\n", n, path)
		}
	}
	_, _ = b.WriteString(")\n\n")
	for _, s := range [][]string{d.types, d.consts, d.funcs} {
		slices.Sort(s)
		for _, x := range s {
			_, _ = b.WriteString(x)
		}
	}
	if len(d.vars) > 0 {
		slices.Sort(d.vars)
		_, _ = b.WriteString("// go fix cannot inline a variable: use the variables of " + d.alias + " directly.\nvar (\n")
		for _, v := range d.vars {
			_, _ = b.WriteString(v)
		}
		_, _ = b.WriteString(")\n")
	}
	return b.Bytes()
}

// fieldNames returns the names in a field list, such as a type parameter list.
func fieldNames(fl *ast.FieldList) []string {
	if fl == nil {
		return nil
	}
	var names []string
	for _, f := range fl.List {
		names = append(names, identNames(f.Names)...)
	}
	return names
}

func identNames(ids []*ast.Ident) []string {
	names := make([]string, 0, len(ids))
	for _, n := range ids {
		names = append(names, n.Name)
	}
	return names
}

// predeclared holds the predeclared identifiers that may appear in a signature.
var predeclared = map[string]bool{
	"any": true, "bool": true, "byte": true, "comparable": true, "complex64": true, "complex128": true,
	"error": true, "float32": true, "float64": true, "int": true, "int8": true, "int16": true,
	"int32": true, "int64": true, "rune": true, "string": true, "uint": true, "uint8": true,
	"uint16": true, "uint32": true, "uint64": true, "uintptr": true,
}

// usesUnexported reports whether a function type names an unexported
// identifier of its own package, outside its parameter names.
func usesUnexported(ft *ast.FuncType, typeParams map[string]bool) bool {
	found := false
	visit := func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			return false // another package's name
		case *ast.Ident:
			if !n.IsExported() && !predeclared[n.Name] && !typeParams[n.Name] {
				found = true
			}
		default:
		}
		return !found
	}
	for _, fl := range []*ast.FieldList{ft.TypeParams, ft.Params, ft.Results} {
		if fl == nil {
			continue
		}
		for _, f := range fl.List {
			ast.Inspect(f.Type, visit)
		}
	}
	return found
}
