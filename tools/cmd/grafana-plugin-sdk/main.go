// Command grafana-plugin-sdk generates code from CUE kinds and app manifests,
// runs a local dev server that sends requests to a plugin (dev), moves code off
// the SDK's old names (fix), and checks code on grafana-app-sdk for a move to v3
// (migrate).
//
// Its generate and version commands are a port of the grafana-app-sdk CLI.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	cueerrors "cuelang.org/go/cue/errors"
	"github.com/spf13/cobra"
)

const (
	FormatCUE  = "cue"
	FormatNone = "none"
)

var rootCmd = &cobra.Command{
	Use:   "grafana-plugin-sdk <command>",
	Short: "A tool for working with grafana plugins and apps, used for generating code from CUE kinds",
	Long:  "A tool for working with grafana plugins and apps, used for generating code from CUE kinds",
}

// Persistent flags for all commands
const (
	sourceFlag = "source"
	formatFlag = "format"
	configFlag = "config"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == inlineDriverArg {
		runInlineDriver()
		return
	}
	rootCmd.SetFlagErrorFunc(errorOnDeprecatedFlags)

	rootCmd.PersistentFlags().StringP(configFlag, "c", "config", "Path selector of the codegen configuration")
	rootCmd.PersistentFlags().StringP(sourceFlag, "s", "kinds", "Path to directory with your codegen source files (such as a CUE module)")
	rootCmd.PersistentFlags().StringP(formatFlag, "f", FormatCUE, "Format in which kinds are written for this project (currently allowed values are 'cue')")

	setupVersionCmd()
	setupGenerateCmd()
	setupDevCmd()

	rootCmd.AddCommand(versionCmd)
	rootCmd.AddCommand(generateCmd)
	rootCmd.AddCommand(newManifestCmd())
	rootCmd.AddCommand(devCmd)
	rootCmd.AddCommand(newOpenAPICmd())
	rootCmd.AddCommand(newFixCmd())
	rootCmd.AddCommand(newMigrateCmd())

	rootCmd.SilenceErrors = true
	if err := rootCmd.Execute(); err != nil {
		printError(os.Stderr, err)
		os.Exit(1)
	}
}

// printError prints err, then each CUE error it wraps with its position, which
// the error's own message leaves out after the first.
func printError(w io.Writer, err error) {
	_, _ = fmt.Fprintln(w, "Error:", err)
	if _, ok := errors.AsType[cueerrors.Error](err); !ok {
		return
	}
	cwd, _ := os.Getwd()
	_, _ = fmt.Fprint(w, cueerrors.Details(err, &cueerrors.Config{Cwd: cwd}))
}
