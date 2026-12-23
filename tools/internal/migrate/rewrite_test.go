package migrate

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/cuekind"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest/manifestio"
)

// TestRewrite rewrites copies of plugins in testdata/app-sdk and testdata/v0, and compares the files it writes
// with the .rewrite.txt file next to each app. Set UPDATE_GOLDEN=1 to rewrite those files.
func TestRewrite(t *testing.T) {
	if testing.Short() {
		t.Skip("loads and type-checks packages")
	}
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("testdata")); err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off")

	for _, app := range []string{"app-sdk/ready", "app-sdk/project", "app-sdk/decide", "app-sdk/frontend", "v0/app", "v0/datasource", "v0/frontend"} {
		t.Run(app, func(t *testing.T) {
			opts := Options{Dir: filepath.Join(dir, app), Env: env}
			res, err := Rewrite(opts)
			if err != nil {
				t.Fatal(err)
			}
			if len(res.LoadErrors) > 0 {
				t.Fatalf("load errors: %v", res.LoadErrors)
			}
			var b strings.Builder
			fmt.Fprintf(&b, "Rewrote %d uses and marked %d in %d files.\n", res.Uses, res.Marked, len(res.Files))
			if res.NoGoModule {
				b.WriteString("No Go module.\n")
			}
			for _, f := range res.Removed {
				fmt.Fprintf(&b, "Removed %s\n", f)
			}
			for _, f := range res.Files {
				data, err := os.ReadFile(filepath.Join(opts.Dir, f)) // #nosec G304 -- a file of this test
				if err != nil {
					t.Fatal(err)
				}
				fmt.Fprintf(&b, "-- %s --\n%s", f, data)
			}
			golden := filepath.Join("testdata", app+".rewrite.txt")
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

			switch app {
			case "app-sdk/project":
				checkMigratedKinds(t, filepath.Join(opts.Dir, "kinds"))
			case "v0/app":
				// plugin.json's iam.permissions, as legacy IAM grants in the manifest's access.
				m := migratedManifest(t, filepath.Join(opts.Dir, "kinds"))
				require.Equal(t, []manifest.Permission{{Action: "folders:read", Scope: "folders:*"}, {Action: "alert.provisioning:read"}}, m.Access.Permissions)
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

// migratedManifest generates the plugin manifest from the CUE package that migrate wrote in dir.
func migratedManifest(t *testing.T, dir string) manifest.PluginManifest {
	t.Helper()
	source, err := cuekind.LoadCue(os.DirFS(dir))
	require.NoError(t, err)
	parser, err := cuekind.NewParser(source)
	require.NoError(t, err)
	raw, err := parser.PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	m, err := manifestio.Read(bytes.NewReader(raw))
	require.NoError(t, err)
	return m
}

func checkMigratedKinds(t *testing.T, dir string) {
	t.Helper()
	m := migratedManifest(t, dir)
	require.Len(t, m.APIs, 2)
	// plugin.json's iam.permissions join the access that refers to the app-sdk manifest.
	require.Equal(t, []manifest.Permission{{Action: "teams:read", Scope: "teams:*"}}, m.Access.Permissions)
	// The app's runners, in the order it adds them, with the target each Target method returns.
	require.Equal(t, []manifest.Runnable{
		{Target: "jobs", Description: "Runs wiring.jobs."},
		{Target: "sweeper", Description: "Runs wiring.sweeper."},
	}, m.Runnables)
	widget := m.APIs[1].Kinds["Widget"]
	require.NotNil(t, widget.ClusterScoped)
	require.True(t, widget.ClusterScoped.UserReadable)
	require.False(t, widget.Capabilities.HasTrashEndpoint())
	require.Equal(t, 2, widget.Capabilities.Embed.ReembedVersion)
	require.Equal(t, "spec.name", widget.Versions["v1"].Embed.Fields[0].Path)
	// app-sdk's validator and mutator become plugin hooks for the versions that declared them.
	require.Len(t, widget.Hooks.Validation, 1)
	require.Equal(t, []manifest.AdmissionOperation{"CREATE", "UPDATE"}, widget.Hooks.Validation[0].Operations)
	require.Equal(t, "plugin", widget.Hooks.Validation[0].Versions["v1"].Engine)
	require.Nil(t, widget.Hooks.Validation[0].Default)
	require.NotNil(t, widget.Hooks.Mutation)
	require.Equal(t, []manifest.AdmissionOperation{"*"}, widget.Hooks.Mutation.Operations)
	require.Equal(t, "plugin", widget.Hooks.Mutation.Versions["v1"].Engine)
}

// TestReturnWithAfterRemovedEdits checks that an error return is found after a pass removes an
// edit before it, and is skipped once a pass removes the return itself.
func TestReturnWithAfterRemovedEdits(t *testing.T) {
	build := func(ret []string) string { return "return " + strings.Join(append(ret, "err"), ", ") }
	ret := edit{start: 20, end: 20, text: build(nil)}
	r := &fileRewriter{edits: []edit{{start: 5, end: 9, text: "x"}, ret, {start: 30, end: 34, text: "y"}}}
	r.errReturns = []errReturn{{edit: ret, text: build}}

	r.edits = r.edits[1:]
	r.returnWith(&r.errReturns[0], []string{"plugin.Instance{}"})
	require.Equal(t, []edit{{start: 20, end: 20, text: "return plugin.Instance{}, err"}, {start: 30, end: 34, text: "y"}}, r.edits)

	// A second rewrite finds the edit by its new text.
	r.returnWith(&r.errReturns[0], []string{"plugin.RunOpts{}"})
	require.Equal(t, "return plugin.RunOpts{}, err", r.edits[0].text)

	r.edits = r.edits[1:]
	r.returnWith(&r.errReturns[0], []string{"plugin.Instance{}"})
	require.Equal(t, []edit{{start: 30, end: 34, text: "y"}}, r.edits)
}
