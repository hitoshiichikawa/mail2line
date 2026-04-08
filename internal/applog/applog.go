package applog

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
)

// Logger is a small leveled logger writing to a file.
type Logger struct {
	level int
	out   *log.Logger
}

const (
	lvlInfo = iota
	lvlWarn
	lvlError
)

// New opens (or creates) the log file in append mode with mode 0600 and returns
// a Logger configured for the given level ("info"/"warn"/"error").
func New(path, level string) (*Logger, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	return &Logger{
		level: parseLevel(level),
		out:   log.New(io.MultiWriter(f), "", log.LstdFlags|log.LUTC),
	}, nil
}

// NewStderr is a fallback used when the configured log file cannot be opened.
func NewStderr(level string) *Logger {
	return &Logger{
		level: parseLevel(level),
		out:   log.New(os.Stderr, "", log.LstdFlags|log.LUTC),
	}
}

func parseLevel(s string) int {
	switch strings.ToLower(s) {
	case "warn", "warning":
		return lvlWarn
	case "error":
		return lvlError
	default:
		return lvlInfo
	}
}

func (l *Logger) Info(format string, a ...any)  { l.log(lvlInfo, "INFO", format, a...) }
func (l *Logger) Warn(format string, a ...any)  { l.log(lvlWarn, "WARN", format, a...) }
func (l *Logger) Error(format string, a ...any) { l.log(lvlError, "ERROR", format, a...) }

func (l *Logger) log(lvl int, tag, format string, a ...any) {
	if lvl < l.level {
		return
	}
	l.out.Output(3, fmt.Sprintf(tag+" "+format, a...))
}
