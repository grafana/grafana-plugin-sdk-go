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

// The sources migrate ports from.
const (
	migrateFromV0     = "v0"
	migrateFromAppSDK = "app-sdk"
)

func newMigrateCmd() *cobra.Command {
	var (
		from    string
		check   bool
		jsonOut bool
	)
	cmd := &cobra.Command{
		Use:   "migrate --from app-sdk|v0 [--check [--json]] [packages]",
		Short: "Move a plugin from grafana-app-sdk or plugin SDK v0 to v3",
		Long: `Move a plugin from grafana-app-sdk or plugin SDK v0 to v3, from the source given
with --from. For code already on v3, use fix.

--from app-sdk --check reports what the code uses of grafana-app-sdk and plugin SDK
v0, and where each use goes in v3, without changing anything: imports, names, what v3
does not have (operators, informers, watchers and client-go, which mean the app
should stay on grafana-app-sdk), modules that still import grafana-app-sdk or plugin
SDK v0, project files such as the codegen config, and generated code to regenerate.
The report is Markdown, or JSON with --json.

--from app-sdk without --check rewrites the uses that have a one-to-one replacement,
in place: import paths, names that move to another package, and expressions such as
obj.GetStaticMetadata().Name. Above each declaration with uses to change by hand, it
writes a TODO(v3) comment that says what to do. It leaves generated files, which the
v3 CLI regenerates. Run it on a clean working tree, review the diff, then run --check
again and follow docs/migrating/from-app-sdk.md.

Run it with go run …@<v3 version>, outside the app's module graph.

--from v0 (plugin SDK v0) is not available yet. Follow
docs/migrating/from-plugin-sdk-v0.md.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				args = []string{"./..."}
			}
			if jsonOut && !check {
				return errors.New("--json needs --check")
			}
			switch from {
			case migrateFromV0:
				return errors.New("migrate --from v0 is not available yet: follow docs/migrating/from-plugin-sdk-v0.md")
			case migrateFromAppSDK:
				opts := migrate.Options{From: from, Patterns: args}
				if !check {
					return runRewrite(cmd.OutOrStdout(), opts)
				}
				return runCheck(cmd.OutOrStdout(), opts, jsonOut)
			case "v3":
				return errors.New("code already on v3 moves with fix, not migrate: run grafana-plugin-sdk fix")
			default:
				return fmt.Errorf("unknown --from %q: use %s or %s", from, migrateFromAppSDK, migrateFromV0)
			}
		},
	}
	cmd.Flags().StringVar(&from, "from", "", "the SDK the code is on: app-sdk (grafana-app-sdk) or v0 (plugin SDK v0)")
	cmd.Flags().BoolVar(&check, "check", false, "report what the code uses and where it goes in v3, and change nothing")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "write the --check report as JSON")
	cmd.SilenceUsage = true // errors are about the code, not the command line
	_ = cmd.MarkFlagRequired("from")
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
	if res.NoGoModule {
		_, _ = fmt.Fprintf(out, "\nThe app has no Go module, so only its CUE sources moved. Next: regenerate "+
			"(go run github.com/grafana/grafana-plugin-sdk-go/tools/v3/cmd/grafana-plugin-sdk@%s generate --source kinds), "+
			"and follow docs/migrating/from-app-sdk.md.\n", v)
		return nil
	}
	_, _ = fmt.Fprintf(out, "\nNext: require the SDK and its tools at the same version "+
		"(go get github.com/grafana/grafana-plugin-sdk-go/v3@%s github.com/grafana/grafana-plugin-sdk-go/tools/v3@%s), "+
		"regenerate (go tool grafana-plugin-sdk generate --source kinds), "+
		"run migrate --from app-sdk --check for what is left, and follow docs/migrating/from-app-sdk.md.\n", v, v)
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
