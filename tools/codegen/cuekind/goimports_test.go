package cuekind

import (
	"go/ast"
	goparser "go/parser"
	"go/token"
	"path"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

var majorVersion = regexp.MustCompile(`^v[0-9]+$`)

// TestGeneratedGoHasNoUnknownQualifiers checks that generated Go files qualify names only with
// their own imports. goimports processes one file at a time, so it reads X in X.Y as a package
// when X is declared in another generated file, such as GroupVersion in constants_gen.go, and
// then searches the whole module cache for it: seconds for each file.
func TestGeneratedGoHasNoUnknownQualifiers(t *testing.T) {
	p, err := NewParser(testingCue(t), true)
	require.NoError(t, err)
	for _, manifest := range []string{"testManifest", "customManifest"} {
		kinds, err := p.ManifestParser().Parse(manifest)
		require.NoError(t, err)
		for _, groupKinds := range []bool{true, false} {
			files, err := ManifestGoGenerator(ManifestGoGeneratorConfig{
				Package: "manifestdata", IncludeSchemas: true, ProjectRepo: "codegen-tests",
				GoGenPath: "pkg/generated", ManifestGoFilePath: "manifestdata", GroupKinds: groupKinds,
				SkipImportsProcess: true,
			}).Generate(kinds...)
			require.NoError(t, err)
			for _, f := range files {
				if !strings.HasSuffix(f.RelativePath, ".go") {
					continue
				}
				for _, name := range unknownQualifiers(t, f.Data) {
					t.Errorf("%s (%s): %s.X refers to a name declared in another file; goimports will search the module cache for a package %q",
						f.RelativePath, manifest, name, name)
				}
			}
		}
	}
}

// unknownQualifiers returns the X of each X.Y in src where X is neither declared in src nor
// the name of one of its imports.
func unknownQualifiers(t *testing.T, src []byte) []string {
	t.Helper()
	file, err := goparser.ParseFile(token.NewFileSet(), "", src, 0)
	require.NoError(t, err)
	imported := map[string]bool{}
	for _, imp := range file.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		require.NoError(t, err)
		if imp.Name != nil {
			imported[imp.Name.Name] = true
			continue
		}
		base := path.Base(p)
		if majorVersion.MatchString(base) {
			base = path.Base(path.Dir(p))
		}
		imported[base] = true
	}
	seen := map[string]bool{}
	var unknown []string
	ast.Inspect(file, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		x, ok := sel.X.(*ast.Ident)
		if !ok || x.Obj != nil || imported[x.Name] || seen[x.Name] { //nolint:staticcheck // Obj is the parser's own resolution, which is what goimports relies on.
			return true
		}
		seen[x.Name] = true
		unknown = append(unknown, x.Name)
		return true
	})
	return unknown
}
