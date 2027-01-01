package gotypes

import (
	"fmt"
	"go/ast"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	deepcopy "k8s.io/code-generator/cmd/deepcopy-gen/generators"
	"k8s.io/gengo/v2/generator"
	"k8s.io/gengo/v2/types"
	"k8s.io/kube-openapi/cmd/openapi-gen/args"
	"k8s.io/kube-openapi/pkg/generators"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
)

const (
	header          = "//\n// " + generatedBy + ". DO NOT EDIT.\n//\n\n"
	resourcePath    = "github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	runtimeObject   = "k8s.io/apimachinery/pkg/runtime.Object"
	interfacesTag   = "+k8s:deepcopy-gen:interfaces="
	deepCopyFile    = "deepcopy_gen.go"
	definitionsFile = "openapi_gen.go"
	definitionsFunc = "GetOpenAPIDefinitions"
)

// tagged lists the author's types that a tag of a Kubernetes generator selects: a package tag
// selects every exported type that does not opt out.
func (u *universe) tagged(tag, packageValue string) []*types.Type {
	all := hasMarker(u.pkg.Comments, tag+"="+packageValue)
	var out []*types.Type
	for _, name := range slices.Sorted(maps.Keys(u.pkg.Types)) {
		t := u.pkg.Types[name]
		if !u.authored(t) || !ast.IsExported(name) || typeTag(t, tag+"=false") {
			continue
		}
		if all || typeTag(t, tag+"=true") {
			out = append(out, t)
		}
	}
	return out
}

func typeTag(t *types.Type, tag string) bool {
	return hasMarker(t.CommentLines, tag) || hasMarker(t.SecondClosestCommentLines, tag)
}

// authored reports whether the author's files declare the type, or generate completes them with it. A Go alias of another package's
// type has that type's name.
func (u *universe) authored(t *types.Type) bool {
	return t.Name.Package == u.pkg.Path && (u.declared[t.Name.Name] || u.written[t])
}

// taggedModels are the struct types that the package's openapi-gen tags select.
func (u *universe) taggedModels() []*types.Type {
	return slices.DeleteFunc(u.tagged("k8s:openapi-gen", "true"), func(t *types.Type) bool { return t.Kind != types.Struct })
}

// copyableKind reports whether deepcopy-gen can copy a kind's object.
func (u *universe) copyableKind(kind string, members []types.Member) bool {
	for _, name := range []string{kind, kind + "List"} {
		if t := u.pkg.Types[name]; u.declared[name] && t != nil && typeTag(t, "k8s:deepcopy-gen=false") {
			return false
		}
	}
	return !slices.ContainsFunc(members, func(m types.Member) bool { return !u.copyable(m.Type, nil) })
}

// copyable reports whether deepcopy-gen can copy a field of type t. It exits the program on some
// types that it cannot copy, such as any, and writes a call to a missing method for others.
func (u *universe) copyable(t *types.Type, seen []*types.Type) bool {
	if t.Methods["DeepCopy"] != nil || t.Methods["DeepCopyInto"] != nil || slices.Contains(seen, t) {
		return true
	}
	seen = append(slices.Clip(seen), t)
	switch t.Kind {
	case types.Builtin:
		return true
	case types.Alias:
		return u.copyable(t.Underlying, seen)
	case types.Map:
		return t.Key.IsAssignable() && u.copyableElem(t.Elem, seen)
	case types.Pointer:
		return underlying(t.Elem).Kind != types.Interface && u.copyableElem(t.Elem, seen)
	case types.Slice:
		return u.copyableElem(t.Elem, seen)
	case types.Array:
		return t.Elem.IsAssignable()
	case types.Interface:
		return t.Methods["DeepCopy"+t.Name.Name] != nil
	case types.Struct:
		if t.IsAssignable() {
			return true
		}
		return u.authored(t) && ast.IsExported(t.Name.Name) && !typeTag(t, "k8s:deepcopy-gen=false") &&
			!slices.ContainsFunc(t.Members, func(m types.Member) bool { return !u.copyable(m.Type, seen) })
	}
	return false
}

// copyableElem is copyable for what a map, slice or pointer holds. deepcopy-gen copies arrays only as fields.
func (u *universe) copyableElem(t *types.Type, seen []*types.Type) bool {
	return underlying(t).Kind != types.Array && u.copyable(t, seen)
}

// copied collects the package's struct types that copying a value of type t copies.
func (u *universe) copied(t *types.Type, out map[*types.Type]bool) {
	switch t.Kind {
	case types.Pointer, types.Slice, types.Map:
		u.copied(t.Elem, out)
	case types.Alias:
		u.copied(t.Underlying, out)
	case types.Struct:
		if !u.authored(t) || out[t] {
			return
		}
		out[t] = true
		for _, m := range t.Members {
			u.copied(m.Type, out)
		}
	}
}

