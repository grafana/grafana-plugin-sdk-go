package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/tools/go/analysis/passes/inline"
	"golang.org/x/tools/go/analysis/singlechecker"
)

// inlineDriverArg makes this binary run the inline analyzer's own driver, so
// that fix can run it once per pass. It is not a command for people to use.
const inlineDriverArg = "__inline-driver"

// maxFixPasses bounds the passes fix runs. Each pass applies every fix that
// does not overlap another; nested calls of old names need one pass per level.
const maxFixPasses = 10

func newFixCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "fix [packages]",
		Short: "Move code from the SDK's old names to the new ones",
		Long: `Move code from the SDK's old names to the new ones.

When the SDK renames or moves an API, the old name stays for a while as a
//go:fix inline alias. fix applies those aliases to the packages given (default
./...): it rewrites calls, types and constants to the new names and imports.
Run it after requiring a newer SDK, then build and test.

It runs the same fixer as go fix -inline, and repeats it until every fix is
applied. go fix -inline (Go 1.27) leaves a file unchanged when two of its fixes
overlap, as in a call of an old function whose argument calls another one.

Variables cannot be inlined: replace the old package's variables by hand.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				args = []string{"./..."}
			}
			self, err := os.Executable()
			if err != nil {
				return err
			}
			return runFixPasses(self, args, cmd.ErrOrStderr())
		},
	}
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
		return fmt.Errorf("fix: %w", err)
	}
	return fmt.Errorf("fix: fixes left after %d passes", maxFixPasses)
}

// runInlineDriver runs the inline analyzer with the arguments after inlineDriverArg.
func runInlineDriver() {
	os.Args = append([]string{os.Args[0]}, os.Args[2:]...)
	singlechecker.Main(inline.Analyzer)
}
