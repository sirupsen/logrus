package slog_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	lslog "github.com/sirupsen/logrus/hooks/slog"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHook(t *testing.T) {
	tests := []struct {
		name   string
		mapper func(logrus.Level) slog.Level
		fn     func(*logrus.Logger)
		want   []string
	}{
		{
			name: "defaults",
			fn: func(log *logrus.Logger) {
				log.Info("info")
			},
			want: []string{
				"level=INFO msg=info",
			},
		},
		{
			name: "with fields",
			fn: func(log *logrus.Logger) {
				log.WithFields(logrus.Fields{
					"chicken": "cluck",
				}).Error("error")
			},
			want: []string{
				"level=ERROR msg=error chicken=cluck",
			},
		},
		{
			name: "level mapper",
			mapper: func(logrus.Level) slog.Level {
				return slog.LevelInfo
			},
			fn: func(log *logrus.Logger) {
				log.WithFields(logrus.Fields{
					"chicken": "cluck",
				}).Error("error")
			},
			want: []string{
				"level=INFO msg=error chicken=cluck",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			buf := &bytes.Buffer{}
			slogger := slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{
				// Remove timestamps from logs, for easier comparison
				ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
					if a.Key == slog.TimeKey {
						return slog.Attr{}
					}
					return a
				},
			}))
			log := logrus.New()
			log.Out = io.Discard
			log.AddHook(lslog.NewHook(slogger, &lslog.HookOptions{
				LevelMapper: tt.mapper,
			}))
			tt.fn(log)
			got := strings.Split(strings.TrimSpace(buf.String()), "\n")
			if len(got) != len(tt.want) {
				t.Errorf("Got %d log lines, expected %d", len(got), len(tt.want))
				return
			}
			for i, line := range got {
				if line != tt.want[i] {
					t.Errorf("line %d differs from expectation.\n Got: %s\nWant: %s", i, line, tt.want[i])
				}
			}
		})
	}
}

type errorHandler struct{}

var _ slog.Handler = (*errorHandler)(nil)

func (h *errorHandler) Enabled(context.Context, slog.Level) bool {
	return true
}

func (h *errorHandler) Handle(context.Context, slog.Record) error {
	return errors.New("boom")
}

func (h *errorHandler) WithAttrs([]slog.Attr) slog.Handler {
	return h
}

func (h *errorHandler) WithGroup(string) slog.Handler {
	return h
}

func TestHook_error_propagates(t *testing.T) {
	stderr := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("failed to create pipe: %v", err)
	}
	os.Stderr = w
	t.Cleanup(func() {
		_ = r.Close()
	})

	slogger := slog.New(&errorHandler{})
	log := logrus.New()
	log.SetOutput(io.Discard)
	log.AddHook(lslog.NewHook(slogger, nil))
	log.WithField("key", "value").Error("test error")

	// Restore stderr before closing the pipe writer to avoid leaving os.Stderr
	// pointing at a closed file descriptor.
	os.Stderr = stderr
	_ = w.Close()
	gotStderr, _ := io.ReadAll(r)
	if !bytes.Contains(gotStderr, []byte("boom")) {
		t.Errorf("expected stderr to contain 'boom', got: %s", string(gotStderr))
	}
}

type recordHandler struct {
	slog.Handler
	record slog.Record
}

func (h *recordHandler) Handle(ctx context.Context, r slog.Record) error {
	h.record = r
	return h.Handler.Handle(ctx, r)
}

// TestHook_source verifies that the hook preserves the original caller's
// source position and forwards a zero PC when caller information is unavailable.
func TestHook_source(t *testing.T) {
	if runtime.Compiler == "tinygo" {
		// TinyGo currently (v0.45.0) doesn't support `runtime.Caller`;
		// https://tinygo.org/docs/reference/lang-support/stdlib/#logslog
		t.Skip("TinyGo does not support runtime.Caller")
	}

	for _, tc := range []struct {
		doc          string
		reportCaller bool
		zeroPC       bool
	}{
		{doc: "with caller", reportCaller: true},
		{doc: "without caller"},
		{doc: "zero PC", zeroPC: true},
	} {
		t.Run(tc.doc, func(t *testing.T) {
			var source *slog.Source
			handler := &recordHandler{
				Handler: slog.NewTextHandler(io.Discard, &slog.HandlerOptions{
					AddSource: true,
					ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
						if a.Key == slog.SourceKey {
							source = a.Value.Any().(*slog.Source)
						}
						return a
					},
				}),
			}
			hook := lslog.NewHook(slog.New(handler), nil)

			log := logrus.New()
			log.SetOutput(io.Discard)
			log.SetReportCaller(tc.reportCaller)
			log.AddHook(hook)

			if tc.zeroPC {
				entry := logrus.NewEntry(log)
				entry.Level = logrus.InfoLevel
				entry.Caller = &runtime.Frame{}
				require.NoError(t, hook.Fire(entry))
				assert.Zero(t, handler.record.PC)
				require.NotNil(t, source)
				assert.Equal(t, slog.Source{}, *source)
				return
			}

			pc, file, line, ok := runtime.Caller(0)
			log.Info("info with source")
			require.True(t, ok)
			require.NotNil(t, source)

			if !tc.reportCaller {
				assert.Zero(t, handler.record.PC)
				assert.Equal(t, slog.Source{}, *source)
				return
			}

			require.NotZero(t, handler.record.PC)
			assert.Equal(t, file, source.File)
			assert.Equal(t, line+1, source.Line)
			assert.Equal(t, runtime.FuncForPC(pc).Name(), source.Function)
		})
	}
}

