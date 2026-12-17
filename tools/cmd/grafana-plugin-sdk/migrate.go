package main

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/internal/migrate"
	"github.com/spf13/cobra"
	"golang.org/x/tools/go/analysis/passes/inline"
	"golang.org/x/tools/go/analysis/singlechecker"
)

// inlineDriverArg makes this binary run the inline analyzer's own driver, so
// that migrate can run it once per pass. It is not a command for people to use.
const inlineDriverArg = "__inline-driver"

// maxFixPasses bounds the passes migrate --from v3 runs. Each pass applies every
// fix that does not overlap another; nested calls of old names need one pass per level.
const maxFixPasses = 10

// The sources migrate ports from.
const (
	migrateFromV3     = "v3"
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
		Use:   "migrate --from v3|v0|app-sdk [--check [--json]] [packages]",
		Short: "Move code to the current v3 SDK",
		Long: `Move code to the current v3 SDK, from the source given with --from.

--from v3 moves code from older v3 names to the new ones. When the SDK moves or
renames a package, the old path stays for a while as //go:fix inline aliases.
migrate applies them to the packages given (default ./...): it rewrites calls,
types and constants to the new names and imports. Run it after requiring a newer
SDK, then build and test. It runs the same fixer as go fix -inline, and repeats it
until every fix is applied: go fix -inline (Go 1.27) leaves a file unchanged when
two of its fixes overlap, as in a call of an old function whose argument calls
another one. Variables cannot be inlined: replace the old package's variables by
hand.

--from app-sdk --check reports what the code uses of grafana-app-sdk, and where
each use goes in v3, without changing anything: imports, names that need more than
a new import path, what v3 does not have (operators, informers, watchers and
client-go, which mean the app should stay on grafana-app-sdk), modules that still
import grafana-app-sdk or plugin SDK v0, and generated files to regenerate. The
report is Markdown, or JSON with --json. Run it with go run …@<v3 tag>, outside
the app's module graph. Rewriting app-sdk code is not available yet: follow
docs/migrating/from-app-sdk.md.

--from v0 (plugin SDK v0) is not available yet. Follow
docs/migrating/from-plugin-sdk-v0.md.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				args = []string{"./..."}
			}
			if check && from != migrateFromAppSDK {
				return fmt.Errorf("--check is available only with --from %s", migrateFromAppSDK)
			}
			if jsonOut && !check {
				return errors.New("--json needs --check")
			}
			switch from {
			case migrateFromV3:
				self, err := os.Executable()
				if err != nil {
					return err
				}
				return runFixPasses(self, args, cmd.ErrOrStderr())
			case migrateFromV0:
				return errors.New("migrate --from v0 is not available yet: follow docs/migrating/from-plugin-sdk-v0.md")
			case migrateFromAppSDK:
				if !check {
					return errors.New("migrate --from app-sdk can only --check yet: follow docs/migrating/from-app-sdk.md")
				}
				return runCheck(cmd.OutOrStdout(), migrate.Options{From: from, Patterns: args}, jsonOut)
			default:
				return fmt.Errorf("unknown --from %q: use %s, %s or %s", from, migrateFromV3, migrateFromV0, migrateFromAppSDK)
			}
		},
	}
	cmd.Flags().StringVar(&from, "from", "", "the SDK the code is on: v3 (an older v3 tag or commit), v0 (plugin SDK v0) or app-sdk (grafana-app-sdk)")
	cmd.SilenceUsage = true // errors are about the code, not the command line
	cmd.Flags().BoolVar(&check, "check", false, "report what the code uses and where it goes in v3, and change nothing")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "write the --check report as JSON")
	_ = cmd.MarkFlagRequired("from")
	return cmd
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

// runFixPasses runs the inline driver in self until it reports no fixes left.
func runFixPasses(self string, packages []string, stderr interface{ Write([]byte) (int, error) }) error {
	args := append([]string{inlineDriverArg, "-fix"}, packages...)
	for range maxFixPasses {
		var out bytes.Buffer
		c := exec.Command(self, args...) // #nosec G204 -- this binary, with the user's package patterns
		c.Stdout, c.Stderr = &out, &out
		err := c.Run()
		if err == nil {
			return nil
		}
		if _, ok := errors.AsType[*exec.ExitError](err); ok && strings.Contains(out.String(), "Re-run the command") {
			continue // a pass applied some fixes and skipped overlapping ones
		}
		_, _ = stderr.Write(out.Bytes())
		return fmt.Errorf("migrate: %w", err)
	}
	return fmt.Errorf("migrate: fixes left after %d passes", maxFixPasses)
}

// runInlineDriver runs the inline analyzer with the arguments after inlineDriverArg.
func runInlineDriver() {
	os.Args = append([]string{os.Args[0]}, os.Args[2:]...)
	singlechecker.Main(inline.Analyzer)
}