// files writes what Kubernetes' generators write for the package and its author did not: the deep
// copies of its types, and with openAPI also GetOpenAPIDefinitions.
func (u *universe) files(kinds []codegen.GoPackageKind, openAPI bool) (map[string][]byte, error) {
	objects, err := u.objects(kinds)
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	if openAPI && !u.declared[definitionsFunc] {
		if out[definitionsFile], err = u.openAPIFile(objects); err != nil {
			return nil, fmt.Errorf("%s of %s: %w", definitionsFunc, u.pkg.Path, err)
		}
	}
	data, err := u.deepCopyFile(kinds)
	if err != nil {
		return nil, fmt.Errorf("deep copies of %s: %w", u.pkg.Path, err)
	}
	if data != nil {
		out[deepCopyFile] = data
	}
	return out, nil
}

// objects returns the kinds' object and list types. The ones the author does not declare are
// added to the package as generate writes them: see templates/goobject.tmpl.
func (u *universe) objects(kinds []codegen.GoPackageKind) ([]*types.Type, error) {
	meta := func(name, tags string) (types.Member, error) {
		t := u.context.Universe.Type(types.Name{Package: metav1Path, Name: name})
		if t.Kind != types.Struct {
			return types.Member{}, fmt.Errorf("%s.%s is not loaded", metav1Path, name)
		}
		return types.Member{Name: name, Embedded: true, Type: t, Tags: `json:"` + tags + `"`}, nil
	}
	typeMeta, err := meta("TypeMeta", ",inline")
	if err != nil {
		return nil, err
	}
	objectMeta, err := meta("ObjectMeta", "metadata")
	if err != nil {
		return nil, err
	}
	listMeta, err := meta("ListMeta", "metadata")
	if err != nil {
		return nil, err
	}
	var out []*types.Type
	for _, kind := range kinds {
		object := u.pkg.Types[kind.Kind]
		if !u.declared[kind.Kind] {
			members, err := u.members(kind.Kind)
			if err != nil {
				return nil, err
			}
			object = u.write(kind.Kind, types.Type{
				Name: types.Name{Package: u.pkg.Path, Name: kind.Kind}, Kind: types.Struct,
				CommentLines: []string{kind.Kind + " is an object with the spec and status this package declares."},
				Members:      append([]types.Member{typeMeta, objectMeta}, members...),
			})
			if kind.SecureMap {
				if _, err := u.context.LoadPackages(resourcePath); err != nil {
					return nil, err
				}
				value := u.context.Universe.Type(types.Name{Package: resourcePath, Name: "InlineSecureValue"})
				object.Members = append(object.Members, types.Member{
					Name: "Secure", Tags: `json:"secure,omitempty"`,
					CommentLines: []string{"Secure holds secret operations or references for " + kind.Kind + "."},
					Type:         &types.Type{Name: types.Name{Name: "map[string]" + value.String()}, Kind: types.Map, Key: types.String, Elem: value},
				})
			}
		}
		list := u.pkg.Types[kind.Kind+"List"]
		if !u.declared[kind.Kind+"List"] {
			list = u.write(kind.Kind+"List", types.Type{
				Name: types.Name{Package: u.pkg.Path, Name: kind.Kind + "List"}, Kind: types.Struct,
				CommentLines: []string{kind.Kind + "List is a list of " + kind.Kind + " objects."},
				Members: []types.Member{typeMeta, listMeta, {
					Name: "Items", Tags: `json:"items"`,
					Type: &types.Type{Name: types.Name{Name: "[]" + object.String()}, Kind: types.Slice, Elem: object},
				}},
			})
		}
		out = append(out, object, list)
	}
	return out, nil
}

// write gives a type of the package the form in which generate writes it. Other types can hold the
// one that is there, so it stays the same value.
func (u *universe) write(name string, t types.Type) *types.Type {
	out := u.pkg.Types[name]
	if out == nil {
		out = &types.Type{}
		u.pkg.Types[name] = out
	}
	*out = t
	u.written[out] = true
	return out
}

