// TinyGo currently (v0.45.0) doesn't fully support log/syslog;
// https://tinygo.org/docs/reference/lang-support/stdlib/#logsyslog
//go:build !windows && !nacl && !plan9 && !tinygo

package syslog_test

import (
	"errors"
	"fmt"
	"io"
	"log/syslog"
	"net"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	lsyslog "github.com/sirupsen/logrus/hooks/syslog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSyslogHook verifies hook registration and the mapping of Logrus
// levels to syslog priorities.
func TestSyslogHook(t *testing.T) {
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = conn.Close()
	})

	hook, err := lsyslog.NewSyslogHook(
		"udp4", conn.LocalAddr().String(), syslog.LOG_USER, "logrus-test",
	)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = hook.Writer.Close()
	})

	logger := logrus.New()
	logger.SetOutput(io.Discard)
	logger.SetFormatter(&logrus.TextFormatter{
		DisableColors:    true,
		DisableTimestamp: true,
	})
	logger.AddHook(hook)

	assert.Equal(t, "udp4", hook.SyslogNetwork)
	assert.Equal(t, conn.LocalAddr().String(), hook.SyslogRaddr)
	assert.Equal(t, logrus.AllLevels, hook.Levels())

	for _, level := range logrus.AllLevels {
		assert.Equal(t, []logrus.Hook{hook}, logger.Hooks[level])
	}

	tests := []struct {
		level    logrus.Level
		priority syslog.Priority
	}{
		{level: logrus.PanicLevel, priority: syslog.LOG_CRIT},
		{level: logrus.FatalLevel, priority: syslog.LOG_CRIT},
		{level: logrus.ErrorLevel, priority: syslog.LOG_ERR},
		{level: logrus.WarnLevel, priority: syslog.LOG_WARNING},
		{level: logrus.InfoLevel, priority: syslog.LOG_INFO},
		{level: logrus.DebugLevel, priority: syslog.LOG_DEBUG},
		{level: logrus.TraceLevel, priority: syslog.LOG_DEBUG},
	}

	for _, tc := range tests {
		t.Run(tc.level.String(), func(t *testing.T) {
			entry := &logrus.Entry{
				Logger:  logger,
				Level:   tc.level,
				Message: "oh hai",
			}

			require.NoError(t, hook.Fire(entry))

			require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))

			var buf [4096]byte
			n, _, err := conn.ReadFrom(buf[:])
			require.NoError(t, err)

			got := string(buf[:n])
			wantPrefix := fmt.Sprintf("<%d>", syslog.LOG_USER|tc.priority)

			assert.Contains(t, got, "logrus-test")
			assert.Contains(t, got, "oh hai")
			assert.GreaterOrEqual(t, len(got), len(wantPrefix))
			assert.Contains(t, got, wantPrefix)
		})
	}
}

// TestNewSyslogHookError verifies that connection errors are returned.
func TestNewSyslogHookError(t *testing.T) {
	h, err := lsyslog.NewSyslogHook(
		"invalid-network", "localhost:514", syslog.LOG_INFO, "",
	)
	require.Error(t, err)
	assert.Nil(t, h)
}

type errorFormatter struct {
	err error
}

func (f errorFormatter) Format(*logrus.Entry) ([]byte, error) {
	return nil, f.err
}

// TestSyslogHookFormatError verifies that formatting errors are returned
// without attempting to write to syslog.
func TestSyslogHookFormatError(t *testing.T) {
	want := errors.New("formatting failed")

	logger := logrus.New()
	logger.SetFormatter(errorFormatter{err: want})

	hook := &lsyslog.SyslogHook{}
	err := hook.Fire(&logrus.Entry{
		Logger: logger,
		Level:  logrus.InfoLevel,
	})

	require.ErrorIs(t, err, want)
}

// TestSyslogHookUnknownLevel verifies that unsupported levels are ignored.
func TestSyslogHookUnknownLevel(t *testing.T) {
	logger := logrus.New()
	hook := &lsyslog.SyslogHook{}

	err := hook.Fire(&logrus.Entry{
		Logger: logger,
		Level:  logrus.Level(100),
	})

	require.NoError(t, err)
}
