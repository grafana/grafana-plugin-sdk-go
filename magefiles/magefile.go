//go:build mage

package main

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/magefile/mage/mg"
	"github.com/magefile/mage/sh"
)

// Build builds the binaries.
func Build() error {
	return sh.RunV("go", "build", "./...")
}

// Kinds regenerates the code for the kinds in this repository: it runs the codegen CLI in tools/
// on both configurations in kinds/ and on testapp/kinds/. It also writes
// the test app's embedded plugin.api.json. Each source contains its output configuration.
func Kinds() error {
	dir, err := os.MkdirTemp("", "grafana-plugin-sdk-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	cli := filepath.Join(dir, "grafana-plugin-sdk")
	if err := sh.RunV("go", "-C", "tools", "build", "-o", cli, "./cmd/grafana-plugin-sdk"); err != nil {
		return err
	}
	for _, target := range []struct{ source, config string }{
		{"kinds", "config"},
		{"kinds", "pluginManifestConfig"},
		{"testapp/kinds", "config"},
	} {
		if err := sh.RunV(cli, "generate", "--source", target.source, "--config", target.config); err != nil {
			return err
		}
	}
	return testPluginManifest()
}

// testPluginManifest wraps the generated AppManifest for the test app's runtime.
func testPluginManifest() error {
	raw, err := os.ReadFile("testapp/pkg/apis/definitions/testapp-manifest.json")
	if err != nil {
		return err
	}
	manifest := map[string]any{
		"apiVersion": "plugins.grafana.app/v1alpha1",
		"kind":       "PluginManifest",
		"spec": map[string]any{
			"id": "testapp", "name": "SDK test app", "server": true,
			"runnable": []map[string]string{{"target": "ticker", "description": "Log and count a tick every 30 seconds."}},
			"apis":     []jsontext.Value{raw},
		},
	}
	data, err := json.Marshal(manifest, json.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil {
		return err
	}
	return os.WriteFile("testapp/pkg/testapp/plugin.api.json", append(data, '\n'), 0644)
}

// Protobuf protobuf related commands.
type Protobuf mg.Namespace

// Generate generates protobuf files.
func (Protobuf) Generate() error {
	return sh.RunV("buf", "generate", "proto", "--template", "./proto/buf.gen.yaml")
}

// Validate lints the protobuf files.
func (Protobuf) Validate() error {
	return sh.RunV("buf", "lint", "proto")
}

// Test runs the test suite.
func Test() error {
	return runGo(
		[]string{"test", "./..."},
		[]string{"-C", "tools", "test", "./..."},
	)
}

// TestRace runs the test suite with the data race detector enabled.
func TestRace() error {
	return runGo(
		[]string{"test", "-race", "./..."},
		[]string{"-C", "tools", "test", "-race", "./..."},
	)
}

// runGo runs each go command in turn, printing it first: go test prints a package only when it finishes,
// so a slow package otherwise looks like a hang.
func runGo(commands ...[]string) error {
	for _, args := range commands {
		fmt.Println("==> go", strings.Join(args, " "))
		if slices.Contains(args, "tools") {
			fmt.Println("    (tools/codegen/cuekind takes about 30s: its generators run goimports on every file)")
		}
		if err := sh.RunV("go", args...); err != nil {
			return err
		}
	}
	return nil
}

func Lint() error {
	if err := sh.RunV("golangci-lint", "run", "./..."); err != nil {
		return err
	}
	return sh.RunV("sh", "-c", "cd tools && golangci-lint run ./...")
}

// Drone signs the Drone configuration file
// This needs to be run everytime the drone.yml file is modified
// See https://github.com/grafana/deployment_tools/blob/master/docs/infrastructure/drone/signing.md for more info
func Drone() error {
	if err := sh.RunV("drone", "lint"); err != nil {
		return err
	}

	if err := sh.RunV("drone", "--server", "https://drone.grafana.net", "sign", "--save", "grafana/grafana-plugin-sdk-go"); err != nil {
		return err
	}

	return nil
}

var Aliases = map[string]any{
	"protobuf": Protobuf.Generate,
}

var Default = Build
