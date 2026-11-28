// Package ui handles user interaction, logging, and progress display.
package ui

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
)

// Log is the global logger instance
var Log *slog.Logger

func init() {
	// Default to info level
	Setup("info")
}

// Setup initializes the global logger with the specified level
func Setup(levelStr string) {
	var level slog.Level
	switch strings.ToLower(levelStr) {
	case "debug":
		level = slog.LevelDebug
	case "info":
		level = slog.LevelInfo
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	default:
		// Fallback to info
		level = slog.LevelInfo
	}

	opts := &slog.HandlerOptions{
		Level: level,
	}

	// Human-readable CLI messages on stderr ("Warning: ...", "Error: ...").
	Log = slog.New(&cliHandler{w: os.Stderr, level: opts.Level, mu: &sync.Mutex{}})
	slog.SetDefault(Log)
}

// cliHandler formats log records as plain CLI messages: info as is,
// warnings and errors with a "Warning:"/"Error:" prefix, debug with
// "debug:" and its attributes. No timestamps or key=value noise.
type cliHandler struct {
	w     io.Writer
	level slog.Leveler
	attrs []slog.Attr
	mu    *sync.Mutex
}

func (h *cliHandler) Enabled(_ context.Context, l slog.Level) bool {
	return l >= h.level.Level()
}

func (h *cliHandler) Handle(_ context.Context, r slog.Record) error {
	var b strings.Builder
	switch {
	case r.Level >= slog.LevelError:
		b.WriteString("Error: ")
	case r.Level >= slog.LevelWarn:
		b.WriteString("Warning: ")
	case r.Level < slog.LevelInfo:
		b.WriteString("debug: ")
	}
	b.WriteString(r.Message)
	add := func(a slog.Attr) bool {
		fmt.Fprintf(&b, " %s=%v", a.Key, a.Value)
		return true
	}
	for _, a := range h.attrs {
		add(a)
	}
	r.Attrs(add)
	b.WriteByte('\n')
	h.mu.Lock()
	defer h.mu.Unlock()
	_, err := io.WriteString(h.w, b.String())
	return err
}

func (h *cliHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	c := *h
	c.attrs = append(append([]slog.Attr(nil), h.attrs...), attrs...)
	return &c
}

func (h *cliHandler) WithGroup(string) slog.Handler { return h }

// Debug logs at Debug level
func Debug(msg string, args ...any) {
	Log.Debug(msg, args...)
}

// Info logs at Info level
func Info(msg string, args ...any) {
	Log.Info(msg, args...)
}

// Warn logs at Warn level
func Warn(msg string, args ...any) {
	Log.Warn(msg, args...)
}

// Error logs at Error level
func Error(msg string, args ...any) {
	Log.Error(msg, args...)
}
