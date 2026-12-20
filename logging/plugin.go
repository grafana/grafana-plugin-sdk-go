package logging

import (
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/v3/config/env"
	processenv "github.com/grafana/grafana-plugin-sdk-go/v3/internal/env"
)

// FormatPlugin is the JSON format that Grafana reads from a plugin process's stderr.
// go-plugin parses each line with hclog's keys (@timestamp, @level and @message), so Grafana keeps the level and fields of each line.
const FormatPlugin Format = "plugin"

// LevelTrace is the level below slog.LevelDebug. FormatPlugin writes it as "trace".
const LevelTrace Level = slog.LevelDebug - 4

// pluginTimeFormat is the only @timestamp layout go-plugin parses: it logs a line with any other layout as raw text, at debug.
const pluginTimeFormat = "2006-01-02T15:04:05.000000Z07:00"

// The default logger is created before Run resolves the log level.
type processLevel struct{}

func (processLevel) Level() slog.Level { return levelFromEnv() }

func newDefaultLogger() *SLogLogger {
	return NewSLogLogger(NewPluginHandler(os.Stderr, &slog.HandlerOptions{Level: processLevel{}}))
}

// New returns a logger that writes FormatPlugin to stderr, at the level in env.LogLevel
// (trace, debug, info, warn or error), or at debug when it is unset or unknown.
func New() *SLogLogger {
	return NewSLogLogger(NewPluginHandler(os.Stderr, &slog.HandlerOptions{Level: levelFromEnv()}))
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

func levelFromEnv() Level {
	switch strings.ToLower(strings.TrimSpace(processenv.Get(env.LogLevel))) {
	case "trace":
		return LevelTrace
	case "info":
		return slog.LevelInfo
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelDebug
	}
}
