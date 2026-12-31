//go:build !windows && !nacl && !plan9

// Package syslog provides a Logrus hook for sending log entries to
// a local or remote syslog server using the standard library's
// [log/syslog] package.
//
// The hook maps Logrus levels to syslog priorities and uses the logger's
// formatter to format entries.
//
// By default, the hook handles all log levels enabled by the logger.
// To restrict the levels sent to syslog independently of the logger's
// level, embed [SyslogHook] in a custom hook and override its Levels
// method.
package syslog

import (
	"fmt"
	"log/syslog"
	"os"

	"github.com/sirupsen/logrus"
)

// SyslogHook sends log entries to a syslog server.
type SyslogHook struct {
	Writer        *syslog.Writer
	SyslogNetwork string
	SyslogRaddr   string
}

var _ logrus.Hook = (*SyslogHook)(nil)

// NewSyslogHook creates a hook that sends log entries to a syslog server.
//
// The network, raddr, priority, and tag arguments are passed to
// [syslog.Dial]. To connect to the local syslog service, specify empty
// strings for network and raddr.
//
// The facility portion of priority determines the syslog facility; the severity
// portion of priority is ignored because each message's severity is determined
// by the log entry's level.
//
// For example:
//
//	hook, err := NewSyslogHook("udp", "localhost:514", syslog.LOG_USER, "")
//	if err == nil {
//		log.AddHook(hook)
//	}
//
// The caller is responsible for closing the hook's Writer when it is
// no longer needed.
func NewSyslogHook(network, raddr string, priority syslog.Priority, tag string) (*SyslogHook, error) {
	w, err := syslog.Dial(network, raddr, priority, tag)
	if err != nil {
		return nil, err
	}
	return &SyslogHook{w, network, raddr}, nil
}

// Fire formats the entry and sends it to syslog with the corresponding
// syslog priority. Entries with unsupported levels are ignored.
func (hook *SyslogHook) Fire(entry *logrus.Entry) error {
	line, err := entry.String()
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "Unable to read entry, %v", err)
		return err
	}

	switch entry.Level {
	case logrus.PanicLevel:
		return hook.Writer.Crit(line)
	case logrus.FatalLevel:
		return hook.Writer.Crit(line)
	case logrus.ErrorLevel:
		return hook.Writer.Err(line)
	case logrus.WarnLevel:
		return hook.Writer.Warning(line)
	case logrus.InfoLevel:
		return hook.Writer.Info(line)
	case logrus.DebugLevel, logrus.TraceLevel:
		return hook.Writer.Debug(line)
	default:
		return nil
	}
}

// Levels returns all Logrus levels supported by the hook.
func (hook *SyslogHook) Levels() []logrus.Level {
	return logrus.AllLevels
}
