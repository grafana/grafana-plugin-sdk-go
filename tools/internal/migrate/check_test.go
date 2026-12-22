package migrate

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode"
)

// TestCheck checks the plugins in testdata/app-sdk and testdata/v0 against stub SDK, client-go
// and shared library modules, and compares the reports with the .md files next to them. Set
// UPDATE_GOLDEN=1 to rewrite those files.
func TestCheck(t *testing.T) {
	if testing.Short() {
		t.Skip("loads and type-checks packages")
	}
	// Copy the modules, so the go command can write to them.
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("testdata")); err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off")

	for _, tc := range []struct {
		app     string
		verdict Verdict
	}{
		{"app-sdk/stay", VerdictStay},
		{"app-sdk/decide", VerdictDecide},
		{"app-sdk/ready", VerdictReady},
		{"app-sdk/project", VerdictReady},
		{"app-sdk/frontend", VerdictReady},
		{"v0/app", VerdictReady},
		{"v0/datasource", VerdictBlocked},
		{"v0/frontend", VerdictReady},
	} {
		t.Run(tc.app, func(t *testing.T) {
			report, err := Check(Options{Dir: filepath.Join(dir, tc.app), Env: env})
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
			golden := filepath.Join("testdata", tc.app+".md")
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

// TestCheckNoModule checks that a directory without Go packages or CUE sources is an error, not
// a report.
func TestCheckNoModule(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the go command")
	}
	_, err := Check(Options{Dir: t.TempDir(), Env: append(os.Environ(), "GOWORK=off")})
	if err == nil {
		t.Fatal("no error for a directory without Go packages")
	}
}

func TestPackageRule(t *testing.T) {
	for path, want := range map[string]Action{
		"github.com/grafana/grafana-app-sdk/app/appmanifest/v1alpha2": ActionManual,
		"github.com/grafana/grafana-app-sdk/resource":                 ActionMove,
		"github.com/grafana/grafana-app-sdk/operator":                 ActionDrop,
		"github.com/grafana/grafana-app-sdk/operator/sub":             ActionDrop,
		"github.com/grafana/grafana-app-sdk/k8s/cache":                ActionStay,
		"github.com/grafana/grafana-app-sdk/plugin/client/v3":         ActionUnmapped,
		"github.com/grafana/grafana-plugin-sdk-go/backend":            ActionMove,
		"github.com/grafana/grafana-plugin-sdk-go/backend/app":        ActionManual,
		"k8s.io/client-go/kubernetes":                                 ActionStay,
		"k8s.io/client-go/rest":                                       ActionManual,
		"github.com/grafana/grafana-plugin-sdk-go/v3/resource":        "",
		"k8s.io/apimachinery/pkg/runtime":                             "",
	} {
		r, ok := rules.packageRule(path)
		if !ok {
			r.Action = ""
		}
		if r.Action != want {
			t.Errorf("%s: %q, want %q", path, r.Action, want)
		}
	}
}

// TestRuleGuides checks that each rule links to a heading of its guide, so that the report's
// links keep working when a guide changes.
func TestRuleGuides(t *testing.T) {
	anchors := make(map[string]bool)
	for _, guide := range []string{"README.md", "from-app-sdk.md", "from-plugin-sdk-v0.md"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "migrating", guide)) // #nosec G304 -- a guide in this repository
		if err != nil {
			t.Fatal(err)
		}
		anchors[guideBase+guide] = true
		for line := range strings.Lines(string(data)) {
			if heading, ok := strings.CutPrefix(line, "#"); ok {
				anchors[guideBase+guide+"#"+anchor(strings.TrimLeft(heading, "# "))] = true
			}
		}
	}
	for _, r := range slices.Concat(rules.packages, slices.Collect(maps.Values(rules.symbols))) {
		if url := r.Guide; url != "" && !anchors[url] {
			t.Errorf("%s links to %s, which is not a heading", r.Name, r.Guide)
		}
	}
}

// anchor is GitHub's anchor for a Markdown heading.
func anchor(heading string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(heading)) {
		switch {
		case r == ' ':
			b.WriteRune('-')
		case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		}
	}
	return b.String()
}
