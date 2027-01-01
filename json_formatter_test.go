package logrus_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"runtime"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestJSONFormatterFieldMap verifies that built-in fields can be renamed without
// changing their values or retaining their original keys.
func TestJSONFormatterFieldMap(t *testing.T) {
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	entry := &logrus.Entry{
		Message: "oh hai",
		Level:   logrus.InfoLevel,
		Time:    ts,
	}

	tests := []struct {
		fieldMap logrus.FieldMap
		want     string
	}{
		{
			fieldMap: logrus.FieldMap{logrus.FieldKeyMsg: "message"},
			want:     entry.Message,
		},
		{
			fieldMap: logrus.FieldMap{logrus.FieldKeyLevel: "somelevel"},
			want:     entry.Level.String(),
		},
		{
			fieldMap: logrus.FieldMap{logrus.FieldKeyTime: "timeywimey"},
			want:     ts.Format(time.RFC3339),
		},
	}

	for _, tc := range tests {
		for key, name := range tc.fieldMap {
			t.Run(string(key), func(t *testing.T) {
				formatter := &logrus.JSONFormatter{
					FieldMap: tc.fieldMap,
				}

				b, err := formatter.Format(entry)
				require.NoError(t, err)

				var fields map[string]any
				require.NoError(t, json.Unmarshal(b, &fields))
				assert.Equal(t, tc.want, fields[name])
				assert.NotContains(t, fields, string(key))
			})
		}
	}
}

// TestJSONFormatterFieldClashes verifies that user fields conflicting with
// built-in fields are prefixed without losing their values.
func TestJSONFormatterFieldClashes(t *testing.T) {
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	tests := []struct {
		doc       string
		formatter logrus.JSONFormatter
		fields    logrus.Fields
		want      map[string]any
	}{
		{
			doc: "default keys",
			fields: logrus.Fields{
				"time":         "user time",
				"msg":          "user message",
				"level":        "user level",
				"logrus_error": "user error",
				"other":        "untouched",
			},
			want: map[string]any{
				"time":                ts.Format(time.RFC3339),
				"msg":                 "oh hai",
				"level":               "info",
				"fields.time":         "user time",
				"fields.msg":          "user message",
				"fields.level":        "user level",
				"fields.logrus_error": "user error",
				"other":               "untouched",
			},
		},
		{
			doc: "remapped keys",
			formatter: logrus.JSONFormatter{
				FieldMap: logrus.FieldMap{
					logrus.FieldKeyTime:        "@timestamp",
					logrus.FieldKeyMsg:         "@message",
					logrus.FieldKeyLevel:       "@level",
					logrus.FieldKeyLogrusError: "@error",
				},
			},
			fields: logrus.Fields{
				"@timestamp":   "user time",
				"@message":     "user message",
				"@level":       "user level",
				"@error":       "user error",
				"time":         "time",
				"msg":          "msg",
				"level":        "level",
				"logrus_error": "logrus_error",
			},
			want: map[string]any{
				"@timestamp":        ts.Format(time.RFC3339),
				"@message":          "oh hai",
				"@level":            "info",
				"fields.@timestamp": "user time",
				"fields.@message":   "user message",
				"fields.@level":     "user level",
				"fields.@error":     "user error",
				"time":              "time",
				"msg":               "msg",
				"level":             "level",
				"logrus_error":      "logrus_error",
			},
		},
		{
			doc: "timestamp disabled",
			formatter: logrus.JSONFormatter{
				DisableTimestamp: true,
			},
			fields: logrus.Fields{
				"time": "user time",
			},
			want: map[string]any{
				"msg":   "oh hai",
				"level": "info",
				"time":  "user time",
			},
		},
		{
			doc: "remapped timestamp disabled",
			formatter: logrus.JSONFormatter{
				DisableTimestamp: true,
				FieldMap: logrus.FieldMap{
					logrus.FieldKeyTime: "@timestamp",
				},
			},
			fields: logrus.Fields{
				"time":       "time",
				"@timestamp": "user time",
			},
			want: map[string]any{
				"msg":        "oh hai",
				"level":      "info",
				"time":       "time",
				"@timestamp": "user time",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			original := maps.Clone(tc.fields)
			b, err := tc.formatter.Format(&logrus.Entry{
				Data:    tc.fields,
				Message: "oh hai",
				Level:   logrus.InfoLevel,
				Time:    ts,
			})
			require.NoError(t, err)
			assert.Equal(t, original, tc.fields, "formatting must not modify user fields")

			var fields map[string]any
			require.NoError(t, json.Unmarshal(b, &fields))
			assert.Equal(t, tc.want, fields)
		})
	}
}

