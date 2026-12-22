package migrate

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/internal/appmanifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest/manifestio"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin/manifestcheck"
)

// checkPluginManifest exercises the same readers as the manifest command, without
// writing files. An existing native manifest is authoritative, even if invalid.
func checkPluginManifest(root, file, guide string) Finding {
	finding := Finding{
		Name: "Plugin API manifest", Action: ActionManual,
		Guide: guide + "#api-definitions-and-legacy-manifests",
		Uses:  []Pos{{File: file, Line: 1}},
	}
	note, err := inspectPluginManifest(root, file)
	if err != nil {
		finding.Note = "Resolve the manifest migration error before generating plugin.api.json: " + err.Error()
	} else {
		finding.Note = note
	}
	return finding
}

func inspectPluginManifest(root, file string) (string, error) {
	dir := filepath.Dir(file)
	legacy, err := os.ReadFile(filepath.Join(root, file)) // #nosec G304 -- the checked project's plugin.json.
	if err != nil {
		return "", err
	}
	native := filepath.Join(dir, "plugin.api.json")
	if _, err := os.Lstat(filepath.Join(root, native)); err == nil {
		manifest, err := manifestio.Load(filepath.Join(root, native), manifestio.WithScriptWarnings(manifestcheck.Scripts, nil))
		if err != nil {
			return "", fmt.Errorf("existing %s: %w; it will not be replaced from legacy files", native, err)
		}
		if err := manifestio.ValidatePluginJSON(manifest, bytes.NewReader(legacy)); err != nil {
			return "", fmt.Errorf("%s: %w", native, err)
		}
		return fmt.Sprintf("%s already exists and is compatible with plugin.json. Load it directly; do not derive it again from legacy files.", filepath.ToSlash(native)), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	manifest, err := manifestio.FromPluginJSON(bytes.NewReader(legacy))
	if err != nil {
		return "", err
	}
	command := "grafana-plugin-sdk manifest --plugin-dir " + strconv.Quote(filepath.ToSlash(dir))
	appFile := filepath.Join(dir, "app-sdk-manifest.json")
	raw, err := os.ReadFile(filepath.Join(root, appFile)) // #nosec G304 -- conventional manifest beside plugin.json.
	if err == nil {
		manifest, err = appmanifest.ImportAppManifests(manifest, bytes.NewReader(raw))
		if err != nil {
			return "", fmt.Errorf("%s: %w", appFile, err)
		}
		command += " --app-manifest " + strconv.Quote(filepath.ToSlash(appFile))
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	groups := fmt.Sprintf("%d API groups", len(manifest.APIs))
	if len(manifest.APIs) == 1 {
		groups = "1 API group"
	}
	return fmt.Sprintf("Legacy declarations can produce %s. Run `%s` to create %s, preserving the source files. This does not port Go handlers or CUE declarations.", groups, command, filepath.ToSlash(native)), nil
}

// includedDatasources reports the data sources an app's plugin.json includes. Each is a plugin of
// its own, with a plugin.json the manifest command does not convert.
func includedDatasources(root, file string) []Finding {
	data, err := os.ReadFile(filepath.Join(root, file)) // #nosec G304 -- the checked project's plugin.json.
	if err != nil {
		return nil
	}
	var pj struct {
		Includes []struct {
			Type string `json:"type"`
			Path string `json:"path"`
		} `json:"includes"`
	}
	if json.Unmarshal(data, &pj) != nil {
		return nil
	}
	var findings []Finding
	for _, inc := range pj.Includes {
		if inc.Type != "datasource" || inc.Path == "" {
			continue
		}
		included := path.Join(path.Dir(filepath.ToSlash(file)), inc.Path)
		findings = append(findings, Finding{
			Name: "Included data source", Action: ActionManual, Guide: v0Guide + "#datasource-settings",
			Note: "`" + included + "` is a data source plugin of its own, and `manifest` converts only an app's plugin.json. " +
				"Declare its DataSource kind, with its routes, in CUE, and generate its plugin.api.json.",
			Uses: []Pos{{File: included, Line: 1}},
		})
	}
	return findings
}
