package migrate

import (
	"go/token"
	"os"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"

	// TestV3Names loads gtime dynamically. Keep its dependencies in the standalone tools module.
	_ "github.com/grafana/grafana-plugin-sdk-go/v3/backend/gtime"
)

// TestV3Names checks that v3names.txt lists the exported names of each v3 package that a rule
// moves a package or a name to. Set UPDATE_GOLDEN=1 to rewrite it.
func TestV3Names(t *testing.T) {
	if testing.Short() {
		t.Skip("loads and type-checks packages")
	}
	var targets []string
	for _, r := range appSDK.packages {
		if r.Action == ActionMove && r.To != "" && !slices.Contains(targets, r.To) {
			targets = append(targets, r.To)
		}
	}
	for _, r := range appSDK.symbols {
		if r.Action != ActionMove || strings.HasPrefix(r.Name, "*.") {
			continue
		}
		if pkg := r.To[:strings.LastIndex(r.To, ".")]; !slices.Contains(targets, pkg) {
			targets = append(targets, pkg)
		}
	}
	slices.Sort(targets)
	pkgs, err := packages.Load(&packages.Config{Mode: packages.NeedName | packages.NeedTypes}, targets...)
	if err != nil {
		t.Fatal(err)
	}
	blocks := make(map[string]string, len(pkgs))
	for _, pkg := range pkgs {
		if len(pkg.Errors) > 0 {
			t.Fatalf("%s: %v", pkg.PkgPath, pkg.Errors)
		}
		var b strings.Builder
		b.WriteString(pkg.PkgPath + "\n")
		scope := pkg.Types.Scope()
		for _, n := range scope.Names() {
			if !token.IsExported(n) {
				continue
			}
			b.WriteString("\t" + n)
			if sig := funcSignature(scope.Lookup(n), func(p string) string { return p }); sig != "" {
				b.WriteString("\t" + sig)
			}
			b.WriteString("\n")
		}
		blocks[pkg.PkgPath] = b.String()
	}
	var b strings.Builder
	for _, p := range targets {
		block, ok := blocks[p]
		if !ok {
			t.Fatalf("%s did not load", p)
		}
		b.WriteString(block)
	}
	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.WriteFile("v3names.txt", []byte(b.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	if b.String() != v3NamesFile {
		t.Error("v3names.txt is out of date: run the test with UPDATE_GOLDEN=1")
	}
}

// TestSymbolMoves checks that each rule that moves a name to a v3 package names one that the
// package declares.
func TestSymbolMoves(t *testing.T) {
	names := v3Names()
	for _, r := range appSDK.symbols {
		if r.Action != ActionMove || strings.HasPrefix(r.Name, "*.") {
			continue
		}
		i := strings.LastIndex(r.To, ".")
		pkg, name := r.To[:i], r.To[i+1:]
		declared, ok := names[pkg]
		if !ok {
			t.Errorf("%s: v3names.txt does not list %s", r.Name, pkg)
			continue
		}
		if _, ok := declared[name]; !ok {
			t.Errorf("%s moves to %s, which v3 does not declare", r.Name, r.To)
		}
	}
}

func TestShortSignature(t *testing.T) {
	for in, want := range map[string]string{
		"func(configure func() (github.com/grafana/grafana-plugin-sdk-go/v3/plugin.RunOpts, error)) error": "func(configure func() (plugin.RunOpts, error)) error",
		"func(ctx context.Context, obj k8s.io/apimachinery/pkg/runtime.Object) []*example.com/a.B":         "func(ctx context.Context, obj runtime.Object) []*a.B",
		"func(m map[string]github.com/x/y.Z, f ...github.com/x/y.Opt)":                                     "func(m map[string]y.Z, f ...y.Opt)",
	} {
		if got := shortSignature(in); got != want {
			t.Errorf("shortSignature(%q) = %q, want %q", in, got, want)
		}
	}
}