// TestJSONFormatterTimestamp verifies that timestamps are included by default
// and omitted when DisableTimestamp is set.
func TestJSONFormatterTimestamp(t *testing.T) {
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	for _, disable := range []bool{false, true} {
		t.Run(fmt.Sprintf("disabled=%t", disable), func(t *testing.T) {
			formatter := &logrus.JSONFormatter{
				DisableTimestamp: disable,
			}

			b, err := formatter.Format(&logrus.Entry{Time: ts})
			require.NoError(t, err)

			var fields map[string]any
			require.NoError(t, json.Unmarshal(b, &fields))

			if disable {
				assert.NotContains(t, fields, logrus.FieldKeyTime)
			} else {
				assert.Equal(t, ts.Format(time.RFC3339), fields[logrus.FieldKeyTime])
			}
		})
	}
}

// TestJSONFormatterCallerFieldClashes verifies that user fields conflicting with
// caller fields are prefixed when caller information is available, even
// if [JSONFormatter.CallerPrettyfier] suppresses the built-in fields.
// Without caller information, user fields retain their original keys.
func TestJSONFormatterCallerFieldClashes(t *testing.T) {
	caller := &runtime.Frame{
		Function: "pkg.Fn",
		File:     "f.go",
		Line:     10,
	}

	tests := []struct {
		doc       string
		caller    *runtime.Frame
		formatter logrus.JSONFormatter
		fields    logrus.Fields
		want      map[string]any
	}{
		{
			doc: "without caller",
			fields: logrus.Fields{
				"func": "userfunc",
				"file": "userfile",
			},
			want: map[string]any{
				"msg":   "oh hai",
				"level": "info",
				"func":  "userfunc",
				"file":  "userfile",
			},
		},
		{
			doc:    "with caller",
			caller: caller,
			fields: logrus.Fields{
				"func": "userfunc",
				"file": "userfile",
			},
			want: map[string]any{
				"msg":         "oh hai",
				"level":       "info",
				"func":        "pkg.Fn",
				"file":        "f.go:10",
				"fields.func": "userfunc",
				"fields.file": "userfile",
			},
		},
		{
			// Suppressing caller fields through CallerPrettyfier must not
			// cause conflicting user fields to reappear under reserved keys.
			//
			// prefixFieldClashes moves a clashing "func"/"file" field to "fields.func"/
			// "fields.file" so that the caller keys reported by the formatter are not
			// shadowed. When the caller keys are not emitted (here because CallerPrettyfier
			// returned empty strings, which the field is documented to treat as "remove the
			// key"), the original user keys must be gone too, rather than resurfacing at the
			// top level.
			//
			// Regression test for https://github.com/sirupsen/logrus/pull/1593.
			doc:    "caller suppressed",
			caller: caller,
			formatter: logrus.JSONFormatter{
				CallerPrettyfier: func(*runtime.Frame) (string, string) {
					return "", ""
				},
			},
			fields: logrus.Fields{
				"func": "userfunc",
				"file": "userfile",
			},
			want: map[string]any{
				"msg":         "oh hai",
				"level":       "info",
				"fields.func": "userfunc",
				"fields.file": "userfile",
			},
		},
		{
			doc:    "remapped caller keys",
			caller: caller,
			formatter: logrus.JSONFormatter{
				FieldMap: logrus.FieldMap{
					logrus.FieldKeyFunc: "@func",
					logrus.FieldKeyFile: "@file",
				},
			},
			fields: logrus.Fields{
				"func":  "userfunc",
				"file":  "userfile",
				"@func": "remapped userfunc",
				"@file": "remapped userfile",
			},
			want: map[string]any{
				"msg":          "oh hai",
				"level":        "info",
				"@func":        "pkg.Fn",
				"@file":        "f.go:10",
				"func":         "userfunc",
				"file":         "userfile",
				"fields.@func": "remapped userfunc",
				"fields.@file": "remapped userfile",
			},
		},
		{
			doc: "prefixed keys",
			formatter: logrus.JSONFormatter{
				DisableTimestamp: true,
			},
			fields: logrus.Fields{
				"level":        "user level",
				"fields.level": "existing level",
			},
			want: map[string]any{
				"msg":                 "oh hai",
				"level":               "info",
				"fields.level":        "existing level",
				"fields.fields.level": "user level",
			},
		},
		{
			doc: "nested prefixed keys",
			formatter: logrus.JSONFormatter{
				DisableTimestamp: true,
				FieldMap: logrus.FieldMap{
					logrus.FieldKeyLevel: "@level",
				},
			},
			fields: logrus.Fields{
				"@level":               "user level",
				"fields.@level":        "existing level",
				"fields.fields.@level": "nested level",
			},
			want: map[string]any{
				"msg":                         "oh hai",
				"@level":                      "info",
				"fields.@level":               "existing level",
				"fields.fields.@level":        "nested level",
				"fields.fields.fields.@level": "user level",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			tc.formatter.DisableTimestamp = true

			original := maps.Clone(tc.fields)
			b, err := tc.formatter.Format(&logrus.Entry{
				Message: "oh hai",
				Level:   logrus.InfoLevel,
				Caller:  tc.caller,
				Data:    tc.fields,
			})
			require.NoError(t, err)
			assert.Equal(t, original, tc.fields, "formatting must not modify user fields")

			var fields map[string]any
			require.NoError(t, json.Unmarshal(b, &fields))
			assert.Equal(t, tc.want, fields)
		})
	}
}

