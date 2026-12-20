package migrate

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRewrite rewrites copies of apps in testdata/app-sdk, and compares the files it writes
// with the .rewrite.txt file next to each app. Set UPDATE_GOLDEN=1 to rewrite those files.
func TestRewrite(t *testing.T) {
	if testing.Short() {
		t.Skip("loads and type-checks packages")
	}
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("testdata", "app-sdk"))); err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off")

	for _, app := range []string{"ready", "project", "decide"} {
		t.Run(app, func(t *testing.T) {
			opts := Options{From: "app-sdk", Dir: filepath.Join(dir, app), Env: env}
			res, err := Rewrite(opts)
			if err != nil {
				t.Fatal(err)
			}
			if len(res.LoadErrors) > 0 {
				t.Fatalf("load errors: %v", res.LoadErrors)
			}
			var b strings.Builder
			fmt.Fprintf(&b, "Rewrote %d uses and marked %d in %d files.\n", res.Uses, res.Marked, len(res.Files))
			for _, f := range res.Files {
				data, err := os.ReadFile(filepath.Join(opts.Dir, f)) // #nosec G304 -- a file of this test
				if err != nil {
					t.Fatal(err)
				}
				fmt.Fprintf(&b, "-- %s --\n%s", f, data)
			}
			golden := filepath.Join("testdata", "app-sdk", app+".rewrite.txt")
			if os.Getenv("UPDATE_GOLDEN") != "" {
				if err := os.WriteFile(golden, []byte(b.String()), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(golden) // #nosec G304 -- a file of this test
			if err != nil {
				t.Fatal(err)
			}
			if b.String() != string(want) {
				t.Errorf("rewritten files differ from %s:\n%s", golden, b.String())
			}

			// A second run changes nothing.
			again, err := Rewrite(opts)
			if err != nil {
				t.Fatal(err)
			}
			if len(again.Files) > 0 {
				t.Errorf("a second run rewrote %v", again.Files)
			}
		})
	}
}
