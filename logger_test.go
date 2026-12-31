package logrus_test

import (
	"bytes"
	"fmt"
	"io"
	"os/exec"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type testBufferPool struct {
	buffers []*bytes.Buffer
	get     int
}

func (p *testBufferPool) Get() *bytes.Buffer {
	p.get++
	return new(bytes.Buffer)
}

func (p *testBufferPool) Put(buf *bytes.Buffer) {
	p.buffers = append(p.buffers, buf)
}

// TestBufferPool verifies that loggers use the default buffer pool
// unless a logger-specific pool is configured.
func TestBufferPool(t *testing.T) {
	for _, override := range []bool{false, true} {
		t.Run(fmt.Sprintf("override=%t", override), func(t *testing.T) {
			defaultPool := new(testBufferPool)
			logrus.ReplaceBufferPool(t, defaultPool)

			l := logrus.New()
			l.SetOutput(discardWriter{io.Discard})

			localPool := new(testBufferPool)
			if override {
				l.SetBufferPool(localPool)
			}

			l.Info("test")

			if override {
				assert.Equal(t, 1, localPool.get)
				assert.Len(t, localPool.buffers, 1)
				assert.Zero(t, defaultPool.get)
				assert.Empty(t, defaultPool.buffers)
			} else {
				assert.Equal(t, 1, defaultPool.get)
				assert.Len(t, defaultPool.buffers, 1)
			}
		})
	}
}

// TestLoggerLogMethods verifies message formatting across the generic
// logging methods.
//
// Level-specific methods are covered indirectly by TestExportedLogging.
func TestLoggerLogMethods(t *testing.T) {
	logger, hook := test.NewNullLogger()
	logger.SetLevel(logrus.TraceLevel)

	tests := []struct {
		doc  string
		log  func()
		want string
	}{
		{doc: "Log/strings", log: func() { logger.Log(logrus.InfoLevel, "test", "test") }, want: "testtest"},
		{doc: "Log/mixed", log: func() { logger.Log(logrus.InfoLevel, "test", 10) }, want: "test10"},
		{doc: "Log/non-strings", log: func() { logger.Log(logrus.InfoLevel, 10, 10) }, want: "10 10"},
		{doc: "Logln/strings", log: func() { logger.Logln(logrus.InfoLevel, "test", "test") }, want: "test test"},
		{doc: "Logln/mixed", log: func() { logger.Logln(logrus.InfoLevel, "test", 10) }, want: "test 10"},
		{doc: "Logln/non-strings", log: func() { logger.Logln(logrus.InfoLevel, 10, 10) }, want: "10 10"},
		{doc: "Logf", log: func() { logger.Logf(logrus.InfoLevel, "test %d", 10) }, want: "test 10"},
		{doc: "LogFn", log: func() { logger.LogFn(logrus.InfoLevel, func() []any { return []any{"test", 10} }) }, want: "test10"},
	}

	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			hook.Reset()
			tc.log()

			require.Len(t, hook.Entries, 1)
			assert.Equal(t, tc.want, hook.Entries[0].Message)
			assert.Equal(t, logrus.InfoLevel, hook.Entries[0].Level)
		})
	}
}

// TestLoggerLogFnMethods verifies that function-based logging methods only
// evaluate their callback when the corresponding log level is enabled,
// and preserve their exit and panic semantics.
func TestLoggerLogFnMethods(t *testing.T) {
	tests := []struct {
		doc   string
		log   func(*logrus.Logger, logrus.LogFunction)
		level logrus.Level
		exit  bool
		panic bool
	}{
		{doc: "trace", log: (*logrus.Logger).TraceFn, level: logrus.TraceLevel},
		{doc: "debug", log: (*logrus.Logger).DebugFn, level: logrus.DebugLevel},
		{doc: "info", log: (*logrus.Logger).InfoFn, level: logrus.InfoLevel},
		{doc: "print", log: (*logrus.Logger).PrintFn, level: logrus.InfoLevel},
		{doc: "warn", log: (*logrus.Logger).WarnFn, level: logrus.WarnLevel},
		{doc: "warning", log: (*logrus.Logger).WarningFn, level: logrus.WarnLevel},
		{doc: "error", log: (*logrus.Logger).ErrorFn, level: logrus.ErrorLevel},
		{doc: "fatal", log: (*logrus.Logger).FatalFn, level: logrus.FatalLevel, exit: true},
		{doc: "panic", log: (*logrus.Logger).PanicFn, level: logrus.PanicLevel, panic: true},
		{
			doc: "logfn/fatal",
			log: func(logger *logrus.Logger, fn logrus.LogFunction) {
				logger.LogFn(logrus.FatalLevel, fn)
			},
			level: logrus.FatalLevel,
		},
		{
			doc: "logfn/panic",
			log: func(logger *logrus.Logger, fn logrus.LogFunction) {
				logger.LogFn(logrus.PanicLevel, fn)
			},
			level: logrus.PanicLevel,
		},
	}

	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			var buf bytes.Buffer
			log := logrus.New()
			log.SetOutput(&buf)

			var exitCode int
			log.ExitFunc = func(code int) {
				if !tc.exit {
					t.Errorf("unexpected call to ExitFunc(%d)", code)
				}
				exitCode = code
			}

			called := 0
			fn := func() []any {
				called++
				return []any{"message"}
			}

			if tc.level > logrus.PanicLevel {
				log.SetLevel(tc.level - 1)
				tc.log(log, fn)
				assert.Zero(t, called)
				assert.Empty(t, buf.String())
				if tc.exit {
					assert.Equal(t, 1, exitCode)
				} else {
					assert.Zero(t, exitCode)
				}
			}

			exitCode = 0
			log.SetLevel(tc.level)
			if tc.panic {
				assert.Panics(t, func() { tc.log(log, fn) })
			} else {
				tc.log(log, fn)
			}

			assert.Equal(t, 1, called)
			assert.Contains(t, buf.String(), "message")
			if tc.exit {
				assert.Equal(t, 1, exitCode)
			} else {
				assert.Zero(t, exitCode)
			}
		})
	}
}

