package logrus_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type noopHook struct{}

func (noopHook) Levels() []logrus.Level   { return logrus.AllLevels }
func (noopHook) Fire(*logrus.Entry) error { return nil }

type nopBufferPool struct{}

func (nopBufferPool) Get() *bytes.Buffer { return new(bytes.Buffer) }
func (nopBufferPool) Put(*bytes.Buffer)  {}

type nopFormatter struct{}

func (nopFormatter) Format(*logrus.Entry) ([]byte, error) { return nil, nil }

type funcError func()

func (funcError) Error() string { return "boom" }

type contextKeyType string

type partialErrorFormatter struct{ err error }

func (f partialErrorFormatter) Format(*logrus.Entry) ([]byte, error) { return []byte("partial"), f.err }

// TestEntryNilData verifies that entries with nil Data support field
// derivation and logging, including fields added by hooks.
func TestEntryNilData(t *testing.T) {
	logger, hook := test.NewNullLogger()
	entry := &logrus.Entry{Logger: logger}

	derived := entry.WithField("key", "value")
	assert.Equal(t, logrus.Fields{"key": "value"}, derived.Data)
	assert.Nil(t, entry.Data)

	entry.Info("test")

	require.Len(t, hook.Entries, 1)
	assert.NotNil(t, hook.Entries[0].Data)
	assert.Empty(t, hook.Entries[0].Data)
	assert.Nil(t, entry.Data)
}

func TestEntryWithError(t *testing.T) {
	expErr := fmt.Errorf("kaboom at layer %d", 4711)
	logger, hook := test.NewNullLogger()

	logger.WithError(expErr).Error("default key")

	tmpKey := logrus.ErrorKey
	logrus.ErrorKey = "err" //nolint:reassign // ignore "reassigning variable ErrorKey in other package logrus (reassign)"
	t.Cleanup(func() {
		logrus.ErrorKey = tmpKey //nolint:reassign // ignore "reassigning variable ErrorKey in other package logrus (reassign)"
	})

	logger.WithError(expErr).Error("custom key")

	require.Len(t, hook.Entries, 2)
	assert.Equal(t, expErr, hook.Entries[0].Data["error"])
	assert.Equal(t, expErr, hook.Entries[1].Data["err"])
}

// TestEntryErrorFieldValues verifies that error fields are accepted, rejected,
// and formatted consistently across WithError, WithField, and WithFields.
//
// relates to https://github.com/sirupsen/logrus/pull/1577#discussion_r3799339160
func TestEntryErrorFieldValues(t *testing.T) {
	errFunc := funcError(func() {})
	fn := func() {}

	values := []struct {
		name  string
		value any
		valid bool
	}{
		{name: "error", value: errors.New("boom"), valid: true},
		{name: "function error", value: errFunc, valid: true},
		{name: "function error pointer", value: &errFunc, valid: true},
		{name: "string", value: "boom", valid: true},
		{name: "function", value: fn, valid: false},
		{name: "function pointer", value: &fn, valid: false},
	}

	tests := []struct {
		doc   string
		apply func(*logrus.Logger, any) *logrus.Entry
	}{
		{
			doc: "WithError",
			apply: func(logger *logrus.Logger, value any) *logrus.Entry {
				return logger.WithError(value.(error))
			},
		},
		{
			doc: "WithField",
			apply: func(logger *logrus.Logger, value any) *logrus.Entry {
				return logger.WithField(logrus.ErrorKey, value)
			},
		},
		{
			doc: "WithFields",
			apply: func(logger *logrus.Logger, value any) *logrus.Entry {
				return logger.WithFields(logrus.Fields{logrus.ErrorKey: value})
			},
		},
	}

	for _, tc := range tests {
		for _, val := range values {
			t.Run(tc.doc+"("+val.name+")", func(t *testing.T) {
				if _, ok := val.value.(error); tc.doc == "WithError" && !ok {
					t.Skip("WithError only accepts error values")
				}

				var buf bytes.Buffer

				logger := logrus.New()
				logger.SetOutput(&buf)
				logger.SetFormatter(&logrus.JSONFormatter{})

				tc.apply(logger, val.value).Error("test")

				var data map[string]any
				require.NoError(t, json.Unmarshal(buf.Bytes(), &data))

				if val.valid {
					assert.Equal(t, "boom", data[logrus.ErrorKey])
					assert.NotContains(t, data, logrus.FieldKeyLogrusError)
				} else {
					assert.NotContains(t, data, logrus.ErrorKey)
					assert.Contains(t, data, logrus.FieldKeyLogrusError)
				}
			})
		}
	}
}

