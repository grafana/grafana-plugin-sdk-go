package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain lets the test binary stand in for the CLI when fix runs it as the inline driver.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == inlineDriverArg {
		runInlineDriver()
		return
	}
	os.Exit(m.Run())
}

// TestFixMovesOldNames runs fix on code (testdata/fix/before.go.txt) that uses old names of SDK
// declarations, kept as //go:fix inline aliases in package old (testdata/fix/old.go.txt), as an
// SDK package that moved keeps them. It compares the result with testdata/fix/after.go.txt.
// The sample nests calls of old functions, which go fix -inline leaves alone.
func TestFixMovesOldNames(t *testing.T) {
	if testing.Short() {
		t.Skip("loads and type-checks packages")
	}
	before, err := os.ReadFile(filepath.Join("testdata", "fix", "before.go.txt"))
	if err != nil {
		t.Fatal(err)
	}
	oldSrc, err := os.ReadFile(filepath.Join("testdata", "fix", "old.go.txt"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join("testdata", "fix", "after.go.txt"))
	if err != nil {
		t.Fatal(err)
	}

	// The package must be in this module, so that it builds against the SDK it replaces.
	dir, err := os.MkdirTemp(".", "fixme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	oldDir := filepath.Join(dir, "old")
	if err := os.Mkdir(oldDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldDir, "old.go"), oldSrc, 0o600); err != nil { // #nosec G703 -- a directory this test created
		t.Fatal(err)
	}
	oldPkg := "github.com/grafana/grafana-plugin-sdk-go/tools/v3/cmd/grafana-plugin-sdk/" + filepath.Base(dir) + "/old"
	file := filepath.Join(dir, "fixme.go")
	if err := os.WriteFile(file, bytes.ReplaceAll(before, []byte("OLDPKG"), []byte(oldPkg)), 0o600); err != nil { // #nosec G703 -- a directory this test created
		t.Fatal(err)
	}
	pkg := "./" + filepath.Base(dir)

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	if err := runFixPasses(self, []string{pkg}, &stderr); err != nil {
		t.Fatalf("%v\n%s", err, stderr.String())
	}

	got, err := os.ReadFile(file) // #nosec G304 -- the file this test wrote
	if err != nil {
		t.Fatal(err)
	}
	for _, old := range []string{oldPkg, "old."} {
		if strings.Contains(string(got), old) {
			t.Errorf("fix left %s", old)
		}
	}
	if out, err := exec.Command("go", "vet", pkg).CombinedOutput(); err != nil { // #nosec G204 -- the package this test wrote
		t.Errorf("go vet %s: %v\n%s", pkg, err, out)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("fix output differs from testdata/fix/after.go.txt:\n%s", got)
	}
}
