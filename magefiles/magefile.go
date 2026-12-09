//go:build mage

package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/magefile/mage/mg"
	"github.com/magefile/mage/sh"
)

// Build builds the binaries.
func Build() error {
	return sh.RunV("go", "build", "./...")
}

// DataGenerate runs go generate (code generation) on the data package.
func DataGenerate() error {
	return sh.Run("go", "generate", "./data")
}

// Protobuf protobuf related commands.
type Protobuf mg.Namespace

// Generate generates protobuf files.
func (Protobuf) Generate() error {
	// genproto/pluginv2 is not generated here: it is kept by hand while v3 still serves pluginv2.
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
		[]string{"test", "-tags=marketplace_dev", "./experimental/marketplace"},
		[]string{"-C", "tools", "test", "./..."},
	)
}

// TestRace runs the test suite with the data race detector enabled.
func TestRace() error {
	return runGo(
		[]string{"test", "-race", "./..."},
		[]string{"test", "-race", "-tags=marketplace_dev", "./experimental/marketplace"},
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
