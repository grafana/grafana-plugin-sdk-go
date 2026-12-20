package settings

import (
	"log/slog"
	"strings"
)

// LevelTrace is the level below debug used by the plugin log format.
const LevelTrace = slog.LevelDebug - 4

var defaultLevel = newDefaultLevel()

func newDefaultLevel() *slog.LevelVar {
	level := new(slog.LevelVar)
	level.Set(parseLevel(Get(LogLevel)))
	return level
}

// DefaultLogLevel tracks the active launch for the built-in logger and its children.
func DefaultLogLevel() slog.Leveler { return defaultLevel }

// LoggerLevel returns a fixed level for a newly constructed logger.
func LoggerLevel() slog.Level {
	if active.Load() != nil {
		return defaultLevel.Level()
	}
	return parseLevel(Get(LogLevel))
}

func parseLevel(value string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(value)) {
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
