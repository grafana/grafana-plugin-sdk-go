package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestAliasFilesAreCurrent fails when a package that holds old names lacks an
// alias for a new declaration. Run go generate in that package to fix it.
func TestAliasFilesAreCurrent(t *testing.T) {
	const module = "github.com/grafana/grafana-plugin-sdk-go/v3"
	root := filepath.Join("..", "..", "..")
	for _, tc := range []struct{ out, src, alias, pkg string }{
		{out: "apiclient", src: "resourceclient", alias: "resourceclient", pkg: "apiclient"},
		{out: "genproto/pluginv3", src: "genproto/v3/plugin", alias: "pluginproto", pkg: "pluginv3"},
	} {
		t.Run(tc.out, func(t *testing.T) {
			want, err := Generate(filepath.Join(root, tc.src), module+"/"+tc.src, tc.alias, tc.pkg)
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(filepath.Join(root, tc.out, "aliases_gen.go")) // #nosec G304 -- a file of this module
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("%s/aliases_gen.go is out of date: run go generate ./%s", tc.out, tc.out)
			}
		})
	}
}

// TestGoFixLeavesAliasPackagesAlone keeps go fix, run on this repository, from
// rewriting the packages that hold old names. go fix skips generated files; the
// hand-written ones use the new names in their signatures, so it has nothing to do.
func TestGoFixLeavesAliasPackagesAlone(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go fix")
	}
	const module = "github.com/grafana/grafana-plugin-sdk-go/v3"
	args := []string{"fix", "-diff", module + "/apiclient", module + "/genproto/pluginv3", module + "/backend/status"}
	if out, err := exec.Command("go", args...).CombinedOutput(); err != nil { // #nosec G204 -- this test's constants
		t.Errorf("go fix would change a package of old names: %v\n%s", err, out)
	}
}
