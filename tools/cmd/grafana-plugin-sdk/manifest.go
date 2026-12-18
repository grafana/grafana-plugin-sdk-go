package main

import (
	"github.com/spf13/cobra"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/manifest"
)

func newManifestCmd() *cobra.Command {
	var dir string
	var apis []string
	var update bool
	cmd := &cobra.Command{
		Use:   "manifest",
		Short: "Create a missing plugin.api.json or validate it against plugin.json",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			if update {
				return manifest.Update(dir, apis...)
			}
			return manifest.Ensure(dir, apis...)
		},
	}
	cmd.Flags().StringVar(&dir, "plugin-dir", "src", "Directory containing plugin.json")
	cmd.Flags().StringArrayVar(&apis, "app-manifest", nil, "AppManifest file to append when creating plugin.api.json, or with --update to write into it (repeatable)")
	cmd.Flags().BoolVar(&update, "update", false, "Write the --app-manifest files into an existing plugin.api.json, replacing the APIs with the same groups")
	return cmd
}
