// Package writer provides a Logrus hook that sends log entries to an
// [io.Writer] based on their log level.
//
// Multiple hooks can be used to route logs to different destinations,
// such as sending warnings and errors to stderr and informational
// and diagnostic messages to stdout.
package writer

import (
	"io"

	"github.com/sirupsen/logrus"
)

// Hook is a hook that writes logs of specified LogLevels to specified Writer
type Hook struct {
	Writer    io.Writer
	LogLevels []logrus.Level
}

var _ logrus.Hook = (*Hook)(nil)

// Fire will be called when some logging function is called with current hook
// It will format log entry to string and write it to appropriate writer
func (hook *Hook) Fire(entry *logrus.Entry) error {
	line, err := entry.Bytes()
	if err != nil {
		return err
	}
	n, err := hook.Writer.Write(line)
	if n < len(line) && err == nil {
		return io.ErrShortWrite
	}
	return err
}

// Levels define on which log levels this hook would trigger
func (hook *Hook) Levels() []logrus.Level {
	return hook.LogLevels
}