func TestEntryWithContext(t *testing.T) {
	var contextKey contextKeyType = "foo"
	ctx := context.WithValue(context.Background(), contextKey, "bar")

	entry := logrus.NewEntry(logrus.New())

	assert.Equal(t, ctx, entry.WithContext(ctx).Context)
	assert.Nil(t, entry.Context)
}

func TestEntryWithContextPreservesData(t *testing.T) {
	logger, hook := test.NewNullLogger()

	// Initialize a parent Entry object with a key/value field.
	parentEntry := logger.WithField("parentKey", "parentValue")

	// Create two child Entry objects from the parent in different contexts.
	var contextKey1 contextKeyType = "foo"
	ctx1 := context.WithValue(context.Background(), contextKey1, "bar")
	childEntry1 := parentEntry.WithContext(ctx1)
	assert.Equal(t, ctx1, childEntry1.Context)

	var contextKey2 contextKeyType = "bar"
	ctx2 := context.WithValue(context.Background(), contextKey2, "baz")
	childEntry2 := parentEntry.WithContext(ctx2)
	assert.Equal(t, ctx2, childEntry2.Context)
	assert.NotEqual(t, ctx1, ctx2)

	childEntry1.Info("child 1")
	childEntry2.Info("child 2")
	parentEntry.Info("parent")

	require.Len(t, hook.Entries, 3)

	// Ensure that data set in the parent Entry are preserved in both children
	// and when the parent is reused.
	assert.Equal(t, "parentValue", hook.Entries[0].Data["parentKey"])
	assert.Equal(t, "parentValue", hook.Entries[1].Data["parentKey"])
	assert.Equal(t, "parentValue", hook.Entries[2].Data["parentKey"])
}

// TestEntryWithTime verifies that derived entries preserve their fields
// and explicitly set timestamps without modifying the parent entry.
func TestEntryWithTime(t *testing.T) {
	logger, hook := test.NewNullLogger()

	// Initialize a parent Entry object with a key/value field.
	parentEntry := logger.WithField("parentKey", "parentValue")

	// Create two child Entry objects from the parent with two different times.
	ts1 := time.Now()
	ts2 := ts1.Add(time.Hour)
	childEntry1 := parentEntry.WithTime(ts1)
	childEntry2 := parentEntry.WithTime(ts2).WithField("childKey", "childValue")

	childEntry1.Info("child 1")
	childEntry2.Info("child 2")
	parentEntry.Info("parent")

	require.Len(t, hook.Entries, 3)

	// Ensure that data set in the parent Entry are preserved in both children
	// and when the parent is reused.
	assert.Equal(t, "parentValue", hook.Entries[0].Data["parentKey"])
	assert.Equal(t, ts1, hook.Entries[0].Time)

	assert.Equal(t, ts2, hook.Entries[1].Time)
	assert.Equal(t, logrus.Fields{"parentKey": "parentValue", "childKey": "childValue"}, hook.Entries[1].Data)

	assert.False(t, hook.Entries[2].Time.IsZero())
	assert.Equal(t, logrus.Fields{"parentKey": "parentValue"}, hook.Entries[2].Data)

	assert.True(t, parentEntry.Time.IsZero())
	assert.Equal(t, logrus.Fields{"parentKey": "parentValue"}, parentEntry.Data)
}