// openAPIFile writes GetOpenAPIDefinitions for the kinds, the types they use, the types of routes and
// those that the package's openapi-gen tags select.
func (u *universe) openAPIFile(objects []*types.Type) ([]byte, error) {
	described := map[types.Name]*types.Type{}
	for _, t := range objects {
		u.reach(t, described)
	}
	for _, t := range u.models() {
		u.reach(t, described)
	}
	defer normalize(described)()
	var order []*types.Type
	for name, t := range described {
		if name.Package != u.pkg.Path || !ast.IsExported(name.Name) {
			continue
		}
		order = append(order, t)
		// generate writes the names that the author did not.
		if t.Methods["OpenAPIModelName"] == nil {
			if t.Methods == nil {
				t.Methods = map[string]*types.Type{}
			}
			t.Methods["OpenAPIModelName"] = &types.Type{
				Name: types.Name{Name: "OpenAPIModelName"}, Kind: types.Func,
				Signature: &types.Signature{Receiver: t, Results: []*types.ParamResult{{Type: types.String}}},
			}
		}
	}
	return u.execute(order, definitionsFile, func(c *generator.Context, dir string) *generator.SimpleTarget {
		target := generators.GetOpenAPITargets(c, &args.Args{
			OutputDir: dir, OutputPkg: u.pkg.Path, OutputFile: definitionsFile, ReportFilename: os.DevNull,
		}, []byte(header))[0].(*generator.SimpleTarget)
		target.FilterFunc = nil
		return target
	})
}

// deepCopyFile writes the deep copy methods that the author did not. It returns nil when there are none.
func (u *universe) deepCopyFile(kinds []codegen.GoPackageKind) ([]byte, error) {
	selected := map[*types.Type]bool{}
	for _, t := range u.tagged("k8s:deepcopy-gen", "package") {
		if t.Kind == types.Struct || t.Kind == types.Alias && underlying(t).Kind != types.Builtin {
			selected[t] = true
		}
	}
	for _, kind := range kinds {
		members, err := u.members(kind.Kind)
		if err != nil {
			return nil, err
		}
		for _, m := range members {
			u.copied(m.Type, selected)
		}
		copyable := u.copyableKind(kind.Kind, members)
		for _, name := range []string{kind.Kind, kind.Kind + "List"} {
			t := u.pkg.Types[name]
			delete(selected, t)
			if !copyable {
				continue // The object has methods that copy with reflection.
			}
			selected[t] = true
			if tag := interfacesTag + runtimeObject; !typeTag(t, tag[1:]) {
				t.CommentLines = append(slices.Clone(t.CommentLines), tag)
			}
		}
	}
	var order []*types.Type
	for t := range selected {
		name := t.Name.Name
		if !ast.IsExported(name) || typeTag(t, "k8s:deepcopy-gen=false") || (t.Methods["DeepCopy"] == nil && !u.copyableType(t)) {
			continue
		}
		// deepcopy-gen adds the interface's method even to a type that has it.
		if u.declared[name+".DeepCopyObject"] {
			isTag := func(line string) bool { return strings.HasPrefix(strings.TrimSpace(line), interfacesTag) }
			t.CommentLines = slices.DeleteFunc(slices.Clone(t.CommentLines), isTag)
			t.SecondClosestCommentLines = slices.DeleteFunc(slices.Clone(t.SecondClosestCommentLines), isTag)
		} else if u.pkg.Types[name] == t && hasInterfaces(t) {
			order = append(order, t)
			continue
		}
		if t.Methods["DeepCopy"] == nil || t.Methods["DeepCopyInto"] == nil {
			order = append(order, t)
		}
	}
	if len(order) == 0 {
		return nil, nil
	}
	return u.execute(order, deepCopyFile, func(_ *generator.Context, dir string) *generator.SimpleTarget {
		return &generator.SimpleTarget{
			PkgPath: u.pkg.Path, PkgDir: dir, HeaderComment: []byte(header),
			GeneratorsFunc: func(*generator.Context) []generator.Generator {
				return []generator.Generator{deepcopy.NewGenDeepCopy(deepCopyFile, u.pkg.Path, true, false)}
			},
		}
	})
}

func hasInterfaces(t *types.Type) bool {
	return slices.ContainsFunc(slices.Concat(t.CommentLines, t.SecondClosestCommentLines), func(line string) bool {
		return strings.HasPrefix(strings.TrimSpace(line), interfacesTag)
	})
}

// copyableType reports whether deepcopy-gen can write the methods of a type.
func (u *universe) copyableType(t *types.Type) bool {
	if t.Kind != types.Struct {
		return u.copyable(t, nil)
	}
	return !slices.ContainsFunc(t.Members, func(m types.Member) bool { return !u.copyable(m.Type, []*types.Type{t}) })
}

// execute runs a generator on the types and returns the file it writes.
func (u *universe) execute(order []*types.Type, file string, target func(c *generator.Context, dir string) *generator.SimpleTarget) ([]byte, error) {
	dir, err := os.MkdirTemp("", "gotypes-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	slices.SortFunc(order, func(a, b *types.Type) int { return strings.Compare(a.Name.Name, b.Name.Name) })
	c := *u.context
	c.Order = order
	t := target(&c, dir)
	t.PkgName = u.pkg.Name
	if err := c.ExecuteTarget(t); err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(dir, file)) // #nosec G304 -- a file the generator wrote in the temporary directory
}