func TestHookLevelMapping(t *testing.T) {
	tests := []struct {
		level logrus.Level
		want  string
	}{
		{level: logrus.PanicLevel, want: "ERROR+4"},
		{level: logrus.FatalLevel, want: "ERROR+2"},
		{level: logrus.ErrorLevel, want: "ERROR"},
		{level: logrus.WarnLevel, want: "WARN"},
		{level: logrus.InfoLevel, want: "INFO"},
		{level: logrus.DebugLevel, want: "DEBUG"},
		{level: logrus.TraceLevel, want: "DEBUG-4"},
	}

	for _, tc := range tests {
		t.Run(tc.level.String(), func(t *testing.T) {
			var buf bytes.Buffer
			hook := lslog.NewHook(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{
				Level: slog.LevelDebug - 4, // slogLevelTrace
				ReplaceAttr: func(_ []string, attr slog.Attr) slog.Attr {
					if attr.Key == slog.TimeKey {
						return slog.Attr{}
					}
					return attr
				},
			})), nil)

			logger := logrus.New()
			logger.SetOutput(io.Discard)
			entry := logrus.NewEntry(logger)
			entry.Level = tc.level
			entry.Message = "message"

			require.NoError(t, hook.Fire(entry))
			assert.Contains(t, buf.String(), "level="+tc.want+" ")
		})
	}
}

// TestHookHandler_RecursionGuard verifies that the slog Hook and Handler can be
// composed without recursively forwarding a record back through Logrus
// loggers it has already traversed.
func TestHookHandler_RecursionGuard(t *testing.T) {
	t.Run("same logger", func(t *testing.T) {
		logger, hook := test.NewNullLogger()

		slogger := slog.New(lslog.NewHandler(logger, nil))
		logger.AddHook(lslog.NewHook(slogger, nil))

		logger.Info("hello")

		entries := hook.AllEntries()
		require.Len(t, entries, 1)
		assert.Equal(t, "hello", entries[0].Message)
	})

	t.Run("different logger", func(t *testing.T) {
		loggerA, hookA := test.NewNullLogger()
		loggerB, hookB := test.NewNullLogger()

		slogger := slog.New(lslog.NewHandler(loggerB, nil))
		loggerA.AddHook(lslog.NewHook(slogger, nil))

		loggerA.Info("hello")

		entriesA := hookA.AllEntries()
		require.Len(t, entriesA, 1)
		assert.Equal(t, "hello", entriesA[0].Message)

		entriesB := hookB.AllEntries()
		require.Len(t, entriesB, 1)
		assert.Equal(t, "hello", entriesB[0].Message)
	})

	t.Run("multiple loggers", func(t *testing.T) {
		loggerA, hookA := test.NewNullLogger()
		loggerB, hookB := test.NewNullLogger()

		sloggerA := slog.New(lslog.NewHandler(loggerA, nil))
		sloggerB := slog.New(lslog.NewHandler(loggerB, nil))

		loggerA.AddHook(lslog.NewHook(sloggerB, nil))
		loggerB.AddHook(lslog.NewHook(sloggerA, nil))

		loggerA.Info("hello")

		entriesA := hookA.AllEntries()
		require.Len(t, entriesA, 1)
		assert.Equal(t, "hello", entriesA[0].Message)

		entriesB := hookB.AllEntries()
		require.Len(t, entriesB, 1)
		assert.Equal(t, "hello", entriesB[0].Message)
	})
}

// TestHookHandler_RecursionGuardPreservesContext verifies that adding recursion
// tracking does not discard context values carried by a Logrus entry.
func TestHookHandler_RecursionGuardPreservesContext(t *testing.T) {
	type ctxKey struct{}

	logger, hook := test.NewNullLogger()
	slogger := slog.New(lslog.NewHandler(logger, nil))
	logger.AddHook(lslog.NewHook(slogger, nil))

	ctx := context.WithValue(context.Background(), ctxKey{}, "value")
	logger.WithContext(ctx).Info("hello")

	entries := hook.AllEntries()
	require.Len(t, entries, 1)
	require.NotNil(t, entries[0].Context)
	assert.Equal(t, "value", entries[0].Context.Value(ctxKey{}))
}

func TestHook_nilLoggerPanics(t *testing.T) {
	require.PanicsWithValue(t, "cannot create hook from nil logger", func() {
		lslog.NewHook(nil, nil)
	})
}

// TestHook_enabledRespectsSlogLevel verifies that entries below the
// slog handler's minimum level are not forwarded.
func TestHook_enabledRespectsSlogLevel(t *testing.T) {
	var buf bytes.Buffer
	handler := &recordHandler{
		Handler: slog.NewTextHandler(&buf, &slog.HandlerOptions{
			Level: slog.LevelWarn,
		}),
	}
	hook := lslog.NewHook(slog.New(handler), nil)

	logger := logrus.New()
	entry := logrus.NewEntry(logger)
	entry.Level = logrus.InfoLevel
	entry.Message = "suppressed"

	require.NoError(t, hook.Fire(entry))
	assert.Empty(t, buf.String())
	assert.Equal(t, slog.Record{}, handler.record)
}
