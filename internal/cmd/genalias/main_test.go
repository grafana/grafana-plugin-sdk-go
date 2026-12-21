package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestGeneratedAliasesBuild generates the aliases a package would keep if it moved, for two
// packages of this module, and checks that they build: every exported declaration, generic
// types and functions included, gets an alias that type-checks.
func TestGeneratedAliasesBuild(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go vet")
	}
	const module = "github.com/grafana/grafana-plugin-sdk-go/v3"
	root := filepath.Join("..", "..", "..")
	for _, tc := range []struct{ src, alias, pkg, want string }{
		{src: "resourceclient", alias: "resourceclient", pkg: "oldclient", want: "func NewClientRegistry("},
		{src: "genproto/v3/plugin", alias: "pluginproto", pkg: "oldproto", want: "type CheckHealthRequest = pluginproto.CheckHealthRequest"},
	} {
		t.Run(tc.src, func(t *testing.T) {
			got, err := Generate(filepath.Join(root, tc.src), module+"/"+tc.src, tc.alias, tc.pkg)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"//go:fix inline", tc.want} {
				if !bytes.Contains(got, []byte(want)) {
					t.Errorf("the aliases of %s lack %q", tc.src, want)
				}
			}
			// The package must be in this module, so that it builds against the package it aliases.
			dir, err := os.MkdirTemp(".", tc.pkg)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(dir) })
			if err := os.WriteFile(filepath.Join(dir, "aliases_gen.go"), got, 0o600); err != nil { // #nosec G703 -- a directory this test created
				t.Fatal(err)
			}
			pkg := "./" + filepath.Base(dir)
			if out, err := exec.Command("go", "vet", pkg).CombinedOutput(); err != nil { // #nosec G204 -- the package this test wrote
				t.Errorf("go vet %s: %v\n%s", pkg, err, out)
			}
		})
	}
}

func TestGroupPackageAliases(t *testing.T) {
	d := decls{kindPrefix: "Widget"}
	for name, want := range map[string]string{
		"Widget": "Widget", "WidgetList": "WidgetList", "NewWidget": "NewWidget", "WidgetSpec": "Spec", "NewWidgetSpec": "NewSpec", "WidgetKind": "Kind", "WidgetSchema": "Schema", "APIGroup": "APIGroup",
	} {
		if got := d.oldName(name); got != want {
			t.Errorf("oldName(%q) = %q, want %q", name, got, want)
		}
	}
}