// TestJSONFormatterFieldValueError verifies that errors from unsupported
// field values are reported without losing valid fields, even when the
// unsupported value is subsequently replaced.
func TestJSONFormatterFieldValueError(t *testing.T) {
	tests := []struct {
		doc     string
		entry   func(*logrus.Logger) *logrus.Entry
		want    map[string]any
		wantErr bool
	}{
		{
			doc: "good value",
			entry: func(l *logrus.Logger) *logrus.Entry {
				return l.WithField("ok", "ok")
			},
			want: map[string]any{"ok": "ok"},
		},
		{
			// If we dropped an unsupported field, the FieldKeyLogrusError should
			// contain a message that we did.
			doc: "bad and good value",
			entry: func(l *logrus.Logger) *logrus.Entry {
				return l.WithField("func", func() {}).WithField("ok", "ok")
			},
			want:    map[string]any{"ok": "ok"},
			wantErr: true,
		},
		{
			// This is testing the current behavior; error is preserved, even if an
			// unsupported value was dropped and replaced with a supported value for
			// the same field.
			doc: "replace bad value",
			entry: func(l *logrus.Logger) *logrus.Entry {
				return l.WithField("func", func() {}).
					WithField("ok", "ok").
					WithField("func", "not-a-func")
			},
			want: map[string]any{
				"ok":   "ok",
				"func": "not-a-func",
			},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			formatter := &logrus.JSONFormatter{DisableTimestamp: true}
			entry := tc.entry(logrus.New())
			entry.Level = logrus.InfoLevel
			entry.Message = "test"

			b, err := formatter.Format(entry)
			require.NoError(t, err)

			var fields map[string]any
			require.NoError(t, json.Unmarshal(b, &fields))

			if tc.wantErr {
				assert.Contains(t, fields, logrus.FieldKeyLogrusError)
				assert.NotEmpty(t, fields[logrus.FieldKeyLogrusError])
				delete(fields, logrus.FieldKeyLogrusError)
			}

			tc.want["level"] = "info"
			tc.want["msg"] = "test"
			assert.Equal(t, tc.want, fields)
		})
	}
}

type jsonPanicError string

func (e jsonPanicError) Error() string { panic(string(e)) }

type jsonNilError struct{}

func (*jsonNilError) Error() string { panic("boom") }

type jsonNilValueError struct{}

func (jsonNilValueError) Error() string { return "" }