// TestLoggerLogPanicLevelDoesNotPanic verifies that generic Log methods treat
// PanicLevel as severity only and do not trigger panic behavior.
//
// Regression and related history:
//   - https://github.com/sirupsen/logrus/pull/65
//   - https://github.com/sirupsen/logrus/pull/1283
func TestLoggerLogPanicLevelDoesNotPanic(t *testing.T) {
	tests := []struct {
		doc  string
		log  func(*logrus.Logger)
		want string
	}{
		{
			doc:  "Log",
			log:  func(logger *logrus.Logger) { logger.Log(logrus.PanicLevel, "boom") },
			want: "boom",
		},
		{
			doc:  "Logf",
			log:  func(logger *logrus.Logger) { logger.Logf(logrus.PanicLevel, "boom %d", 42) },
			want: "boom 42",
		},
		{
			doc:  "Logln",
			log:  func(logger *logrus.Logger) { logger.Logln(logrus.PanicLevel, "boom", 42) },
			want: "boom 42",
		},
		{
			doc: "LogFn",
			log: func(logger *logrus.Logger) {
				logger.LogFn(logrus.PanicLevel, func() []any { return []any{"boom", 42} })
			},
			want: "boom42",
		},
	}

	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			logger, hook := test.NewNullLogger()

			require.NotPanics(t, func() {
				tc.log(logger)
			})

			got := hook.LastEntry()
			require.NotNil(t, got)
			assert.Equal(t, logrus.PanicLevel, got.Level)
			assert.Equal(t, tc.want, got.Message)
		})
	}
}

// TestLoggerIsLevelEnabled verifies that the configured level and all
// more severe levels are enabled.
func TestLoggerIsLevelEnabled(t *testing.T) {
	log := logrus.New()
	for i, configured := range logrus.AllLevels {
		t.Run(configured.String(), func(t *testing.T) {
			log.SetLevel(configured)
			for j, level := range logrus.AllLevels {
				// AllLevels is ordered from most to least severe.
				want := j <= i
				assert.Equal(t, want, log.IsLevelEnabled(level), "configured level %s, tested level %s", configured, level)
			}
		})
	}
}

// TestLoggerSetNoLock verifies that logging works with locking disabled.
func TestLoggerSetNoLock(t *testing.T) {
	logger, hook := test.NewNullLogger()
	logger.SetNoLock()

	logger.Info("test")

	entries := hook.AllEntries()
	require.Len(t, entries, 1)
	assert.Equal(t, "test", entries[0].Message)
}

// TestLoggerExit verifies that Exit falls back to os.Exit when no
// custom ExitFunc is configured.
func TestLoggerExit(t *testing.T) {
	if reexecTest(t, "exit", func(t *testing.T) {
		logger := logrus.New()
		logger.ExitFunc = nil
		logger.Exit(23)
	}) {
		return
	}

	cmd := reexecCommand(t, "exit")
	out, err := cmd.CombinedOutput()

	var ee *exec.ExitError
	require.ErrorAs(t, err, &ee, "child output: %s", out)
	assert.Equal(t, 23, ee.ExitCode())
}

func TestLoggerPooledEntryDataIsReset(t *testing.T) {
	logger, hook := test.NewNullLogger()

	logger.WithField("first", 1).Info("one")
	logger.WithField("second", 2).Info("two")

	require.Len(t, hook.Entries, 2)
	assert.Equal(t, logrus.Fields{"first": 1}, hook.Entries[0].Data)
	assert.Equal(t, logrus.Fields{"second": 2}, hook.Entries[1].Data)
}
