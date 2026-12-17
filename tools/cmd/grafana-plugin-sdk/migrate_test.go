package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain lets the test binary stand in for the CLI when migrate runs it as the inline driver.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == inlineDriverArg {
		runInlineDriver()
		return
	}
	os.Exit(m.Run())
}

// TestMigrateFromV3MovesOldNames runs migrate --from v3 on code that uses each of the SDK's old
// names (testdata/migrate/v3/before.go.txt) and compares the result with
// testdata/migrate/v3/after.go.txt.
// The sample nests calls of old functions, which go fix -inline leaves alone.
func TestMigrateFromV3MovesOldNames(t *testing.T) {
	if testing.Short() {
		t.Skip("loads and type-checks packages")
	}
	before, err := os.ReadFile(filepath.Join("testdata", "migrate", "v3", "before.go.txt"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join("testdata", "migrate", "v3", "after.go.txt"))
	if err != nil {
		t.Fatal(err)
	}

	// The package must be in this module, so that it builds against the SDK it replaces.
	dir, err := os.MkdirTemp(".", "fixme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	file := filepath.Join(dir, "fixme.go")
	if err := os.WriteFile(file, before, 0o600); err != nil { // #nosec G703 -- a directory this test created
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
	for _, old := range []string{"/v3/apiclient\"", "/v3/backend/status\"", "/v3/genproto/pluginv3\"", "plugin.Serve", "plugin.HealthCheckHandler"} {
		if strings.Contains(string(got), old) {
			t.Errorf("migrate left %s", old)
		}
	}
	if out, err := exec.Command("go", "vet", pkg).CombinedOutput(); err != nil { // #nosec G204 -- the package this test wrote
		t.Errorf("go vet %s: %v\n%s", pkg, err, out)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("migrate output differs from testdata/migrate/v3/after.go.txt:\n%s", got)
	}
}

// TestMigrateFrom checks that migrate needs --from, and names the guide for sources it cannot
// port yet.
func TestMigrateFrom(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, `required flag(s) "from" not set`},
		{[]string{"--from", "v2"}, `unknown --from "v2"`},
		{[]string{"--from", "v0"}, "from-plugin-sdk-v0.md"},
		{[]string{"--from", "app-sdk"}, "from-app-sdk.md"},
		{[]string{"--from", "v3", "--check"}, "--check is available only with --from app-sdk"},
		{[]string{"--from", "app-sdk", "--json"}, "--json needs --check"},
	} {
		cmd := newMigrateCmd()
		cmd.SetArgs(tc.args)
		cmd.SetOut(&bytes.Buffer{})
		cmd.SetErr(&bytes.Buffer{})
		err := cmd.Execute()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("migrate %v: got %v, want an error containing %q", tc.args, err, tc.want)
		}
	}
}
