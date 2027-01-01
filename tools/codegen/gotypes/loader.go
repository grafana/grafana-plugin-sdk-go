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
	"maps"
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

// Loader reads kinds and the types of routes from a local package. The package need not compile:
// its types can use code that generate has not written yet.
//
// A kind is either a struct with the kind's name, which holds the metadata and the fields of the
// object, or only its <Kind>Spec and optional <Kind>Status structs.
func Loader(ctx context.Context) func(codegen.GoTypesRequest) (*codegen.GoTypes, error) {
	// Versions can share a package, and loading one takes seconds.
	loaded := map[string]*codegen.GoTypes{}
	return func(request codegen.GoTypesRequest) (*codegen.GoTypes, error) {
		key := fmt.Sprintf("%+v", request)
		if out, ok := loaded[key]; ok {
			return out, nil
		}
		out, err := read(ctx, request)
		if err != nil {
			return nil, err
		}
		loaded[key] = out
		return out, nil
	}
}

func read(ctx context.Context, request codegen.GoTypesRequest) (*codegen.GoTypes, error) {
	pkg := request.Package
	if !strings.HasPrefix(pkg, "./") || !filepath.IsLocal(pkg) || strings.Contains(pkg, "...") {
		return nil, fmt.Errorf("expected a local Go package such as ./pkg/apis/widgets/v1")
	}
	// The parser logs a warning for each type alias with a comment of its own. What it logs as
	// an error it also returns.
	klog.LogToStderr(false)
	klog.SetOutput(io.Discard)
	source, err := declarations(pkg)
	if err != nil {
		return nil, err
	}
	request.Payloads = slices.DeleteFunc(slices.Clone(request.Payloads), func(name string) bool { return !source.declared[name] })
	out := &codegen.GoTypes{Kinds: map[string]*codegen.GoType{}, Payloads: map[string]*codegen.GoPayload{}}
	if len(request.Kinds)+len(request.Payloads) == 0 {
		return out, nil
	}
	if len(request.Payloads) > 0 {
		cleanup, err := source.addMissing(pkg, slices.Concat(request.Kinds, request.Generated))
		if err != nil {
			return nil, err
		}
		defer cleanup()
	}
	env, cleanup, err := without(source.replaced)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	universe, err := load(request, source, env)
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
	// The names of the version's kinds are taken, whether or not a schema was read for them.
	for _, kind := range slices.Concat(request.Kinds, request.Generated) {
		if name := universe.pkg.Path + "." + kind; definitions[name] == nil {
			definitions[name] = map[string]any{}
		}
	}
	out.Package = &codegen.GoPackage{Path: universe.pkg.Path, Declared: source.declared, Files: universe.files}
	for name, t := range universe.models() {
		if name.Package == universe.pkg.Path && ast.IsExported(name.Name) && universe.authored(t) {
			out.Package.Models = append(out.Package.Models, name.Name)
		}
	}
	slices.Sort(out.Package.Models)
	for _, kind := range request.Kinds {
		t, err := universe.kind(kind, definitions)
		if err != nil {
			return nil, fmt.Errorf("kind %s: %w", kind, err)
		}
		t.Package = out.Package
		out.Kinds[kind] = t
	}
	for name, t := range universe.payloads {
		out.Payloads[name] = universe.payload(t, definitions, slices.Concat(request.Kinds, request.Generated))
	}
	return out, nil
}

type universe struct {
	env      []string
	context  *generator.Context
	pkg      *types.Package
	declared map[string]bool
	// reached are the struct types that need a schema, by name.
	reached map[types.Name]*types.Type
	// payloads are the structs that routes use, by the name the author gave them.
	payloads map[string]*types.Type
	// written are the object and list types that generate writes.
	written map[*types.Type]bool
}

func load(request codegen.GoTypesRequest, source *source, env []string) (*universe, error) {
	pkg := request.Package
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
		u := &universe{env: env, context: c, pkg: c.Universe[path[0]], declared: source.declared, reached: map[types.Name]*types.Type{}, payloads: map[string]*types.Type{}, written: map[*types.Type]bool{}}
		u.forgetGenerated(request.Generated)
		all := map[types.Name]*types.Type{}
		for _, kind := range request.Kinds {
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
		for _, name := range request.Payloads {
			t, err := u.resolve(name, source.aliases)
			if err != nil {
				return nil, err
			}
			u.payloads[name] = t
		}
		found := u.reachPayloads(slices.Concat(request.Kinds, request.Generated))
		maps.Copy(u.reached, found)
		maps.Copy(all, found)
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

// resolve returns the struct that a route's type is, or is an alias of.
func (u *universe) resolve(name string, aliases map[string]types.Name) (*types.Type, error) {
	target := types.Name{Package: u.pkg.Path, Name: name}
	for target.Package == u.pkg.Path {
		next, ok := aliases[target.Name]
		if !ok {
			break
		}
		if target = next; target.Package == "" {
			target.Package = u.pkg.Path
		}
	}
	var t *types.Type
	if pkg := u.context.Universe[target.Package]; pkg != nil {
		t = pkg.Types[target.Name]
	}
	if t == nil || t.Kind != types.Struct {
		return nil, fmt.Errorf("%s.%s is not a struct: a route's parameters, body and response are structs", u.pkg.Path, name)
	}
	return t, nil
}

// reachPayloads returns the struct types that routes use, without the version's kinds and what only
// those use: the manifest describes them already.
func (u *universe) reachPayloads(kinds []string) map[types.Name]*types.Type {
	found := map[types.Name]*types.Type{}
	for _, kind := range kinds {
		found[types.Name{Package: u.pkg.Path, Name: kind}] = &types.Type{}
	}
	for _, t := range u.payloads {
		u.reach(t, found)
	}
	for _, kind := range kinds {
		delete(found, types.Name{Package: u.pkg.Path, Name: kind})
	}
	return found
}

// models returns the types that GetOpenAPIDefinitions describes besides the kinds'.
func (u *universe) models() map[types.Name]*types.Type {
	out := map[types.Name]*types.Type{}
	for _, t := range u.payloads {
		u.reach(t, out)
	}
	for _, t := range u.taggedModels() {
		out[t.Name] = t
	}
	return out
}

// forgetGenerated removes the methods that generate wrote in an earlier run, so that they are written
// again. It keeps those of the kinds that it writes from CUE.
func (u *universe) forgetGenerated(generated []string) {
	for name, t := range u.pkg.Types {
		if t.Name.Package != u.pkg.Path || t.Kind == types.Interface || strings.Contains(name, "[") || slices.Contains(generated, strings.TrimSuffix(name, "List")) {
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