// TestEntryLogMethods verifies message formatting and level filtering
// across the generic logging methods.
//
// In particular, PanicLevel and FatalLevel must be treated as severity
// only, without triggering a panic or exit.
//
// Regression and related history:
//   - https://github.com/sirupsen/logrus/pull/65
//   - https://github.com/sirupsen/logrus/pull/1283
func TestEntryLogMethods(t *testing.T) {
	logger, hook := test.NewNullLogger()
	logger.SetLevel(logrus.InfoLevel)
	logger.ExitFunc = func(code int) {
		t.Errorf("unexpected exit with code %d", code)
	}

	entry := logrus.NewEntry(logger)

	tests := []struct {
		doc  string
		log  func(logrus.Level)
		want string
	}{
		{doc: "Log/empty", log: func(l logrus.Level) { entry.Log(l) }},
		{doc: "Log/string", log: func(l logrus.Level) { entry.Log(l, "test") }, want: "test"},
		{doc: "Log/non-string", log: func(l logrus.Level) { entry.Log(l, 42) }, want: "42"},
		{doc: "Log/strings", log: func(l logrus.Level) { entry.Log(l, "test", "test") }, want: "testtest"},
		{doc: "Log/mixed", log: func(l logrus.Level) { entry.Log(l, "test", 42) }, want: "test42"},
		{doc: "Log/non-strings", log: func(l logrus.Level) { entry.Log(l, 42, 42) }, want: "42 42"},
		{doc: "Logf", log: func(l logrus.Level) { entry.Logf(l, "test %d", 42) }, want: "test 42"},
		{doc: "Logln/empty", log: func(l logrus.Level) { entry.Logln(l) }},
		{doc: "Logln/string", log: func(l logrus.Level) { entry.Logln(l, "test") }, want: "test"},
		{doc: "Logln/non-string", log: func(l logrus.Level) { entry.Logln(l, 42) }, want: "42"},
		{doc: "Logln/strings", log: func(l logrus.Level) { entry.Logln(l, "test", "test") }, want: "test test"},
		{doc: "Logln/mixed", log: func(l logrus.Level) { entry.Logln(l, "test", 42) }, want: "test 42"},
		{doc: "Logln/non-strings", log: func(l logrus.Level) { entry.Logln(l, 42, 42) }, want: "42 42"},
	}

	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			for _, level := range logrus.AllLevels {
				t.Run(level.String(), func(t *testing.T) {
					hook.Reset()

					require.NotPanics(t, func() {
						tc.log(level)
					})

					entries := hook.AllEntries()
					if level == logrus.DebugLevel || level == logrus.TraceLevel {
						assert.Empty(t, entries)
						return
					}

					require.Len(t, entries, 1)
					assert.Equal(t, level, entries[0].Level)
					assert.Equal(t, tc.want, entries[0].Message)
				})
			}
		})
	}
}

