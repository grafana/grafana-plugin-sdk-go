package migrate

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// TestCheckAppSDK checks the apps in testdata/app-sdk against stub grafana-app-sdk,
// client-go and shared library modules, and compares the reports with the .md files
// next to them. Set UPDATE_GOLDEN=1 to rewrite those files.
func TestCheckAppSDK(t *testing.T) {
	if testing.Short() {
		t.Skip("loads and type-checks packages")
	}
	// Copy the modules, so the go command can write to them.
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("testdata", "app-sdk"))); err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off")

	for _, tc := range []struct {
		app     string
		verdict Verdict
	}{
		{"stay", VerdictStay},
		{"decide", VerdictDecide},
		{"ready", VerdictReady},
	} {
		t.Run(tc.app, func(t *testing.T) {
			report, err := Check(Options{From: "app-sdk", Dir: filepath.Join(dir, tc.app), Env: env})
			if err != nil {
				t.Fatal(err)
			}
			if len(report.LoadErrors) > 0 {
				t.Fatalf("load errors: %v", report.LoadErrors)
			}
			if report.Verdict != tc.verdict {
				t.Errorf("verdict %s, want %s", report.Verdict, tc.verdict)
			}
			var got bytes.Buffer
			if err := report.WriteMarkdown(&got); err != nil {
				t.Fatal(err)
			}
			golden := filepath.Join("testdata", "app-sdk", tc.app+".md")
			if os.Getenv("UPDATE_GOLDEN") != "" {
				if err := os.WriteFile(golden, got.Bytes(), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(golden) // #nosec G304 -- a file of this test
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got.Bytes(), want) {
				t.Errorf("report differs from %s:\n%s", golden, got.String())
			}
		})
	}
}

// TestCheckNoModule checks that a directory without Go packages is an error, not a report.
func TestCheckNoModule(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the go command")
	}
	_, err := Check(Options{From: "app-sdk", Dir: t.TempDir(), Env: append(os.Environ(), "GOWORK=off")})
	if err == nil {
		t.Fatal("no error for a directory without Go packages")
	}
}

func TestPackageRule(t *testing.T) {
	for path, want := range map[string]Action{
		"github.com/grafana/grafana-app-sdk/resource":          ActionMove,
		"github.com/grafana/grafana-app-sdk/operator":          ActionDrop,
		"github.com/grafana/grafana-app-sdk/operator/sub":      ActionDrop,
		"github.com/grafana/grafana-app-sdk/k8s/cache":         ActionStay,
		"github.com/grafana/grafana-app-sdk/plugin/client/v3":  ActionUnmapped,
		"github.com/grafana/grafana-plugin-sdk-go/backend":     ActionManual,
		"k8s.io/client-go/kubernetes":                          ActionStay,
		"k8s.io/client-go/rest":                                ActionManual,
		"github.com/grafana/grafana-plugin-sdk-go/v3/resource": "",
		"k8s.io/apimachinery/pkg/runtime":                      "",
	} {
		r, ok := appSDK.packageRule(path)
		if !ok {
			r.Action = ""
		}
		if r.Action != want {
			t.Errorf("%s: %q, want %q", path, r.Action, want)
		}
	}
}
