package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/env"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginconfig/settings"
)

// Run a fresh process so the handshake and environment are in place before
// package initialization, including for loggers created before plugin.Run.
func TestStderrDefaults(t *testing.T) {
	if os.Args[len(os.Args)-1] == "log-child" {
		DefaultLogger.Debug("early")
		New().Debug("new")
		DefaultLogger.Info("ready", "pluginId", "example")
		New().Info("started")
		return
	}

	exe, err := os.Executable()
	require.NoError(t, err)
	for _, tc := range []struct {
		name, cookie, level string
		plugin, debug       bool
	}{
		{"direct", "", "", false, false},
		{"wrong cookie", "other", "", false, false},
		{"go-plugin", "datasource", "", true, true},
		{"direct debug", "", "debug", false, true},
		{"go-plugin info", "datasource", "info", true, false},
		{"direct invalid level", "", "off", false, false},
		{"go-plugin invalid level", "datasource", "off", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stderr bytes.Buffer
			cmd := exec.Command(exe, "-test.run=^TestStderrDefaults$", "--", "log-child")
			cmd.Env = append(cmd.Environ(), settings.GoPluginCookieKey+"="+tc.cookie, env.LogLevel+"="+tc.level)
			cmd.Stderr = &stderr
			require.NoError(t, cmd.Run(), stderr.String())
			lines := strings.Split(strings.TrimSpace(stderr.String()), "\n")
			messages := []string{"ready", "started"}
			if tc.debug {
				messages = append([]string{"early", "new"}, messages...)
			}
			require.Len(t, lines, len(messages))
			for i, msg := range messages {
				if tc.plugin {
					var record map[string]any
					require.NoError(t, json.Unmarshal([]byte(lines[i]), &record))
					require.Equal(t, msg, record["@message"])
					require.Contains(t, record, "@level")
					require.Contains(t, record, "@timestamp")
				} else {
					require.Contains(t, lines[i], " msg="+msg)
					require.Contains(t, lines[i], " level=")
				}
			}
		})
	}
}

func TestLevelFromEnv(t *testing.T) {
	tests := []struct {
		env  string
		want Level
	}{
		{env: "trace", want: LevelTrace},
		{env: "debug", want: slog.LevelDebug},
		{env: "info", want: slog.LevelInfo},
		{env: "warn", want: slog.LevelWarn},
		{env: " WARN ", want: slog.LevelWarn},
		{env: "error", want: slog.LevelError},
	}
	for _, tc := range tests {
		t.Run("env="+tc.env, func(t *testing.T) {
			t.Setenv(env.LogLevel, tc.env)
			assert.Equal(t, tc.want, settings.LoggerLevel())
		})
	}
}

// go-plugin reads each stderr line as JSON with hclog's keys, and drops to a raw debug line when @timestamp has another layout.
func TestPluginHandlerWritesTheFormatGoPluginParses(t *testing.T) {
	var buf bytes.Buffer
	logger := NewSLogLogger(NewPluginHandler(&buf, &slog.HandlerOptions{Level: LevelTrace}))

	logger.Logger.Log(context.Background(), LevelTrace, "tracing")
	logger.With("pluginId", "example").Debug("debugging")
	logger.Info("informing", "count", 2)
	logger.Warn("warning", slog.Group("req", "msg", "grouped keys are kept"))
	logger.Error("failing", "error", errors.New("boom"))

	var got []map[string]any
	for line := range bytes.Lines(buf.Bytes()) {
		var entry map[string]any
		require.NoError(t, json.Unmarshal(line, &entry), string(line))
		_, err := time.Parse(pluginTimeFormat, entry["@timestamp"].(string))
		require.NoError(t, err)
		delete(entry, "@timestamp")
		got = append(got, entry)
	}
	assert.Equal(t, []map[string]any{
		{"@level": "trace", "@message": "tracing"},
		{"@level": "debug", "@message": "debugging", "pluginId": "example"},
		{"@level": "info", "@message": "informing", "count": 2.0},
		{"@level": "warn", "@message": "warning", "req": map[string]any{"msg": "grouped keys are kept"}},
		{"@level": "error", "@message": "failing", "error": "boom"},
	}, got)
}

func TestPluginHandlerLevel(t *testing.T) {
	var buf bytes.Buffer
	logger := NewSLogLogger(NewPluginHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn}))
	logger.Info("dropped")
	logger.Warn("kept")
	assert.Equal(t, 1, bytes.Count(buf.Bytes(), []byte("\n")))
	assert.Contains(t, buf.String(), `"@message":"kept"`)
}

func TestFromContext(t *testing.T) {
	t.Run("returns the DefaultLogger when the context has none", func(t *testing.T) {
		previous := DefaultLogger
		DefaultLogger = &NoOpLogger{}
		t.Cleanup(func() { DefaultLogger = previous })
		assert.Same(t, DefaultLogger, FromContext(context.Background()))
	})

	t.Run("returns the logger in the context, with the context attached", func(t *testing.T) {
		var buf bytes.Buffer
		logger := NewSLogLogger(NewPluginHandler(&buf, nil)).With("pluginId", "example")
		ctx := Context(context.Background(), logger)

		got, ok := FromContext(ctx).(*SLogLogger)
		require.True(t, ok)
		assert.Equal(t, ctx, got.ctx)
		got.Info("hello")
		assert.Contains(t, buf.String(), `"pluginId":"example"`)
	})
}

func TestLaunchLogLevel(t *testing.T) {
	logger := DefaultLogger.(*SLogLogger).Logger.With("component", "test")
	before := settings.DefaultLogLevel().Level()
	for _, value := range []string{" WARN ", "trace"} {
		release, err := settings.Install(&settings.Snapshot{Values: map[string]*string{env.LogLevel: &value}})
		require.NoError(t, err)
		t.Cleanup(release)
		enabled := value == "trace"
		require.Equal(t, enabled, logger.Enabled(t.Context(), slog.LevelDebug))
		require.Equal(t, enabled, New().Logger.Enabled(t.Context(), slog.LevelDebug))
		_, err = settings.Install(&settings.Snapshot{})
		require.Error(t, err)
		require.Equal(t, enabled, logger.Enabled(t.Context(), slog.LevelDebug))
		release()
		require.Equal(t, before, settings.DefaultLogLevel().Level())
	}
}

func BenchmarkDisabledDebug(b *testing.B) {
	release, err := settings.Install(&settings.Snapshot{Values: map[string]*string{env.LogLevel: new("INFO")}})
	require.NoError(b, err)
	b.Cleanup(release)
	b.ReportAllocs()
	for b.Loop() {
		DefaultLogger.Debug("disabled")
	}
}