// TestEntryLogging verifies that level-specific logging methods use the
// expected level and message formatting, preserve entry fields, and
// trigger panic or exit behavior where appropriate.
func TestEntryLogging(t *testing.T) {
	logger, hook := test.NewNullLogger()
	logger.SetLevel(logrus.TraceLevel)

	var exitCode int
	logger.ExitFunc = func(code int) {
		exitCode = code
	}

	entry := logger.WithField("key", "value")

	tests := []struct {
		doc   string
		level logrus.Level
		log   func(*logrus.Entry, ...any)
		logf  func(*logrus.Entry, string, ...any)
		logln func(*logrus.Entry, ...any)
	}{
		{doc: "trace", level: logrus.TraceLevel, log: (*logrus.Entry).Trace, logf: (*logrus.Entry).Tracef, logln: (*logrus.Entry).Traceln},
		{doc: "debug", level: logrus.DebugLevel, log: (*logrus.Entry).Debug, logf: (*logrus.Entry).Debugf, logln: (*logrus.Entry).Debugln},
		{doc: "print", level: logrus.InfoLevel, log: (*logrus.Entry).Print, logf: (*logrus.Entry).Printf, logln: (*logrus.Entry).Println},
		{doc: "info", level: logrus.InfoLevel, log: (*logrus.Entry).Info, logf: (*logrus.Entry).Infof, logln: (*logrus.Entry).Infoln},
		{doc: "warn", level: logrus.WarnLevel, log: (*logrus.Entry).Warn, logf: (*logrus.Entry).Warnf, logln: (*logrus.Entry).Warnln},
		{doc: "warning", level: logrus.WarnLevel, log: (*logrus.Entry).Warning, logf: (*logrus.Entry).Warningf, logln: (*logrus.Entry).Warningln},
		{doc: "error", level: logrus.ErrorLevel, log: (*logrus.Entry).Error, logf: (*logrus.Entry).Errorf, logln: (*logrus.Entry).Errorln},
		{doc: "fatal", level: logrus.FatalLevel, log: (*logrus.Entry).Fatal, logf: (*logrus.Entry).Fatalf, logln: (*logrus.Entry).Fatalln},
		{doc: "panic", level: logrus.PanicLevel, log: (*logrus.Entry).Panic, logf: (*logrus.Entry).Panicf, logln: (*logrus.Entry).Panicln},
	}

	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			variants := []struct {
				doc  string
				log  func()
				want string
			}{
				{
					doc:  "plain",
					log:  func() { tc.log(entry, "hello", "world") },
					want: "helloworld",
				},
				{
					doc:  "formatted",
					log:  func() { tc.logf(entry, "%s %s", "hello", "world") },
					want: "hello world",
				},
				{
					doc:  "line",
					log:  func() { tc.logln(entry, "hello", "world") },
					want: "hello world",
				},
			}

			for _, variant := range variants {
				t.Run(variant.doc, func(t *testing.T) {
					hook.Reset()
					exitCode = 0

					checkEntry := func(got *logrus.Entry) {
						t.Helper()
						assert.Equal(t, tc.level, got.Level)
						assert.Equal(t, variant.want, got.Message)
						assert.Equal(t, logrus.Fields{"key": "value"}, got.Data)
						assert.Same(t, logger, got.Logger)
					}

					if tc.level == logrus.PanicLevel {
						func() {
							defer func() {
								p := recover()
								got, ok := p.(*logrus.Entry)
								require.True(t, ok, "expected *logrus.Entry, got %T", p)
								require.NotNil(t, got)
								checkEntry(got)
							}()
							variant.log()
						}()
					} else {
						variant.log()
					}

					entries := hook.AllEntries()
					require.Len(t, entries, 1)
					checkEntry(entries[0])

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

const (
	badMessage   = "this is going to panic"
	panicMessage = "this is broken"
)

type panickyHook struct{}

func (p *panickyHook) Levels() []logrus.Level {
	return []logrus.Level{logrus.InfoLevel}
}

func (p *panickyHook) Fire(entry *logrus.Entry) error {
	if entry.Message == badMessage {
		panic(panicMessage)
	}

	return nil
}

func TestEntryHooksPanic(t *testing.T) {
	logger := logrus.New()
	logger.SetOutput(io.Discard)
	logger.SetLevel(logrus.InfoLevel)
	logger.AddHook(&panickyHook{})

	defer func() {
		p := recover()
		assert.NotNil(t, p)
		assert.Equal(t, panicMessage, p)

		entry := logrus.NewEntry(logger)
		entry.Info("another message")
	}()

	entry := logrus.NewEntry(logger)
	entry.Info(badMessage)
}

// TestEntryDerivationPreservesCaller verifies that derived entries retain
// explicitly set caller information.
func TestEntryDerivationPreservesCaller(t *testing.T) {
	entry := logrus.NewEntry(logrus.New())
	entry.Caller = &runtime.Frame{
		Function: "example.function",
		File:     "example.go",
		Line:     42,
	}

	tests := []struct {
		doc    string
		derive func(*logrus.Entry) *logrus.Entry
	}{
		{
			doc:    "Dup",
			derive: func(entry *logrus.Entry) *logrus.Entry { return entry.Dup() },
		},
		{
			doc:    "WithContext",
			derive: func(entry *logrus.Entry) *logrus.Entry { return entry.WithContext(context.Background()) },
		},
		{
			doc:    "WithError",
			derive: func(entry *logrus.Entry) *logrus.Entry { return entry.WithError(errors.New("boom")) },
		},
		{
			doc:    "WithField",
			derive: func(entry *logrus.Entry) *logrus.Entry { return entry.WithField("foo", "bar") },
		},
		{
			doc:    "WithFields",
			derive: func(entry *logrus.Entry) *logrus.Entry { return entry.WithFields(logrus.Fields{"foo": "bar"}) },
		},
		{
			doc:    "WithTime",
			derive: func(entry *logrus.Entry) *logrus.Entry { return entry.WithTime(time.Now()) },
		},
	}

	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			got := tc.derive(entry)

			require.NotNil(t, got.Caller)
			assert.Equal(t, "example.function", got.Caller.Function)
			assert.Equal(t, "example.go", got.Caller.File)
			assert.Equal(t, 42, got.Caller.Line)
		})
	}
}

func TestEntryWithIncorrectField(t *testing.T) {
	var buf bytes.Buffer

	logger := logrus.New()
	logger.SetFormatter(&logrus.JSONFormatter{})
	logger.SetOutput(&buf)

	fn := func() {}
	eWithFunc := logger.WithFields(logrus.Fields{"func": fn})
	eWithFuncPtr := logger.WithFields(logrus.Fields{"funcPtr": &fn})

	assert.Equal(t, `skipping unsupported field "func"`, getErr(t, &buf, eWithFunc))
	assert.Equal(t, `skipping unsupported field "funcPtr"`, getErr(t, &buf, eWithFuncPtr))

	eWithFunc = eWithFunc.WithField("not_a_func", "it is a string")
	eWithFuncPtr = eWithFuncPtr.WithField("not_a_func", "it is a string")

	assert.Equal(t, `skipping unsupported field "func"`, getErr(t, &buf, eWithFunc))
	assert.Equal(t, `skipping unsupported field "funcPtr"`, getErr(t, &buf, eWithFuncPtr))

	eWithFunc = eWithFunc.WithTime(time.Now())
	eWithFuncPtr = eWithFuncPtr.WithTime(time.Now())

	assert.Equal(t, `skipping unsupported field "func"`, getErr(t, &buf, eWithFunc))
	assert.Equal(t, `skipping unsupported field "funcPtr"`, getErr(t, &buf, eWithFuncPtr))
}

// TestEntryMultipleIncorrectFields verifies that errors from unsupported
// field values accumulate when deriving entries.
func TestEntryMultipleIncorrectFields(t *testing.T) {
	var buf bytes.Buffer

	logger := logrus.New()
	logger.SetFormatter(&logrus.JSONFormatter{})
	logger.SetOutput(&buf)

	entry := logger.WithField("first", func() {})
	derived := entry.WithField("second", func() {})

	assert.Equal(t,
		`skipping unsupported field "first", skipping unsupported field "second"`,
		getErr(t, &buf, derived))

	// Deriving an entry must not modify the parent's error.
	assert.Equal(t,
		`skipping unsupported field "first"`,
		getErr(t, &buf, entry))
}

func getErr(t *testing.T, buf *bytes.Buffer, entry *logrus.Entry) string {
	t.Helper()

	buf.Reset()
	entry.Info("test")

	var data map[string]any
	require.NoError(t, json.Unmarshal(buf.Bytes(), &data))

	got, _ := data[logrus.FieldKeyLogrusError].(string)
	return got
}

func TestEntryLoggerMutationRace(t *testing.T) {
	tests := []struct {
		doc    string
		mutate func(*logrus.Logger)
	}{
		{doc: "AddHook", mutate: func(l *logrus.Logger) { l.AddHook(noopHook{}) }},
		{doc: "SetBufferPool", mutate: func(l *logrus.Logger) { l.SetBufferPool(nopBufferPool{}) }},
		{doc: "SetFormatter", mutate: func(l *logrus.Logger) { l.SetFormatter(&logrus.TextFormatter{}) }},
		{doc: "SetLevel", mutate: func(l *logrus.Logger) { l.SetLevel(logrus.InfoLevel) }},
		{doc: "SetOutput", mutate: func(l *logrus.Logger) { l.SetOutput(io.Discard) }},
		{doc: "SetReportCaller", mutate: func(l *logrus.Logger) { l.SetReportCaller(true) }},
		{doc: "ReplaceHooks_withHookPresent", mutate: func(l *logrus.Logger) {
			// Replace with a fresh map each time to maximize mutation.
			h := make(logrus.LevelHooks)
			for _, lvl := range logrus.AllLevels {
				h[lvl] = []logrus.Hook{noopHook{}}
			}
			l.ReplaceHooks(h)
		}},
	}

	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			runEntryLoggerRace(t, tc.mutate)
		})
	}
}

