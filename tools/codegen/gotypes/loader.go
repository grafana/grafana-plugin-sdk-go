// Package gotypes reads the schemas of kinds from Go types during plugin generation.
//
// openapi-gen writes Go code that builds the schemas. The loader runs that code in a short-lived
// program, so types that describe themselves, such as metav1.Time, are asked for their schema.
package gotypes

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"go/ast"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
	"k8s.io/gengo/v2/generator"
	gengoparser "k8s.io/gengo/v2/parser"
	"k8s.io/gengo/v2/types"
	"k8s.io/klog/v2"
	"k8s.io/kube-openapi/cmd/openapi-gen/args"
	"k8s.io/kube-openapi/pkg/generators"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
)

const metav1Path = "k8s.io/apimachinery/pkg/apis/meta/v1"

// Loader reads kinds from a local package, such as ./pkg/apis/widgets/v1. The package need not
// compile: its types can use code that generate has not written yet.
//
// A kind is either a struct with the kind's name, which holds the metadata and the fields of the
// object, or only its <Kind>Spec and optional <Kind>Status structs.
func Loader(ctx context.Context) func(pkg string, kinds []string) (map[string]*codegen.GoType, error) {
	// Versions can share a package, and loading one takes seconds.
	loaded := map[string]map[string]*codegen.GoType{}
	return func(pkg string, kinds []string) (map[string]*codegen.GoType, error) {
		key := pkg + " " + strings.Join(kinds, " ")
		if out, ok := loaded[key]; ok {
			return out, nil
		}
		if !strings.HasPrefix(pkg, "./") || !filepath.IsLocal(pkg) || strings.Contains(pkg, "...") {
			return nil, fmt.Errorf("expected a local Go package such as ./pkg/apis/widgets/v1")
		}
		// The parser logs a warning for each type alias with a comment of its own. What it logs as
		// an error it also returns.
		klog.LogToStderr(false)
		klog.SetOutput(io.Discard)
		declared, replaced, err := declarations(pkg)
		if err != nil {
			return nil, err
		}
		env, cleanup, err := without(replaced)
		if err != nil {
			return nil, err
		}
		defer cleanup()
		universe, err := load(pkg, kinds, declared, env)
		if err != nil {
			return nil, err
		}
		if err := checkFields(universe.reached); err != nil {
			return nil, err
		}
		definitions, err := universe.definitions(ctx, pkg)
		if err != nil {
			return nil, err
		}
		shared := &codegen.GoPackage{Path: universe.pkg.Path, Declared: declared, Files: universe.files}
		for _, t := range universe.taggedModels() {
			shared.Tagged = append(shared.Tagged, t.Name.Name)
		}
		out := make(map[string]*codegen.GoType, len(kinds))
		for _, kind := range kinds {
			t, err := universe.kind(kind, definitions)
			if err != nil {
				return nil, fmt.Errorf("kind %s: %w", kind, err)
			}
			t.Package = shared
			out[kind] = t
		}
		loaded[key] = out
		return out, nil
	}
}

type universe struct {
	env      []string
	context  *generator.Context
	pkg      *types.Package
	declared map[string]bool
	// reached are the struct types that need a schema, by name.
	reached map[types.Name]*types.Type
	// written are the object and list types that generate writes.
	written map[*types.Type]bool
}

func load(pkg string, kinds []string, declared map[string]bool, env []string) (*universe, error) {
	// Every object and list has metadata from metav1.
	patterns := []string{pkg, metav1Path}
	for {
		p := gengoparser.New()
		// Despite its name, this is the only method that takes an environment.
		if err := p.LoadPackagesWithConfigForTesting(&packages.Config{Env: env}, patterns...); err != nil {
			return nil, err
		}
		c, err := generator.NewContext(p, generators.NameSystems(), generators.DefaultNameSystem())
		if err != nil {
			return nil, err
		}
		path, err := p.FindPackages(pkg)
		if err != nil {
			return nil, err
		}
		if len(path) != 1 {
			return nil, fmt.Errorf("%s names %d packages", pkg, len(path))
		}
		u := &universe{env: env, context: c, pkg: c.Universe[path[0]], declared: declared, reached: map[types.Name]*types.Type{}, written: map[*types.Type]bool{}}
		u.forgetGenerated()
		all := map[types.Name]*types.Type{}
		for _, kind := range kinds {
			members, err := u.members(kind)
			if err != nil {
				return nil, fmt.Errorf("kind %s: %w", kind, err)
			}
			for _, m := range members {
				u.reach(m.Type, all)
				if jsonName(m) != "secure" {
					u.reach(m.Type, u.reached)
				}
			}
		}
		for _, t := range u.taggedModels() {
			u.reach(t, all)
		}
		// The comments and constants of a package, which hold its descriptions and enums, are read
		// only when it is loaded by name.
		loaded := p.UserRequestedPackages()
		more := []string{pkg, metav1Path}
		for name := range all {
			if name.Package != path[0] && !slices.Contains(more, name.Package) {
				more = append(more, name.Package)
			}
		}
		if !slices.ContainsFunc(more[1:], func(path string) bool { return !slices.Contains(loaded, path) }) {
			return u, nil
		}
		slices.Sort(more[1:])
		patterns = more
	}
}