// TestJSONFormatterError verifies that errors are serialized as strings
// regardless of the field name, and that panicking Error methods are
// recovered.
//
// regression test for https://github.com/sirupsen/logrus/issues/137
// regression test for https://github.com/sirupsen/logrus/issues/1304
func TestJSONFormatterError(t *testing.T) {
	var (
		nilErr      *jsonNilError
		nilValueErr *jsonNilValueError
	)

	tests := []struct {
		doc      string
		key      string
		value    error
		want     any
		skipTiny bool
	}{
		{
			doc:   "error field",
			key:   "error",
			value: errors.New("wild walrus"),
			want:  "wild walrus",
		},
		{
			doc:   "arbitrary field",
			key:   "omg",
			value: errors.New("wild walrus"),
			want:  "wild walrus",
		},
		{
			doc:   "panicking error",
			key:   "test",
			value: jsonPanicError("boom"),
			want:  "%!v(PANIC=Error method: boom)",
		},
		{
			doc:   "nil pointer-receiver error",
			key:   "test",
			value: nilErr,
			want:  nil,
		},
		{
			doc:      "nil value-receiver error",
			key:      "test",
			value:    nilValueErr,
			want:     nil,
			skipTiny: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			if tc.skipTiny && runtime.Compiler == "tinygo" {
				t.Skip("TinyGo does not panic when invoking a value-receiver method through a nil pointer")
			}
			formatter := &logrus.JSONFormatter{}
			b, err := formatter.Format(&logrus.Entry{
				Data: logrus.Fields{tc.key: tc.value},
			})
			require.NoError(t, err)

			var fields map[string]any
			require.NoError(t, json.Unmarshal(b, &fields))

			require.Contains(t, fields, tc.key)
			assert.Equal(t, tc.want, fields[tc.key])
		})
	}
}

// TestJSONFormatterDataKey verifies that user fields are nested under
// DataKey without conflicting with built-in fields.
func TestJSONFormatterDataKey(t *testing.T) {
	formatter := &logrus.JSONFormatter{
		DisableTimestamp: true,
		DataKey:          "args",
	}

	b, err := formatter.Format(&logrus.Entry{
		Level:   logrus.InfoLevel,
		Message: "test",
		Data: logrus.Fields{
			"level": "level",
			"test":  "test",
		},
	})
	require.NoError(t, err)

	var fields map[string]any
	require.NoError(t, json.Unmarshal(b, &fields))
	assert.Equal(t, map[string]any{
		"level": "info",
		"msg":   "test",
		"args": map[string]any{
			"level": "level",
			"test":  "test",
		},
	}, fields)
}

// TestJSONFormatterOutput verifies JSON output formatting, including
// indentation, HTML escaping, and the trailing newline.
func TestJSONFormatterOutput(t *testing.T) {
	tests := []struct {
		doc       string
		formatter logrus.JSONFormatter
		want      string
	}{
		{
			doc:  "default",
			want: `{"level":"info","msg":"\u0026 \u003c \u003e"}` + "\n",
		},
		{
			doc:       "disable HTML escaping",
			formatter: logrus.JSONFormatter{DisableHTMLEscape: true},
			want:      `{"level":"info","msg":"& < >"}` + "\n",
		},
		{
			doc:       "pretty print",
			formatter: logrus.JSONFormatter{PrettyPrint: true},
			want: `{
  "level": "info",
  "msg": "\u0026 \u003c \u003e"
}` + "\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			tc.formatter.DisableTimestamp = true

			b, err := tc.formatter.Format(&logrus.Entry{
				Level:   logrus.InfoLevel,
				Message: "& < >",
			})
			require.NoError(t, err)
			assert.True(t, bytes.HasSuffix(b, []byte("\n")), "JSON log entry must end with a newline")
			assert.Equal(t, tc.want, string(b))
		})
	}
}

// TestJSONFormatterEncodeError verifies that JSON encoding errors
// are returned to the caller.
func TestJSONFormatterEncodeError(t *testing.T) {
	formatter := &logrus.JSONFormatter{}

	b, err := formatter.Format(&logrus.Entry{
		Data: logrus.Fields{"value": math.NaN()},
	})

	var target *json.UnsupportedValueError
	require.ErrorAs(t, err, &target)
	assert.Nil(t, b)
}
