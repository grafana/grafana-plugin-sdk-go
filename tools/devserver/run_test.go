package devserver

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// syncBuffer is a bytes.Buffer that the plugin's output goroutines can write to while the
// test reads it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func testProcess(out *syncBuffer, args ...string) PluginProcess {
	return PluginProcess{
		Package: "./testdata/plugin",
		Args:    args,
		Env:     PluginEnv("localhost:7701", "localhost:7702", ""),
		Stdout:  out,
		Stderr:  out,
	}
}

func TestPluginProcessExits(t *testing.T) {
	var out syncBuffer
	err := testProcess(&out, "one", "two").Run(context.Background())
	require.ErrorIs(t, err, ErrPluginExited)
	require.Contains(t, out.String(), "address=localhost:7701\n")
	require.Contains(t, out.String(), "insecure=true\n")
	require.Contains(t, out.String(), "args=[one two]\n")
}

func TestPluginProcessStopsWithContext(t *testing.T) {
	var out syncBuffer
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- testProcess(&out, "serve").Run(ctx) }()

	require.Eventually(t, func() bool { return strings.Contains(out.String(), "ready\n") }, time.Minute, 10*time.Millisecond, out.String())
	cancel()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(pluginStopTimeout + 5*time.Second):
		t.Fatal("Run did not return after the context was done")
	}
	require.Contains(t, out.String(), "stopped\n", "the plugin is interrupted, so it can shut down")
}

func TestPluginProcessBuildsInDir(t *testing.T) {
	var out syncBuffer
	p := testProcess(&out)
	p.Dir = "testdata"
	p.Package = "./plugin"
	require.ErrorIs(t, p.Run(context.Background()), ErrPluginExited, out.String())
	require.Contains(t, out.String(), "insecure=true\n")
}

func TestPluginProcessBuildFails(t *testing.T) {
	var out syncBuffer
	err := PluginProcess{Package: "./testdata/missing", Stdout: &out, Stderr: &out}.Run(context.Background())
	require.ErrorContains(t, err, "build ./testdata/missing")
	require.NotErrorIs(t, err, ErrPluginExited)
}