func runEntryLoggerRace(t *testing.T, mutate func(logger *logrus.Logger)) {
	t.Helper()

	logger := logrus.New()
	logger.SetOutput(io.Discard)
	entry := logrus.NewEntry(logger)

	const n = 100

	var wg sync.WaitGroup
	wg.Add(4)

	go func() {
		defer wg.Done()
		for range n {
			_, _ = entry.Bytes()
		}
	}()

	go func() {
		defer wg.Done()
		for range n {
			entry.Info("should not race")
		}
	}()

	go func() {
		defer wg.Done()
		for range n {
			mutate(logger)
		}
	}()

	go func() {
		defer wg.Done()
		for range n {
			entry.Info("should not race")
		}
	}()

	wg.Wait()
}

// reentrantValue is a type whose MarshalJSON method triggers another log call,
// which would deadlock if the logger mutex is held during formatting.
type reentrantValue struct {
	logger *logrus.Logger
}

func (r reentrantValue) MarshalJSON() ([]byte, error) {
	r.logger.Info("reentrant log from MarshalJSON")
	return []byte(`"reentrant"`), nil
}

// TestEntryReentrantLoggingDeadlock verifies that logging from within a field's
// MarshalJSON (or similar serialization callback) does not deadlock.
// This is a regression test for https://github.com/sirupsen/logrus/issues/1448.
func TestEntryReentrantLoggingDeadlock(t *testing.T) {
	var buf bytes.Buffer
	logger := logrus.New()
	logger.SetOutput(&buf)
	logger.SetFormatter(&logrus.JSONFormatter{})

	done := make(chan struct{})
	go func() {
		defer close(done)
		logger.WithFields(logrus.Fields{
			"key": reentrantValue{logger: logger},
		}).Info("outer log message")
	}()

	select {
	case <-done:
		// Success: the log call completed without deadlocking.
		output := buf.String()
		assert.Contains(t, output, "outer log message")
		assert.Contains(t, output, "reentrant log from MarshalJSON")
		assert.Contains(t, output, `"key":"reentrant"`)
	case <-time.After(5 * time.Second):
		t.Fatal("deadlock detected: reentrant logging from MarshalJSON blocked for 5 seconds")
	}
}

