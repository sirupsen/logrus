// TinyGo currently (v0.45.0) doesn't fully support log/syslog;
// https://tinygo.org/docs/reference/lang-support/stdlib/#logsyslog
//go:build !windows && !nacl && !plan9 && !tinygo

package syslog_test

import (
	"log/syslog"

	"github.com/sirupsen/logrus"
	lsyslog "github.com/sirupsen/logrus/hooks/syslog"
)

// ExampleNewSyslogHook demonstrates how to send log entries to a remote
// syslog server over UDP.
func ExampleNewSyslogHook() {
	logger := logrus.New()
	hook, err := lsyslog.NewSyslogHook("udp", "localhost:514", syslog.LOG_INFO, "")
	if err != nil {
		logger.Fatal(err)
	}
	logger.AddHook(hook)

	logger.Info("Hello syslog")
}

// ExampleNewSyslogHook_local demonstrates how to connect to the local
// syslog daemon by leaving the network and address unspecified.
func ExampleNewSyslogHook_local() {
	logger := logrus.New()
	hook, err := lsyslog.NewSyslogHook("", "", syslog.LOG_INFO, "")
	if err != nil {
		logger.Fatal(err)
	}
	logger.AddHook(hook)

	logger.Info("Hello syslog")
}

// customHook restricts syslog logging to warning and more severe levels.
type customHook struct {
	*lsyslog.SyslogHook
}

func (h *customHook) Levels() []logrus.Level {
	return []logrus.Level{
		logrus.PanicLevel,
		logrus.FatalLevel,
		logrus.ErrorLevel,
		logrus.WarnLevel,
	}
}

// ExampleNewSyslogHook_customLevels demonstrates how to restrict syslog
// logging to warnings and more severe levels while retaining debug-level
// logging locally. By default, the syslog hook handles all log levels,
// regardless of the priority passed to [NewSyslogHook].
func ExampleNewSyslogHook_customLevels() {
	logger := logrus.New()
	logger.SetLevel(logrus.DebugLevel)

	hook, err := lsyslog.NewSyslogHook("tcp", "localhost:5140", syslog.LOG_WARNING, "myTag")
	if err != nil {
		logger.Fatal(err)
	}
	logger.AddHook(&customHook{hook})

	logger.Debug("Logged locally only")
	logger.Warn("Logged locally and to syslog")
}
