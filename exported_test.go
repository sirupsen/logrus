package logrus_test

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStandardLogger verifies that package-level configuration functions
// operate on the standard logger.
func TestStandardLogger(t *testing.T) {
	logger := logrus.New()
	logrus.ReplaceStandardLogger(t, logger)

	assert.Same(t, logger, logrus.StandardLogger())

	logrus.SetLevel(logrus.DebugLevel)
	assert.Equal(t, logrus.DebugLevel, logger.GetLevel())
	assert.Equal(t, logrus.DebugLevel, logrus.GetLevel())
	assert.True(t, logrus.IsLevelEnabled(logrus.DebugLevel))
	assert.False(t, logrus.IsLevelEnabled(logrus.TraceLevel))

	logrus.SetOutput(io.Discard)
	assert.Equal(t, io.Discard, logger.Out)

	formatter := &logrus.JSONFormatter{}
	logrus.SetFormatter(formatter)
	assert.Same(t, formatter, logger.Formatter)

	logrus.SetReportCaller(true)
	assert.True(t, logger.ReportCaller)
}

// TestExportedWith verifies that package-level With functions create
// entries associated with the standard logger.
func TestExportedWith(t *testing.T) {
	logger := logrus.New()
	logrus.ReplaceStandardLogger(t, logger)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	err := errors.New("some error")
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	entry := logrus.WithError(err)
	assert.Same(t, logger, entry.Logger)
	assert.Equal(t, err, entry.Data[logrus.ErrorKey])

	entry = logrus.WithContext(ctx)
	assert.Same(t, logger, entry.Logger)
	assert.Equal(t, ctx, entry.Context)

	entry = logrus.WithField("foo", "bar")
	assert.Same(t, logger, entry.Logger)
	assert.Equal(t, logrus.Fields{"foo": "bar"}, entry.Data)

	entry = logrus.WithFields(logrus.Fields{"foo": "bar"})
	assert.Same(t, logger, entry.Logger)
	assert.Equal(t, logrus.Fields{"foo": "bar"}, entry.Data)

	entry = logrus.WithTime(ts)
	assert.Same(t, logger, entry.Logger)
	assert.Equal(t, ts, entry.Time)
}

// TestExportedLogging verifies that package-level logging functions
// delegate to the standard logger with the expected level and message
// formatting, including spacing between arguments.
func TestExportedLogging(t *testing.T) {
	logger := logrus.New()
	logger.SetOutput(io.Discard)
	logger.SetLevel(logrus.TraceLevel)
	logrus.ReplaceStandardLogger(t, logger)

	hook := &test.Hook{}
	logrus.AddHook(hook)

	var exitCode int
	logger.ExitFunc = func(code int) {
		exitCode = code
	}

	tests := []struct {
		level logrus.Level
		log   func(...any)
		logf  func(string, ...any)
		logln func(...any)
		logFn func(logrus.LogFunction)
	}{
		{level: logrus.TraceLevel, log: logrus.Trace, logf: logrus.Tracef, logln: logrus.Traceln, logFn: logrus.TraceFn},
		{level: logrus.DebugLevel, log: logrus.Debug, logf: logrus.Debugf, logln: logrus.Debugln, logFn: logrus.DebugFn},
		{level: logrus.InfoLevel, log: logrus.Print, logf: logrus.Printf, logln: logrus.Println, logFn: logrus.PrintFn},
		{level: logrus.InfoLevel, log: logrus.Info, logf: logrus.Infof, logln: logrus.Infoln, logFn: logrus.InfoFn},
		{level: logrus.WarnLevel, log: logrus.Warn, logf: logrus.Warnf, logln: logrus.Warnln, logFn: logrus.WarnFn},
		{level: logrus.WarnLevel, log: logrus.Warning, logf: logrus.Warningf, logln: logrus.Warningln, logFn: logrus.WarningFn},
		{level: logrus.ErrorLevel, log: logrus.Error, logf: logrus.Errorf, logln: logrus.Errorln, logFn: logrus.ErrorFn},
		{level: logrus.FatalLevel, log: logrus.Fatal, logf: logrus.Fatalf, logln: logrus.Fatalln, logFn: logrus.FatalFn},
		{level: logrus.PanicLevel, log: logrus.Panic, logf: logrus.Panicf, logln: logrus.Panicln, logFn: logrus.PanicFn},
	}

	for _, tc := range tests {
		t.Run(tc.level.String(), func(t *testing.T) {
			variants := []struct {
				doc  string
				log  func()
				want string
			}{
				{
					doc:  "plain",
					log:  func() { tc.log("hello", "world") },
					want: "helloworld",
				},
				{
					doc:  "formatted",
					log:  func() { tc.logf("%s %s", "hello", "world") },
					want: "hello world",
				},
				{
					doc:  "line",
					log:  func() { tc.logln("hello", "world") },
					want: "hello world",
				},
				{
					doc: "function",
					log: func() {
						tc.logFn(func() []any { return []any{"hello", "world"} })
					},
					want: "helloworld",
				},
			}

			for _, variant := range variants {
				t.Run(variant.doc, func(t *testing.T) {
					hook.Reset()
					exitCode = 0

					if tc.level == logrus.PanicLevel {
						assert.Panics(t, variant.log)
					} else {
						variant.log()
					}

					entries := hook.AllEntries()
					require.Len(t, entries, 1)
					assert.Equal(t, tc.level, entries[0].Level)
					assert.Equal(t, variant.want, entries[0].Message)
					assert.Same(t, logger, entries[0].Logger)

					if tc.level == logrus.FatalLevel {
						assert.Equal(t, 1, exitCode)
					} else {
						assert.Zero(t, exitCode)
					}
				})
			}
		})
	}
}