// forgetGenerated removes the methods that generate wrote in an earlier run, so that they are written again.
func (u *universe) forgetGenerated() {
	for name, t := range u.pkg.Types {
		if t.Name.Package != u.pkg.Path || t.Kind == types.Interface || strings.Contains(name, "[") {
			continue
		}
		for method := range t.Methods {
			if !u.declared[name+"."+method] {
				delete(t.Methods, method)
			}
		}
	}
}

// members returns the kind's top-level fields other than its type and object metadata.
func (u *universe) members(kind string) ([]types.Member, error) {
	if !u.declared[kind] {
		// Only the spec and status are written in Go, so generate writes the object.
		if !u.declared[kind+"Spec"] {
			return nil, fmt.Errorf("%s declares neither %s nor %[2]sSpec: declare one, or give the kind a schema in CUE", u.pkg.Path, kind)
		}
		members := []types.Member{{Name: "Spec", Type: u.pkg.Types[kind+"Spec"], Tags: `json:"spec"`}}
		if u.declared[kind+"Status"] {
			members = append(members, types.Member{Name: "Status", Type: u.pkg.Types[kind+"Status"], Tags: `json:"status"`})
		}
		for _, m := range members {
			if m.Type == nil || underlying(m.Type).Kind != types.Struct {
				return nil, fmt.Errorf("%s%s is not a struct", kind, m.Name)
			}
		}
		return members, nil
	}
	t := u.pkg.Types[kind]
	if t == nil || t.Kind != types.Struct {
		return nil, fmt.Errorf("%s.%s is not a struct", u.pkg.Path, kind)
	}
	var out []types.Member
	var typeMeta, objectMeta, spec bool
	for _, m := range t.Members {
		switch m.Type.Name {
		case types.Name{Package: metav1Path, Name: "TypeMeta"}:
			typeMeta = m.Embedded
			continue
		case types.Name{Package: metav1Path, Name: "ObjectMeta"}:
			objectMeta = m.Embedded
			continue
		}
		name := jsonName(m)
		if name == "" {
			continue
		}
		if m.Embedded && name == m.Name {
			return nil, fmt.Errorf("%s embeds %s: name its fields spec, status or secure", kind, m.Type.Name)
		}
		spec = spec || name == "spec"
		out = append(out, m)
	}
	if !typeMeta || !objectMeta || !spec {
		return nil, fmt.Errorf("%s.%s must embed metav1.TypeMeta and metav1.ObjectMeta and have a spec", u.pkg.Path, kind)
	}
	return out, nil
}

// reach adds the struct types that JSON of t can hold to found.
func (u *universe) reach(t *types.Type, found map[types.Name]*types.Type) {
	switch t.Kind {
	case types.Pointer, types.Slice, types.Array, types.Map:
		u.reach(t.Elem, found)
	case types.Alias:
		u.reach(t.Underlying, found)
	case types.Struct:
		if t.Name.Package == "" || found[t.Name] != nil {
			return
		}
		found[t.Name] = t
		if describesItself(t) {
			return
		}
		for _, m := range t.Members {
			if jsonName(m) != "" || m.Embedded {
				u.reach(m.Type, found)
			}
		}
	}
}

// checkFields reports the fields that have no schema, by their Go names.
func checkFields(all map[types.Name]*types.Type) error {
	var errs []error
	for _, t := range all {
		if describesItself(t) {
			continue
		}
		for _, m := range t.Members {
			if jsonName(m) == "" {
				continue
			}
			elem := underlying(m.Type)
			for elem.Elem != nil && elem.Kind != types.Chan {
				elem = underlying(elem.Elem)
			}
			switch elem.Kind {
			case types.Unsupported:
				errs = append(errs, fmt.Errorf("field %s.%s has a type that does not exist: check its name and imports", t.Name.Name, m.Name))
			case types.Func, types.Chan:
				errs = append(errs, fmt.Errorf("field %s.%s is a %s, which JSON cannot hold: change its type, or tag it `json:\"-\"`", t.Name.Name, m.Name, strings.ToLower(string(elem.Kind))))
			}
		}
	}
	slices.SortFunc(errs, func(a, b error) int { return strings.Compare(a.Error(), b.Error()) })
	return errors.Join(errs...)
}

