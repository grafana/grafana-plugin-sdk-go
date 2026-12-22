// Package log is a stub of plugin SDK v0's log package.
package log

import "context"

// Logger logs.
type Logger interface {
	FromContext(ctx context.Context) Logger
	Debug(msg string, args ...any)
	Info(msg string, args ...any)
	Warn(msg string, args ...any)
	Error(msg string, args ...any)
}

type nop struct{}

func (nop) Debug(string, ...any) {}
func (nop) Info(string, ...any)  {}
func (nop) Warn(string, ...any)  {}
func (nop) Error(string, ...any) {}

func (n nop) FromContext(context.Context) Logger { return n }

// DefaultLogger is the plugin's logger.
var DefaultLogger Logger = nop{}
