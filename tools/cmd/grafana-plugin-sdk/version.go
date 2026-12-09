package main

import (
	"fmt"
	"runtime/debug"

	"github.com/spf13/cobra"
)

var versionCmd = &cobra.Command{
	Use:  "version",
	RunE: getVersion,
}

const (
	versionOutputTemplate        = "%s\n"
	versionOutputTemplateVerbose = "Version:  %s\nSource:   %s\nCommit:   %s\nBuilt at: %s\n"
)

// These can be set at build time with ldflags, for example:
//
//	go build -ldflags="-X 'main.version=v3.0.0' -X 'main.source=$(hostname)' -X 'main.commit=$(git rev-parse HEAD)' -X 'main.date=$(date -u +%FT%TZ)'" ./cmd/grafana-plugin-sdk
//
// When version is left empty, the version is read from the binary's build info (as set by `go install`).
var (
	version = ""
	commit  = "none"
	date    = "unknown"
	// source defaults to "release binary"; an ldflags build or a `go install` overwrites it.
	source = "release binary"
)

func setupVersionCmd() {
	versionCmd.Flags().BoolP("verbose", "v", false, "verbose output")
}

//nolint:revive
func getVersion(cmd *cobra.Command, args []string) error {
	if version == "" {
		// If this was installed via `go install`, we can get the version info from debug
		if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
			version = info.Main.Version
			source = "go install"
			for _, s := range info.Settings {
				if s.Key == "vcs.revision" {
					commit = s.Value
				}
				if s.Key == "vcs.time" {
					date = s.Value
				}
			}
		} else {
			version = "dev"
			source = "unknown"
		}
	}
	if verbose, _ := cmd.Flags().GetBool("verbose"); verbose {
		fmt.Printf(versionOutputTemplateVerbose, version, source, commit, date)
	} else {
		fmt.Printf(versionOutputTemplate, version)
	}
	return nil
}
