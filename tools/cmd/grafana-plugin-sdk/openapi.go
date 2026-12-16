package main

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/v3/apis/appmanifest/v1alpha2"
	sdkopenapi "github.com/grafana/grafana-plugin-sdk-go/v3/openapi"
	"github.com/spf13/cobra"
)

func newOpenAPICmd() *cobra.Command {
	var output, version string
	var opts sdkopenapi.BuildOptions
	cmd := &cobra.Command{
		Use:   "write-openapi <manifest.json>",
		Short: "Render the full served OpenAPI v3 document without starting Grafana",
		Args:  cobra.ExactArgs(1), SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			raw, err := os.ReadFile(args[0])
			if err != nil {
				return err
			}
			var manifest v1alpha2.AppManifest
			if err = json.Unmarshal(raw, &manifest); err != nil {
				return fmt.Errorf("read manifest: %w", err)
			}
			if manifest.APIVersion != v1alpha2.GroupVersion.String() || manifest.Kind != "AppManifest" {
				return fmt.Errorf("expected an AppManifest with apiVersion %s", v1alpha2.GroupVersion.String())
			}
			data, err := manifest.Spec.ToManifestData()
			if err != nil {
				return err
			}
			// Match Grafana's exporter: plugin.json beside the manifest supplies display metadata.
			var plugin struct {
				ID   string `json:"id"`
				Info struct {
					Version     string `json:"version"`
					Description string `json:"description"`
					Build       struct {
						Time int64 `json:"time"`
					} `json:"build"`
				} `json:"info"`
			}
			pluginRaw, err := os.ReadFile(filepath.Join(filepath.Dir(args[0]), "plugin.json"))
			if err == nil {
				if err = json.Unmarshal(pluginRaw, &plugin); err != nil {
					return fmt.Errorf("read plugin.json: %w", err)
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
			config := opts
			if config.PluginID == "" {
				config.PluginID = plugin.ID
			}
			config.PluginVersion = plugin.Info.Version
			config.PluginBuildTime = plugin.Info.Build.Time
			config.Description = plugin.Info.Description
			versions := []string{version}
			if version == "" {
				versions = sdkopenapi.ServedVersions(&data)
				if len(versions) == 0 {
					return fmt.Errorf("manifest has no served versions")
				}
				if output == "" || strings.HasSuffix(output, ".json") {
					return fmt.Errorf("pass -o <directory> for all versions, or select one with --api-version")
				}
			}
			// Render every selected version before writing, so invalid manifests produce no partial output.
			rendered := make(map[string][]byte, len(versions))
			for _, v := range versions {
				doc, err := sdkopenapi.Build(&data, v, config)
				if err != nil {
					return err
				}
				raw, err := json.Marshal(doc, json.Deterministic(true), jsontext.WithIndent("  "))
				if err != nil {
					return err
				}
				rendered[v] = append(raw, '\n')
			}
			for _, v := range versions {
				if output == "" {
					_, err = cmd.OutOrStdout().Write(rendered[v])
					return err
				}
				path := output
				if version == "" {
					path = filepath.Join(output, data.Group+"-"+v+".json")
				}
				if err = os.MkdirAll(filepath.Dir(path), 0750); err != nil {
					return err
				}
				if err = os.WriteFile(path, rendered[v], 0600); err != nil {
					return err
				}
				if _, err = fmt.Fprintf(cmd.ErrOrStderr(), "Wrote %s\n", path); err != nil {
					return err
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "", "Output file for one version, or directory for all served versions")
	cmd.Flags().StringVar(&version, "api-version", "", "Select one served API version (default: all)")
	cmd.Flags().StringVar(&opts.PluginID, "plugin-id", "", "Override the plugin ID (default: plugin.json, then manifest appName)")
	cmd.Flags().StringVar(&opts.BuildVersion, "grafana-version", "", "Grafana build version to publish in info.version")
	return cmd
}
