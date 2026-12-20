package logging

import (
	"io"
	"log/slog"
	"os"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginconfig/settings"
)

// FormatPlugin is the JSON format that Grafana reads from a plugin process's stderr.
// go-plugin parses each line with hclog's keys (@timestamp, @level and @message), so Grafana keeps the level and fields of each line.
const FormatPlugin Format = "plugin"

// LevelTrace is the level below slog.LevelDebug. FormatPlugin writes it as "trace".
const LevelTrace Level = settings.LevelTrace

// pluginTimeFormat is the only @timestamp layout go-plugin parses: it logs a line with any other layout as raw text, at debug.
const pluginTimeFormat = "2006-01-02T15:04:05.000000Z07:00"

func newStderrLogger(level slog.Leveler) *SLogLogger {
	opts := &slog.HandlerOptions{Level: level}
	if settings.LaunchedByGoPlugin() {
		return NewSLogLogger(NewPluginHandler(os.Stderr, opts))
	}
	return NewSLogLogger(slog.NewTextHandler(os.Stderr, opts))
}

// New returns a stderr logger with the same format as the built-in logger.
// It captures the current launch level or, outside plugin.Run, GF_PLUGIN_LOG_LEVEL.
func New() *SLogLogger {
	return newStderrLogger(settings.LoggerLevel())
}

// NewPluginHandler returns a slog.Handler that writes FormatPlugin to w.
// opts.ReplaceAttr, if set, runs before the keys are renamed.
func NewPluginHandler(w io.Writer, opts *slog.HandlerOptions) slog.Handler {
	var o slog.HandlerOptions
	if opts != nil {
		o = *opts
	}
	replace := o.ReplaceAttr
	o.ReplaceAttr = func(groups []string, a slog.Attr) slog.Attr {
		if replace != nil {
			a = replace(groups, a)
		}
		if len(groups) > 0 {
			return a
		}
		switch a.Key {
		case slog.TimeKey:
			if a.Value.Kind() == slog.KindTime {
				return slog.String("@timestamp", a.Value.Time().Format(pluginTimeFormat))
			}
		case slog.LevelKey:
			if level, ok := a.Value.Any().(slog.Level); ok {
				return slog.String("@level", levelName(level))
			}
		case slog.MessageKey:
			return slog.String("@message", a.Value.String())
		}
		return a
	}
	return slog.NewJSONHandler(w, &o)
}

// levelName is the hclog name of a level, which go-plugin maps back to a level.
func levelName(level Level) string {
	switch {
	case level < slog.LevelDebug:
		return "trace"
	case level < slog.LevelInfo:
		return "debug"
	case level < slog.LevelWarn:
		return "info"
	case level < slog.LevelError:
		return "warn"
	default:
		return "error"
	}
}
