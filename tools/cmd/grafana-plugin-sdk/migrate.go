package main

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"runtime/debug"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/internal/migrate"
	"github.com/spf13/cobra"
	"golang.org/x/mod/module"
)

func newMigrateCmd() *cobra.Command {
	var (
		from    string
		check   bool
		jsonOut bool
	)
	cmd := &cobra.Command{
		Use:   "migrate [--check [--json]] [packages]",
		Short: "Move a plugin from plugin SDK v0 or grafana-app-sdk to v3",
		Long: `Move a plugin from plugin SDK v0, grafana-app-sdk or both to v3. migrate finds
which of them the plugin uses, and moves both in one run. For code already on v3,
use fix.

--check reports what the code uses of plugin SDK v0 and grafana-app-sdk, and where
each use goes in v3, without changing anything: imports, names, what v3
does not have (operators, informers, watchers and client-go, which mean the app
should stay on grafana-app-sdk), modules that still import grafana-app-sdk or plugin
SDK v0, project files such as the codegen config, and generated code to regenerate.
The report is Markdown, or JSON with --json, and links to the guide to follow.

Without --check, migrate rewrites the uses that have a one-to-one replacement,
in place: import paths, names that move to another package, and expressions such as
obj.GetStaticMetadata().Name. Above each declaration with uses to change by hand, it
writes a TODO(v3) comment that says what to do. It leaves generated files, which the
v3 CLI regenerates. Run it on a clean working tree, review the diff, then run --check
again and follow the guide it links.

Run it with go run …@<v3 version>, outside the app's module graph.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				args = []string{"./..."}
			}
			if jsonOut && !check {
				return errors.New("--json needs --check")
			}
			switch from {
			case "", "v0", "app-sdk":
			case "v3":
				return errors.New("code already on v3 moves with fix, not migrate: run grafana-plugin-sdk fix")
			default:
				return fmt.Errorf("unknown --from %q: migrate finds the SDKs the plugin uses, so leave --from out", from)
			}
			opts := migrate.Options{Patterns: args}
			if !check {
				return runRewrite(cmd.OutOrStdout(), opts)
			}
			return runCheck(cmd.OutOrStdout(), opts, jsonOut)
		},
	}
	cmd.Flags().StringVar(&from, "from", "", "ignored: migrate finds the SDKs the plugin uses")
	_ = cmd.Flags().MarkDeprecated("from", "migrate finds the SDKs the plugin uses")
	cmd.Flags().BoolVar(&check, "check", false, "report what the code uses and where it goes in v3, and change nothing")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "write the --check report as JSON")
	cmd.SilenceUsage = true // errors are about the code, not the command line
	return cmd
}

// runRewrite rewrites the code and says what is left to do.
func runRewrite(out io.Writer, opts migrate.Options) error {
	res, err := migrate.Rewrite(opts)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	_, _ = fmt.Fprintf(out, "Rewrote %d uses and marked %d to change by hand (TODO(v3)) in %d files:\n",
		res.Uses, res.Marked, len(res.Files))
	for _, f := range res.Files {
		_, _ = fmt.Fprintf(out, "  %s\n", f)
	}
	if len(res.Removed) > 0 {
		_, _ = fmt.Fprintf(out, "\nRemoved %d files that grafana-app-sdk generated in a package per kind; generate writes a package per API group and version:\n", len(res.Removed))
		for _, f := range res.Removed {
			_, _ = fmt.Fprintf(out, "  %s\n", f)
		}
	}
	if len(res.LoadErrors) > 0 {
		_, _ = fmt.Fprintf(out, "\nThe packages did not all load (%d errors), so some uses were left as they were.\n", len(res.LoadErrors))
	}
	v := sdkVersion()
	if res.NoCUE {
		_, _ = fmt.Fprintf(out, "\nThe plugin has no Go module and no CUE sources, so nothing changed. Next: create plugin.api.json "+
			"(go run github.com/grafana/grafana-plugin-sdk-go/tools/v3/cmd/grafana-plugin-sdk@%s manifest --plugin-dir src), "+
			"and run migrate --check for the rest.\n", v)
		return nil
	}
	if res.NoGoModule {
		_, _ = fmt.Fprintf(out, "\nThe app has no Go module, so only its CUE sources moved. Next: regenerate "+
			"(go run github.com/grafana/grafana-plugin-sdk-go/tools/v3/cmd/grafana-plugin-sdk@%s generate --source kinds), "+
			"and follow docs/migrating/from-app-sdk.md.\n", v)
		return nil
	}
	_, _ = fmt.Fprintf(out, "\nNext: require the SDK and its tools at the same version "+
		"(go get github.com/grafana/grafana-plugin-sdk-go/v3@%s github.com/grafana/grafana-plugin-sdk-go/tools/v3@%s), "+
		"regenerate (go tool grafana-plugin-sdk generate --source kinds), "+
		"run migrate --check for what is left, and follow the guide it links.\n", v, v)
	return nil
}

// sdkVersion is the version of the SDK to require: the tools module's own version, or for a
// pseudo-version its commit.
func sdkVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok || info.Main.Version == "" || info.Main.Version == "(devel)" {
		return "<version>"
	}
	v := info.Main.Version
	if module.IsPseudoVersion(v) {
		if rev, err := module.PseudoVersionRev(v); err == nil {
			return rev
		}
	}
	return v
}

// runCheck writes the migration check report for opts to out.
func runCheck(out io.Writer, opts migrate.Options, jsonOut bool) error {
	report, err := migrate.Check(opts)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	if jsonOut {
		return json.MarshalWrite(out, report, jsontext.WithIndent("  "))
	}
	return report.WriteMarkdown(out)
}
