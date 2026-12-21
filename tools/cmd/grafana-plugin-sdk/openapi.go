package main

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/internal/appmanifest/v1alpha2"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	sdkopenapi "github.com/grafana/grafana-plugin-sdk-go/v3/openapi"
	sdkplugin "github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin/manifestcheck"
	"github.com/spf13/cobra"
)

func newOpenAPICmd() *cobra.Command {
	var output, version, group string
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
			data, manifestPluginID, err := readOpenAPIManifest(raw, group)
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
				config.PluginID = manifestPluginID
				if config.PluginID == "" {
					config.PluginID = plugin.ID
				}
			}
			if config.PluginID == "" {
				var legacy struct {
					Spec struct {
						AppName string `json:"appName"`
					} `json:"spec"`
				}
				if err := json.Unmarshal(raw, &legacy); err != nil {
					return err
				}
				config.PluginID = legacy.Spec.AppName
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
				rendered[v], err = renderOpenAPI(&data, v, config)
				if err != nil {
					return err
				}
			}
			for _, v := range versions {
				if output == "" {
					_, err = cmd.OutOrStdout().Write(rendered[v])
					return err
				}
				path := output
				if version == "" {
					name := data.Group + "-" + v + ".json"
					if !filepath.IsLocal(name) || filepath.Base(name) != name {
						return fmt.Errorf("invalid OpenAPI output filename %q", name)
					}
					path = filepath.Join(output, name)
				}
				if err = os.MkdirAll(filepath.Dir(path), 0750); err != nil { // #nosec G703 -- CLI-selected output; manifest-derived names are checked above.
					return err
				}
				if err = os.WriteFile(path, rendered[v], 0600); err != nil { // #nosec G703 -- CLI-selected output; manifest-derived names are checked above.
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
	cmd.Flags().StringVar(&group, "group", "", "Select an API group from a PluginManifest (required when it owns multiple groups)")
	cmd.Flags().StringVar(&version, "api-version", "", "Select one served API version (default: all)")
	cmd.Flags().StringVar(&opts.PluginID, "plugin-id", "", "Override the plugin ID (default: PluginManifest ID, plugin.json, then legacy appName)")
	cmd.Flags().StringVar(&opts.BuildVersion, "grafana-version", "", "Grafana build version to publish in info.version")
	return cmd
}

// readOpenAPIManifest selects one API while retaining support for standalone AppManifest input.
func readOpenAPIManifest(raw []byte, group string) (sdkmanifest.GroupDefinition, string, error) {
	var header struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(raw, &header); err != nil {
		return sdkmanifest.GroupDefinition{}, "", fmt.Errorf("read manifest: %w", err)
	}
	if header.Kind == "PluginManifest" {
		manifest, err := sdkplugin.ReadPluginManifest(bytes.NewReader(raw), sdkplugin.WithScriptWarnings(manifestcheck.Scripts, nil))
		if err != nil {
			return sdkmanifest.GroupDefinition{}, "", err
		}
		if group == "" && len(manifest.APIs) != 1 {
			return sdkmanifest.GroupDefinition{}, "", fmt.Errorf("select an API with --group (plugin owns %d groups)", len(manifest.APIs))
		}
		for _, api := range manifest.APIs {
			if group == "" || api.Group == group {
				return api, manifest.ID, nil
			}
		}
		return sdkmanifest.GroupDefinition{}, "", fmt.Errorf("plugin manifest has no API group %q", group)
	}
	var manifest struct {
		APIVersion string                   `json:"apiVersion"`
		Kind       string                   `json:"kind"`
		Spec       v1alpha2.AppManifestSpec `json:"spec"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return sdkmanifest.GroupDefinition{}, "", fmt.Errorf("read manifest: %w", err)
	}
	if manifest.APIVersion != v1alpha2.GroupVersion.String() || manifest.Kind != "AppManifest" {
		return sdkmanifest.GroupDefinition{}, "", fmt.Errorf("expected a PluginManifest or an AppManifest with apiVersion %s", v1alpha2.GroupVersion.String())
	}
	data, err := manifest.Spec.ToManifestData()
	if err != nil {
		return sdkmanifest.GroupDefinition{}, "", err
	}
	if group != "" && group != data.Group {
		return sdkmanifest.GroupDefinition{}, "", fmt.Errorf("manifest has no API group %q", group)
	}
	return data.GroupDefinition(), "", nil
}

func renderOpenAPI(group *sdkmanifest.GroupDefinition, version string, opts sdkopenapi.BuildOptions) ([]byte, error) {
	doc, err := sdkopenapi.Build(group, version, opts)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(doc, json.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}
