package devserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// ErrPluginExited is returned by PluginProcess.Run when the plugin stops on its own.
var ErrPluginExited = errors.New("the plugin exited")

// pluginStopTimeout is how long PluginProcess.Run waits for the plugin to stop after an
// interrupt before killing it.
const pluginStopTimeout = 10 * time.Second

// PluginEnv returns the environment variables that run a plugin in server mode for the dev
// server, as NAME=value. With a traceAddress, the plugin sends the spans of the dev server's
// requests there (see WithTraceAddress).
func PluginEnv(pluginAddress, adminAddress, traceAddress string) []string {
	env := []string{
		"GF_PLUGIN_SERVER_ADDRESS=" + pluginAddress,
		"GF_PLUGIN_ADMIN_ADDRESS=" + adminAddress,
		"GF_PLUGIN_INSECURE_SKIP_AUTHENTICATION=true",
		// Serve /debug/pprof on the admin address, for each request's CPU profile.
		"GF_PLUGIN_ADMIN_PPROF=true",
	}
	if traceAddress != "" {
		env = append(env,
			"GF_INSTANCE_OTLP_ADDRESS="+traceAddress,
			// Trace only the dev server's requests, which arrive sampled; not the plugin's own work.
			"GF_INSTANCE_OTLP_SAMPLER_TYPE=const",
			"GF_INSTANCE_OTLP_SAMPLER_PARAM=0",
			// Send spans soon after they end, so a trace is complete when its request is.
			"OTEL_BSP_SCHEDULE_DELAY=100",
		)
	}
	return env
}

// PluginProcess builds and runs a plugin's main package for the dev server.
type PluginProcess struct {
	// Package is the plugin's main package, as given to go build, such as "./pkg".
	Package string
	// Dir is the directory go build runs in, which a relative Package is relative to. Empty
	// means the current directory.
	Dir string
	// Args are passed to the plugin.
	Args []string
	// Env is added to the dev server's own environment, as NAME=value. See PluginEnv.
	Env []string
	// Stdout and Stderr receive the output of go build and of the plugin.
	Stdout, Stderr io.Writer
}

// Run builds p.Package with go build, and runs it until it exits or ctx is done. When ctx is
// done, Run interrupts the plugin, kills it if it has not stopped after ten seconds, and
// returns nil. When the plugin stops on its own, Run returns an error wrapping
// ErrPluginExited.
func (p PluginProcess) Run(ctx context.Context) error {
	dir, err := os.MkdirTemp("", "grafana-plugin-sdk-dev-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck

	binary := filepath.Join(dir, "plugin")
	build := exec.CommandContext(ctx, "go", "build", "-o", binary, p.Package) //nolint:gosec // the package the user asked to run
	build.Dir = p.Dir
	build.Stdout = p.Stdout
	build.Stderr = p.Stderr
	if err := build.Run(); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return fmt.Errorf("build %s: %w", p.Package, err)
	}

	cmd := exec.Command(binary, p.Args...) //nolint:gosec,noctx // the binary just built; stopped by interrupt below
	cmd.Env = append(os.Environ(), p.Env...)
	cmd.Stdout = p.Stdout
	cmd.Stderr = p.Stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", p.Package, err)
	}
	// exited is closed when the plugin has exited, with its error in waitErr.
	var waitErr error
	exited := make(chan struct{})
	go func() {
		waitErr = cmd.Wait()
		close(exited)
	}()

	select {
	case <-exited:
		if waitErr != nil {
			return fmt.Errorf("%w: %w", ErrPluginExited, waitErr)
		}
		return ErrPluginExited
	case <-ctx.Done():
	}

	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		// Interrupts are not supported on Windows.
		_ = cmd.Process.Kill()
	}
	select {
	case <-exited:
	case <-time.After(pluginStopTimeout):
		_ = cmd.Process.Kill()
		<-exited
	}
	return nil
}