// normalize changes the fields of the types so that openapi-gen describes them as encoding/json
// writes them. The function it returns puts the fields back.
func normalize(all map[types.Name]*types.Type) (restore func()) {
	members := make(map[*types.Type][]types.Member, len(all))
	for _, t := range all {
		if describesItself(t) {
			continue
		}
		members[t] = t.Members
		// openapi-gen describes unexported fields too, and encoding/json never writes them.
		t.Members = slices.DeleteFunc(slices.Clone(t.Members), func(m types.Member) bool { return !m.Embedded && !ast.IsExported(m.Name) })
		for i := range t.Members {
			m := &t.Members[i]
			// openapi-gen reads omitempty only, and encoding/json leaves out an omitzero field too.
			if hasTagOption(*m, "omitzero") && !hasTagOption(*m, "omitempty") && !hasMarker(m.CommentLines, "required") && !hasMarker(m.CommentLines, "optional") {
				m.CommentLines = append(slices.Clone(m.CommentLines), "+optional")
			}
		}
	}
	return func() {
		for t, original := range members {
			t.Members = original
		}
	}
}

// describesItself reports whether openapi-gen asks the type for its schema.
func describesItself(t *types.Type) bool {
	for _, method := range []string{"OpenAPIDefinition", "OpenAPIV3Definition", "OpenAPISchemaType"} {
		if t.Methods[method] != nil {
			return true
		}
	}
	return false
}

func hasMarker(lines []string, name string) bool {
	return slices.ContainsFunc(lines, func(line string) bool { return strings.TrimSpace(line) == "+"+name })
}

func jsonTag(m types.Member) (name string, options []string) {
	tag := strings.Split(reflect.StructTag(m.Tags).Get("json"), ",")
	return tag[0], tag[1:]
}

func hasTagOption(m types.Member, option string) bool {
	_, options := jsonTag(m)
	return slices.Contains(options, option)
}

// jsonName returns the name of a field in JSON, and "" for one that has none.
func jsonName(m types.Member) string {
	name, _ := jsonTag(m)
	switch {
	case name == "-":
		return ""
	case name != "":
		return name
	case !ast.IsExported(m.Name):
		return ""
	}
	return m.Name
}

const program = `package main

import (
	"encoding/json"
	"log"
	"os"

	"k8s.io/kube-openapi/pkg/validation/spec"
)

func main() {
	schemas := map[string]spec.Schema{}
	for name, definition := range GetOpenAPIDefinitions(func(path string) spec.Ref { return spec.MustCreateRef("#/" + path) }) {
		delete(definition.Schema.Extensions, "x-kubernetes-v2-schema")
		schemas[name] = definition.Schema
	}
	if err := json.NewEncoder(os.Stdout).Encode(schemas); err != nil {
		log.Fatal(err)
	}
}
`

// definitions returns the OpenAPI schema of each reached type, by its Go path.
func (u *universe) definitions(ctx context.Context, pkg string) (map[string]map[string]any, error) {
	defer normalize(u.reached)()
	// Name every schema after its Go type. Without the types' own model names, the program does
	// not import the author's package unless one of its types describes itself.
	for _, t := range u.reached {
		if name := t.Methods["OpenAPIModelName"]; name != nil {
			delete(t.Methods, "OpenAPIModelName")
			defer func() { t.Methods["OpenAPIModelName"] = name }()
		}
	}
	for _, p := range u.context.Universe {
		comments := p.Comments
		p.Comments = slices.DeleteFunc(slices.Clone(comments), func(line string) bool { return strings.Contains(line, "openapi-model-package") })
		defer func() { p.Comments = comments }()
	}
	// The program is inside the package's directory so it can import the internal packages that the
	// types can. The go command ignores directories that start with a dot.
	dir, err := os.MkdirTemp(pkg, ".gotypes-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	targets := generators.GetOpenAPITargets(u.context, &args.Args{
		OutputDir:      dir,
		OutputPkg:      "main",
		OutputFile:     "openapi.go",
		ReportFilename: os.DevNull,
	}, nil)
	for _, target := range targets {
		target.(*generator.SimpleTarget).FilterFunc = func(_ *generator.Context, t *types.Type) bool {
			return u.reached[t.Name] != nil
		}
	}
	if err := u.context.ExecuteTargets(targets); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(program), 0o600); err != nil {
		return nil, err
	}
	exe, err := filepath.Abs(filepath.Join(dir, "schemas"))
	if err != nil {
		return nil, err
	}
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if _, err := run(ctx, u.env, "go", "build", "-o", exe, "./"+filepath.ToSlash(dir)); err != nil {
		return nil, fmt.Errorf("read the schemas of %s: %w", pkg, err)
	}
	data, err := run(ctx, nil, exe)
	if err != nil {
		return nil, err
	}
	var out map[string]map[string]any
	return out, json.Unmarshal(data, &out)
}

func run(ctx context.Context, env []string, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...) // #nosec G204 -- the go command, or the program built with it.
	cmd.Env = env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	data, err := cmd.Output()
	if err != nil {
		return nil, errors.Join(fmt.Errorf("%s: %w", filepath.Base(name), err), errors.New(stderr.String()))
	}
	return data, nil
}

func underlying(t *types.Type) *types.Type {
	for t.Kind == types.Alias {
		t = t.Underlying
	}
	return t
}
