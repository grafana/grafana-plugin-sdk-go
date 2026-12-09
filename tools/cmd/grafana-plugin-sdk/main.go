// Command grafana-plugin-sdk generates code from CUE kinds and app manifests.
//
// It is a port of the grafana-app-sdk CLI, limited to the generate and
// version commands.
package main

import (
	"os"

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
	rootCmd.SetFlagErrorFunc(errorOnDeprecatedFlags)

	rootCmd.PersistentFlags().StringP(configFlag, "c", "config", "Path selector of the config object within the manifest")
	rootCmd.PersistentFlags().StringP(sourceFlag, "s", "kinds", "Path to directory with your codegen source files (such as a CUE module)")
	rootCmd.PersistentFlags().StringP(formatFlag, "f", FormatCUE, "Format in which kinds are written for this project (currently allowed values are 'cue')")

	setupVersionCmd()
	setupGenerateCmd()

	rootCmd.AddCommand(versionCmd)
	rootCmd.AddCommand(generateCmd)

	err := rootCmd.Execute()
	if err != nil {
		os.Exit(1)
	}
}