// TestEntryWithFieldsThenBranch verifies that an Entry with fields can be
// logged, used as the parent of a derived Entry, and reused without inheriting
// fields added to the derived Entry.
func TestEntryWithFieldsThenBranch(t *testing.T) {
	logger, hook := test.NewNullLogger()

	entry := logger.
		WithField("a", 1).
		WithField("b", 2)

	entry.Info("parent")

	require.Len(t, hook.Entries, 1)
	assert.Equal(t, logrus.Fields{
		"a": 1,
		"b": 2,
	}, hook.Entries[0].Data)

	child := entry.WithField("c", 3)
	child.Info("child")

	require.Len(t, hook.Entries, 2)
	assert.Equal(t, logrus.Fields{
		"a": 1,
		"b": 2,
		"c": 3,
	}, hook.Entries[1].Data)

	entry.Info("parent again")

	require.Len(t, hook.Entries, 3)
	assert.Equal(t, logrus.Fields{
		"a": 1,
		"b": 2,
	}, hook.Entries[2].Data)
}

// TestEntryDataIsMutable verifies that Entry.Data exposes materialized fields,
// can be modified directly, and remains isolated between derived entries.
func TestEntryDataIsMutable(t *testing.T) {
	logger, hook := test.NewNullLogger()

	// Fields added to an entry are exposed immediately through Data.
	parent := logger.WithFields(logrus.Fields{
		"foo": "bar",
		"one": 1,
	})

	assert.Equal(t, "bar", parent.Data["foo"])
	assert.Equal(t, 1, parent.Data["one"])

	// Derived entries inherit the parent's fields without sharing its Data map.
	child := parent.WithFields(logrus.Fields{
		"two": 2,
	})

	assert.Equal(t, "bar", child.Data["foo"])
	assert.Equal(t, 1, child.Data["one"])
	assert.Equal(t, 2, child.Data["two"])

	// Data is public and mutable. Changes to the child must not affect its
	// parent, and newly added fields must be preserved.
	child.Data["foo"] = "changed"
	child.Data["three"] = 3

	assert.Equal(t, "bar", parent.Data["foo"])
	assert.Equal(t, 1, parent.Data["one"])
	assert.NotContains(t, parent.Data, "three")

	// Logging must use the currently exposed Data and must not overwrite direct
	// mutations by re-materializing fields from internal state.
	parent.Info("parent")
	child.Info("child")

	require.Len(t, hook.Entries, 2)

	assert.Equal(t, logrus.Fields{
		"foo": "bar",
		"one": 1,
	}, hook.Entries[0].Data)

	assert.Equal(t, logrus.Fields{
		"foo":   "changed",
		"one":   1,
		"two":   2,
		"three": 3,
	}, hook.Entries[1].Data)
}

