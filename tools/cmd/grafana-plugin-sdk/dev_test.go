package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestInvocationDir(t *testing.T) {
	t.Run("PWD, as left by go -C", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("PWD", dir)
		got, err := invocationDir()
		require.NoError(t, err)
		require.Equal(t, dir, got)
	})
	t.Run("the working directory, when PWD is not a directory", func(t *testing.T) {
		wd, err := os.Getwd()
		require.NoError(t, err)
		for _, pwd := range []string{"", "relative/dir", filepath.Join(t.TempDir(), "missing")} {
			t.Setenv("PWD", pwd)
			got, err := invocationDir()
			require.NoError(t, err)
			require.Equal(t, wd, got, "PWD=%q", pwd)
		}
	})
}

func TestResolveManifest(t *testing.T) {
	dir := t.TempDir()
	pkgManifest := filepath.Join(dir, "pkg", "plugin.api.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(pkgManifest), 0o750))
	require.NoError(t, os.WriteFile(pkgManifest, []byte(`{}`), 0o600))
	srcManifest := filepath.Join(dir, "src", "plugin.api.json")

	require.Equal(t, pkgManifest, resolveManifest(dir, "src/plugin.api.json", false, "./pkg"), "the --run package's manifest, without src/plugin.api.json")
	require.Equal(t, srcManifest, resolveManifest(dir, "src/plugin.api.json", true, "./pkg"), "a --manifest that is set is kept")
	require.Equal(t, srcManifest, resolveManifest(dir, "src/plugin.api.json", false, ""), "no --run package")
	require.Equal(t, srcManifest, resolveManifest(dir, "src/plugin.api.json", false, "./other"), "no manifest in the --run package")

	require.NoError(t, os.MkdirAll(filepath.Dir(srcManifest), 0o750))
	require.NoError(t, os.WriteFile(srcManifest, []byte(`{}`), 0o600))
	require.Equal(t, srcManifest, resolveManifest(dir, "src/plugin.api.json", false, "./pkg"), "src/plugin.api.json comes first")
}

func TestRunTogether(t *testing.T) {
	waitForStop := func(ctx context.Context) error {
		<-ctx.Done()
		return nil
	}

	t.Run("one stops, the others are stopped", func(t *testing.T) {
		failed := errors.New("failed")
		err := runTogether(context.Background(), waitForStop, func(context.Context) error { return failed }, waitForStop)
		require.ErrorIs(t, err, failed)
	})

	t.Run("the context stops them all", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		require.NoError(t, runTogether(ctx, waitForStop, waitForStop))
	})
}
