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
	devTraceAddressFlag       = "trace-address"
	devRunFlag                = "run"
	devRequestsFlag           = "requests"
	devResourcesFlag          = "resources"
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

dev answers the HTTP requests Grafana would pass to the plugin, at
/apis/{group}/{version}/…, as Grafana would: a health check, a query or a
route on an object reads the object from --resources, one JSON file for each,
at <group>/namespaces/<namespace>/<resource>/<name>.json. A name can end in
~<variant>, so a kind with one fixed name can have several objects to try; the
plugin gets the name without it. dev never stores objects.

The page can load requests from files in --requests, one subdirectory for
each kind: token, http, admission and conversion. Their JSON string values can
use the environment, as ${{ .Env.API_KEY }}, which dev fills in when it sends
the request. --requests and --resources are relative to the same directory.

dev reads the plugin's APIs from --manifest, relative to the same directory, and
the capabilities panel lists them. The default is src/plugin.api.json, or, if
that does not exist, plugin.api.json in the --run package.

Each request dev makes on the plugin is a trace. The plugin sends its spans to
dev at --trace-address over OTLP, with the environment dev prints, and the page
draws each trace, with the plugin's CPU profile for the request, which dev
records from /debug/pprof on the admin address. Set --trace-address to "" to
keep the plugin's own tracing.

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
	devCmd.Flags().String(devManifestFlag, "src/plugin.api.json", "Plugin manifest, the plugin's APIs. Without it, src/plugin.api.json, or plugin.api.json in the --run package")
	devCmd.Flags().String(devAddressFlag, devserver.DefaultAddress, "Address the dev server listens on (localhost only)")
	devCmd.Flags().String(devPluginAddressFlag, devserver.DefaultPluginAddress, "The plugin's gRPC address, its GF_PLUGIN_SERVER_ADDRESS (localhost only)")
	devCmd.Flags().String(devPluginAdminAddressFlag, devserver.DefaultPluginAdminAddress, "The plugin's admin address, its GF_PLUGIN_ADMIN_ADDRESS")
	devCmd.Flags().String(devTraceAddressFlag, devserver.DefaultTraceAddress, "Address the dev server receives the plugin's traces on, its GF_INSTANCE_OTLP_ADDRESS (localhost only; empty for none)")
	devCmd.Flags().String(devRunFlag, "", "Build and run this main package as the plugin, such as ./pkg")
	devCmd.Flags().String(devRequestsFlag, devserver.DefaultRequestsDir, "Directory of request files for the page")
	devCmd.Flags().String(devResourcesFlag, devserver.DefaultResourcesDir, "Directory of saved resources, the objects requests read")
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
	traceAddress, err := cmd.Flags().GetString(devTraceAddressFlag)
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
	resourcesDir, err := cmd.Flags().GetString(devResourcesFlag)
	if err != nil {
		return err
	}
	if !filepath.IsAbs(resourcesDir) {
		resourcesDir = filepath.Join(dir, resourcesDir)
	}

	manifestFile, err := cmd.Flags().GetString(devManifestFlag)
	if err != nil {
		return err
	}
	manifestFile = resolveManifest(dir, manifestFile, cmd.Flags().Changed(devManifestFlag), runPackage)
	server, err := devserver.New(pluginAddress, devserver.WithPluginAdminAddress(adminAddress), devserver.WithTraceAddress(traceAddress), devserver.WithRequestsDir(requestsDir), devserver.WithResourcesDir(resourcesDir), devserver.WithManifestFile(manifestFile))
	if err != nil {
		return err
	}
	defer server.Close() //nolint:errcheck

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	fmt.Printf("Plugin manifest: %s\nRequest files: %s\nSaved resources: %s\n",
		describeManifest(manifestFile), describeRequestsDir(requestsDir), describeRequestsDir(resourcesDir))
	env := devserver.PluginEnv(pluginAddress, adminAddress, traceAddress)
	if runPackage == "" {
		fmt.Print(devInstructions(address, env))
		return server.Run(ctx, address)
	}

	fmt.Printf("Dev server: http://%s\n\nRunning %s in %s with:\n\n  %s\n\n", address, runPackage, dir, strings.Join(env, "\n  "))
	plugin := devserver.PluginProcess{Package: runPackage, Dir: dir, Args: args, Env: env, Stdout: os.Stdout, Stderr: os.Stderr}
	return runTogether(ctx, func(ctx context.Context) error { return server.Run(ctx, address) }, plugin.Run)
}

// resolveManifest returns the plugin manifest to read, as an absolute path. A relative file is
// relative to dir. When --manifest is not set and its default, src/plugin.api.json, does not
// exist, it is plugin.api.json in the --run package, if that exists, as in a backend-only plugin.
func resolveManifest(dir, file string, set bool, runPackage string) string {
	if !filepath.IsAbs(file) {
		file = filepath.Join(dir, file)
	}
	if set || runPackage == "" || fileExists(file) {
		return file
	}
	pkg := runPackage
	if !filepath.IsAbs(pkg) {
		pkg = filepath.Join(dir, pkg)
	}
	if candidate := filepath.Join(pkg, "plugin.api.json"); fileExists(candidate) {
		return candidate
	}
	return file
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// describeManifest names file, and says if it does not exist.
func describeManifest(file string) string {
	if !fileExists(file) {
		return file + " (none: set --manifest)"
	}
	return file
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

// devInstructions tells the user how to start the plugin, with env, for the dev server at address.
func devInstructions(address string, env []string) string {
	var lines, launch strings.Builder
	for i, kv := range env {
		name, value, _ := strings.Cut(kv, "=")
		fmt.Fprintf(&lines, "  %s\n", kv)
		comma := ","
		if i == len(env)-1 {
			comma = ""
		}
		fmt.Fprintf(&launch, "      %q: %q%s\n", name, value, comma)
	}
	return fmt.Sprintf(`Dev server: http://%s

Start your plugin with:

%s
In VS Code, add this to the "configurations" in .vscode/launch.json:

  {
    "name": "Plugin (dev server)",
    "type": "go",
    "request": "launch",
    "mode": "debug",
    "program": "${workspaceFolder}/pkg",
    "env": {
%s    }
  }

`, address, lines.String(), launch.String())
}
