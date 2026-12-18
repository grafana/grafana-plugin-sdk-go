package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/devserver"
)

const (
	devAddressFlag            = "address"
	devPluginAddressFlag      = "plugin-address"
	devPluginAdminAddressFlag = "plugin-admin-address"
	devRunFlag                = "run"
	devRequestsFlag           = "requests"
	devManifestFlag           = "manifest"
)

var devCmd = &cobra.Command{
	Use:   "dev [--run <package> [-- <plugin args>]]",
	Short: "Serve a local page that sends requests to a plugin running in server mode",
	Long: `Serve a local page that sends requests to a plugin running in server mode.

Start the plugin yourself, for example from your editor's debugger, with the
environment that dev prints. dev connects when the plugin is up, and again
after it restarts. Or pass --run with the plugin's main package, and dev builds
and starts it with that environment, and stops it on exit. Arguments after --
are passed to the plugin. --run is relative to the directory dev was started
from, also under go -C.

The page can load requests from files in --requests, one subdirectory for
each kind: token, health, query, route, admission and conversion. Their JSON
string values can use the environment, as ${{ .Env.API_KEY }}, which dev fills
in when it sends the request. --requests is relative to the same directory.

The capabilities panel reads --manifest (src/plugin.api.json by default), relative
to the same directory. It opens request editors for plugin endpoints; CRUD requires
an external API server.

dev listens on localhost only, and the plugin skips authentication: the access
token is built from claims you edit in the page.`,
	Example: `  grafana-plugin-sdk dev
  grafana-plugin-sdk dev --run ./pkg
  grafana-plugin-sdk dev --run ./pkg -- -some-plugin-flag`,
	Args: func(cmd *cobra.Command, args []string) error {
		if run, _ := cmd.Flags().GetString(devRunFlag); run == "" && len(args) > 0 {
			return errors.New("plugin arguments need --run")
		}
		return nil
	},
	// Errors such as a port in use are not usage errors.
	SilenceUsage: true,
	RunE:         runDev,
}

func setupDevCmd() {
	devCmd.Flags().String(devManifestFlag, "src/plugin.api.json", "Plugin manifest displayed in the capabilities UI")
	devCmd.Flags().String(devAddressFlag, devserver.DefaultAddress, "Address the dev server listens on (localhost only)")
	devCmd.Flags().String(devPluginAddressFlag, devserver.DefaultPluginAddress, "The plugin's gRPC address, its GF_PLUGIN_SERVER_ADDRESS (localhost only)")
	devCmd.Flags().String(devPluginAdminAddressFlag, devserver.DefaultPluginAdminAddress, "The plugin's admin address, its GF_PLUGIN_ADMIN_ADDRESS")
	devCmd.Flags().String(devRunFlag, "", "Build and run this main package as the plugin, such as ./pkg")
	devCmd.Flags().String(devRequestsFlag, devserver.DefaultRequestsDir, "Directory of request files for the page")
}

func runDev(cmd *cobra.Command, args []string) error {
	address, err := cmd.Flags().GetString(devAddressFlag)
	if err != nil {
		return err
	}
	pluginAddress, err := cmd.Flags().GetString(devPluginAddressFlag)
	if err != nil {
		return err
	}
	adminAddress, err := cmd.Flags().GetString(devPluginAdminAddressFlag)
	if err != nil {
		return err
	}
	runPackage, err := cmd.Flags().GetString(devRunFlag)
	if err != nil {
		return err
	}
	requestsDir, err := cmd.Flags().GetString(devRequestsFlag)
	if err != nil {
		return err
	}
	if err := devserver.CheckLoopback(address); err != nil {
		return fmt.Errorf("--%s: %w", devAddressFlag, err)
	}
	dir, err := invocationDir()
	if err != nil {
		return err
	}
	if !filepath.IsAbs(requestsDir) {
		requestsDir = filepath.Join(dir, requestsDir)
	}

	manifestFile, err := cmd.Flags().GetString(devManifestFlag)
	if err != nil {
		return err
	}
	if !filepath.IsAbs(manifestFile) {
		manifestFile = filepath.Join(dir, manifestFile)
	}
	server, err := devserver.New(pluginAddress, devserver.WithRequestsDir(requestsDir), devserver.WithManifestFile(manifestFile))
	if err != nil {
		return err
	}
	defer server.Close() //nolint:errcheck

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	fmt.Printf("Request files: %s\n", describeRequestsDir(requestsDir))
	if runPackage == "" {
		fmt.Print(devInstructions(address, pluginAddress, adminAddress))
		return server.Run(ctx, address)
	}

	env := devserver.PluginEnv(pluginAddress, adminAddress)
	fmt.Printf("Dev server: http://%s\n\nRunning %s in %s with:\n\n  %s\n\n", address, runPackage, dir, strings.Join(env, "\n  "))
	plugin := devserver.PluginProcess{Package: runPackage, Dir: dir, Args: args, Env: env, Stdout: os.Stdout, Stderr: os.Stderr}
	return runTogether(ctx, func(ctx context.Context) error { return server.Run(ctx, address) }, plugin.Run)
}

// describeRequestsDir names dir, and says if it does not exist.
func describeRequestsDir(dir string) string {
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return dir + " (none yet)"
	}
	return dir
}

// invocationDir returns the directory dev was started from, which --run is relative to. It is
// the shell's PWD when that is a directory, since `go -C tools run …` changes the working
// directory before dev starts but leaves PWD alone. Otherwise it is the working directory.
func invocationDir() (string, error) {
	if pwd := os.Getenv("PWD"); filepath.IsAbs(pwd) {
		if info, err := os.Stat(pwd); err == nil && info.IsDir() { //nolint:gosec // the user's own shell directory
			return pwd, nil
		}
	}
	return os.Getwd()
}

// runTogether runs each of fns until ctx is done or one of them returns, then stops the others
// and waits for them. It returns the first error.
func runTogether(ctx context.Context, fns ...func(context.Context) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	errs := make(chan error, len(fns))
	for _, fn := range fns {
		go func() { errs <- fn(ctx) }()
	}
	var first error
	for range fns {
		if err := <-errs; err != nil && first == nil {
			first = err
		}
		cancel()
	}
	return first
}

// devInstructions tells the user how to start the plugin for the dev server.
func devInstructions(address, pluginAddress, adminAddress string) string {
	return fmt.Sprintf(`Dev server: http://%[1]s

Start your plugin with:

  GF_PLUGIN_SERVER_ADDRESS=%[2]s
  GF_PLUGIN_ADMIN_ADDRESS=%[3]s
  GF_PLUGIN_INSECURE_SKIP_AUTHENTICATION=true

In VS Code, add this to the "configurations" in .vscode/launch.json:

  {
    "name": "Plugin (dev server)",
    "type": "go",
    "request": "launch",
    "mode": "debug",
    "program": "${workspaceFolder}/pkg",
    "env": {
      "GF_PLUGIN_SERVER_ADDRESS": "%[2]s",
      "GF_PLUGIN_ADMIN_ADDRESS": "%[3]s",
      "GF_PLUGIN_INSECURE_SKIP_AUTHENTICATION": "true"
    }
  }

`, address, pluginAddress, adminAddress)
}