// TestEntrySerialization verifies that Bytes and String return the
// formatted entry and propagate formatting errors. Unlike Bytes,
// String discards partial output when formatting fails.
func TestEntrySerialization(t *testing.T) {
	logger := logrus.New()
	formatErr := errors.New("formatting failed")

	tests := []struct {
		doc        string
		formatter  logrus.Formatter
		wantBytes  string
		wantString string
		wantErr    error
	}{
		{
			doc: "success",
			formatter: &logrus.TextFormatter{
				DisableColors:    true,
				DisableTimestamp: true,
			},
			wantBytes:  "level=info msg=test key=value\n",
			wantString: "level=info msg=test key=value\n",
		},
		{
			doc:       "formatting error",
			formatter: partialErrorFormatter{err: formatErr},
			wantBytes: "partial",
			wantErr:   formatErr,
		},
	}

	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			logger.SetFormatter(tc.formatter)

			entry := &logrus.Entry{
				Logger:  logger,
				Level:   logrus.InfoLevel,
				Message: "test",
				Data:    logrus.Fields{"key": "value"},
			}

			t.Run("Bytes", func(t *testing.T) {
				got, err := entry.Bytes()
				require.ErrorIs(t, err, tc.wantErr)
				assert.Equal(t, tc.wantBytes, string(got))
			})

			t.Run("String", func(t *testing.T) {
				got, err := entry.String()
				require.ErrorIs(t, err, tc.wantErr)
				assert.Equal(t, tc.wantString, got)
			})
		})
	}
}

type errWriter struct{ err error }

func (w errWriter) Write([]byte) (int, error) { return 0, w.err }

// TestEntryWriteErrors verifies that formatting and writing failures
// do not prevent subsequent logging.
func TestEntryWriteErrors(t *testing.T) {
	t.Run("formatter error", func(t *testing.T) {
		var buf bytes.Buffer

		logger := logrus.New()
		logger.SetOutput(&buf)
		logger.SetFormatter(partialErrorFormatter{err: errors.New("formatting failed")})

		logger.Info("test")
		assert.Empty(t, buf.String())

		logger.SetFormatter(&logrus.TextFormatter{
			DisableColors:    true,
			DisableTimestamp: true,
		})

		logger.Info("recovered")
		assert.Equal(t, "level=info msg=recovered\n", buf.String())
	})

	t.Run("writer error", func(t *testing.T) {
		logger := logrus.New()
		logger.SetOutput(errWriter{err: io.ErrClosedPipe})
		logger.SetFormatter(&logrus.TextFormatter{
			DisableColors:    true,
			DisableTimestamp: true,
		})

		logger.Info("test")

		var buf bytes.Buffer
		logger.SetOutput(&buf)
		logger.Info("recovered")

		assert.Equal(t, "level=info msg=recovered\n", buf.String())
	})
}
