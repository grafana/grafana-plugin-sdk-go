package main

import (
	"github.com/spf13/cobra"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/manifest"
)

func newManifestCmd() *cobra.Command {
	var dir string
	var apis []string
	var update, strict, export bool
	cmd := &cobra.Command{
		Use:   "manifest",
		Short: "Create or validate plugin.api.json, or export an AppManifest",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			opts := manifest.Options{StrictScripts: strict, Warn: func(err error) { cmd.PrintErrf("warning: %v\n", err) }}
			if export {
				return opts.ExportAppManifest(dir)
			}
			if update {
				return opts.Update(dir, apis...)
			}
			return opts.Ensure(dir, apis...)
		},
	}
	cmd.Flags().StringVar(&dir, "plugin-dir", "src", "Directory containing plugin.json")
	cmd.Flags().StringArrayVar(&apis, "app-manifest", nil, "AppManifest file to append when creating plugin.api.json, or with --update to write into it (repeatable)")
	cmd.Flags().BoolVar(&strict, "strict", false, "Reject invalid hook scripts instead of warning")
	cmd.Flags().BoolVar(&update, "update", false, "Write the --app-manifest files into an existing plugin.api.json, replacing the APIs with the same groups")
	cmd.Flags().BoolVar(&export, "export-app-manifest", false, "Export one API from plugin.api.json to app-sdk-manifest.json")
	cmd.MarkFlagsMutuallyExclusive("export-app-manifest", "update")
	cmd.MarkFlagsMutuallyExclusive("export-app-manifest", "app-manifest")
	return cmd
}
