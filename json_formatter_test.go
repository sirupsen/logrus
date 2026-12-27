package logrus_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func formatJSONEntry(t *testing.T, formatter *logrus.JSONFormatter, fields logrus.Fields) map[string]any {
	t.Helper()

	var buf bytes.Buffer

	logger := logrus.New()
	logger.SetOutput(&buf)
	logger.SetFormatter(formatter)

	logger.WithFields(fields).Info("")

	entry := make(map[string]any)
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatal("Unable to unmarshal formatted entry: ", err)
	}
	return entry
}

func TestErrorNotLost(t *testing.T) {
	entry := formatJSONEntry(t, &logrus.JSONFormatter{}, logrus.Fields{
		"error": errors.New("wild walrus"),
	})

	if entry["error"] != "wild walrus" {
		t.Fatal("Error field not set")
	}
}

func TestErrorNotLostOnFieldNotNamedError(t *testing.T) {
	entry := formatJSONEntry(t, &logrus.JSONFormatter{}, logrus.Fields{
		"omg": errors.New("wild walrus"),
	})

	if entry["omg"] != "wild walrus" {
		t.Fatal("Error field not set")
	}
}

func TestFieldsInNestedDictionary(t *testing.T) {
	var buf bytes.Buffer

	logger := logrus.New()
	logger.SetOutput(&buf)
	logger.SetFormatter(&logrus.JSONFormatter{
		DataKey: "args",
	})

	logEntry := logger.WithFields(logrus.Fields{
		"level": "level",
		"test":  "test",
	})
	logEntry.Info("test")

	b := buf.Bytes()
	entry := make(map[string]any)
	err := json.Unmarshal(b, &entry)
	if err != nil {
		t.Fatal("Unable to unmarshal formatted entry: ", err)
	}

	args := entry["args"].(map[string]any)

	for _, field := range []string{"test", "level"} {
		if value, present := args[field]; !present || value != field {
			t.Errorf("Expected field %v to be present under 'args'; untouched", field)
		}
	}

	for _, field := range []string{"test", "fields.level"} {
		if _, present := entry[field]; present {
			t.Errorf("Expected field %v not to be present at top level", field)
		}
	}

	// with nested object, "level" shouldn't clash
	if entry["level"] != "info" {
		t.Errorf("Expected 'level' field to contain 'info'")
	}
}

func TestJSONEntryFieldValueError(t *testing.T) {
	t.Run("good value", func(t *testing.T) {
		var buf bytes.Buffer
		l := logrus.New()
		l.SetOutput(&buf)
		l.SetFormatter(&logrus.JSONFormatter{DisableTimestamp: true})

		l.WithField("ok", "ok").Info("test")

		var data map[string]any
		err := json.Unmarshal(buf.Bytes(), &data)
		if err != nil {
			t.Fatal("Unable to unmarshal formatted entry: ", err)
		}

		if _, ok := data[logrus.FieldKeyLogrusError]; ok {
			t.Errorf(`Unexpected "logrus_error" field in log entry: %v`, data)
		}
		if v, ok := data["ok"]; !ok || v != "ok" {
			t.Errorf(`Expected log entry to contain "ok"="ok": %v`, data)
		}
	})

	// If we dropped an unsupported field, the FieldKeyLogrusError should
	// contain a message that we did.
	t.Run("bad and good value", func(t *testing.T) {
		var buf bytes.Buffer
		l := logrus.New()
		l.SetOutput(&buf)
		l.SetFormatter(&logrus.JSONFormatter{DisableTimestamp: true})

		l.WithField("func", func() {}).WithField("ok", "ok").Info("test")

		var data map[string]any
		if err := json.Unmarshal(buf.Bytes(), &data); err != nil {
			t.Fatal("Unable to unmarshal formatted entry: ", err)
		}

		if v, ok := data[logrus.FieldKeyLogrusError]; !ok || v == "" {
			t.Errorf(`Expected log entry to contain a "logrus_error" field: %v`, data)
		}
		if _, ok := data["func"]; ok {
			t.Errorf(`Expected "func" field to be removed from log entry: %v`, data)
		}
		if v, ok := data["ok"]; !ok || v != "ok" {
			t.Errorf(`Expected log entry to contain "ok=ok": %v`, data)
		}
	})

	// This is testing the current behavior; error is preserved, even if an
	// unsupported value was dropped and replaced with a supported value for
	// the same field.
	t.Run("replace bad value", func(t *testing.T) {
		var buf bytes.Buffer
		l := logrus.New()
		l.SetOutput(&buf)
		l.SetFormatter(&logrus.JSONFormatter{DisableTimestamp: true})

		l.WithField("func", func() {}).WithField("ok", "ok").WithField("func", "not-a-func").Info("test")

		var data map[string]any
		if err := json.Unmarshal(buf.Bytes(), &data); err != nil {
			t.Fatal("Unable to unmarshal formatted entry: ", err)
		}

		if v, ok := data[logrus.FieldKeyLogrusError]; !ok || v == "" {
			t.Errorf(`Expected log entry to contain a "logrus_error" field: %v`, data)
		}
		if v, ok := data["func"]; !ok || v != "not-a-func" {
			t.Errorf(`Expected log entry to contain "func=not-a-func": %v`, data)
		}
		if v, ok := data["ok"]; !ok || v != "ok" {
			t.Errorf(`Expected log entry to contain "ok=ok": %v`, data)
		}
	})
}

func TestJSONEntryEndsWithNewline(t *testing.T) {
	var buf bytes.Buffer

	logger := logrus.New()
	logger.SetOutput(&buf)
	logger.SetFormatter(&logrus.JSONFormatter{})

	logger.WithField("level", "something").Info("")

	b := buf.Bytes()
	if b[len(b)-1] != '\n' {
		t.Fatal("Expected JSON log entry to end with a newline")
	}
}

// TestJSONFieldMap verifies that built-in fields can be renamed without
// changing their values or retaining their original keys.
func TestJSONFieldMap(t *testing.T) {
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

// TestJSONFieldClashes verifies that user fields conflicting with
// built-in fields are prefixed without losing their values.
func TestJSONFieldClashes(t *testing.T) {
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
	}

	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			b, err := tc.formatter.Format(&logrus.Entry{
				Data:    tc.fields,
				Message: "oh hai",
				Level:   logrus.InfoLevel,
				Time:    ts,
			})
			require.NoError(t, err)

			var fields map[string]any
			require.NoError(t, json.Unmarshal(b, &fields))
			assert.Equal(t, tc.want, fields)
		})
	}
}

// TestJSONCallerFieldClashes verifies that user fields conflicting with
// caller fields are prefixed when caller information is available, even
// if [JSONFormatter.CallerPrettyfier] suppresses the built-in fields.
// Without caller information, user fields retain their original keys.
func TestJSONCallerFieldClashes(t *testing.T) {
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
	}

	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			tc.formatter.DisableTimestamp = true

			b, err := tc.formatter.Format(&logrus.Entry{
				Message: "oh hai",
				Level:   logrus.InfoLevel,
				Caller:  tc.caller,
				Data:    tc.fields,
			})
			require.NoError(t, err)

			var fields map[string]any
			require.NoError(t, json.Unmarshal(b, &fields))
			assert.Equal(t, tc.want, fields)
		})
	}
}

// TestJSONTimestamp verifies that timestamps are included by default
// and omitted when DisableTimestamp is set.
func TestJSONTimestamp(t *testing.T) {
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

// TestJSONHTMLEscape verifies that HTML characters are escaped by default
// and preserved when DisableHTMLEscape is set.
func TestJSONHTMLEscape(t *testing.T) {
	tests := []struct {
		doc     string
		disable bool
		want    string
	}{
		{
			doc:  "enabled",
			want: `\u0026 \u003c \u003e`,
		},
		{
			doc:     "disabled",
			disable: true,
			want:    "& < >",
		},
	}

	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			formatter := &logrus.JSONFormatter{
				DisableHTMLEscape: tc.disable,
			}

			b, err := formatter.Format(&logrus.Entry{Message: "& < >"})
			require.NoError(t, err)
			assert.Contains(t, string(b), tc.want)
		})
	}
}

// prefixFieldClashes moves a clashing "func"/"file" field to "fields.func"/
// "fields.file" so that the caller keys reported by the formatter are not
// shadowed. When the caller keys are not emitted (here because
// CallerPrettyfier returned empty strings, which the field is documented to
// treat as "remove the key"), the original user keys must be gone too, rather
// than resurfacing at the top level.
func TestJSONFormatterCallerFieldClash(t *testing.T) {
	formatter := &logrus.JSONFormatter{
		DisableTimestamp: true,
		CallerPrettyfier: func(*runtime.Frame) (string, string) { return "", "" },
	}

	entry := &logrus.Entry{
		Logger:  logrus.New(),
		Message: "hello",
		Level:   logrus.InfoLevel,
		Caller:  &runtime.Frame{Function: "pkg.Fn", File: "f.go", Line: 10},
		Data:    logrus.Fields{"func": "userfunc", "file": "userfile"},
	}

	b, err := formatter.Format(entry)
	if err != nil {
		t.Fatal("Unable to format entry: ", err)
	}

	var data map[string]any
	if err := json.Unmarshal(b, &data); err != nil {
		t.Fatal("Unable to unmarshal formatted entry: ", err)
	}

	for _, key := range []string{"func", "file"} {
		if _, ok := data[key]; ok {
			t.Errorf(`Expected %q key to be removed from log entry: %v`, key, data)
		}
	}
	if v := data["fields.func"]; v != "userfunc" {
		t.Errorf(`Expected "fields.func"="userfunc": %v`, data)
	}
	if v := data["fields.file"]; v != "userfile" {
		t.Errorf(`Expected "fields.file"="userfile": %v`, data)
	}
}

type jsonPanicError string

func (e jsonPanicError) Error() string { panic(string(e)) }

type jsonNilError struct{}

func (*jsonNilError) Error() string { panic("boom") }

type jsonNilValueError struct{}

func (jsonNilValueError) Error() string { return "" }

// TestJSONFormatterPanickingError verifies a panicking Error method doesn't take
// down the logging call, matching TextFormatter.
//
// regression test for https://github.com/sirupsen/logrus/issues/1304
func TestJSONFormatterPanickingError(t *testing.T) {
	var (
		nilErr      *jsonNilError
		nilValueErr *jsonNilValueError
	)

	tests := []struct {
		doc   string
		value error
		want  any

		skipTiny bool
	}{
		{
			doc:   "error",
			value: jsonPanicError("boom"),
			want:  "%!v(PANIC=Error method: boom)",
		},
		{
			doc:   "nil pointer-receiver error",
			value: nilErr,
			want:  nil,
		},
		{
			doc:      "nil value-receiver error",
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
			entry := formatJSONEntry(t, &logrus.JSONFormatter{}, logrus.Fields{"test": tc.value})
			got, ok := entry["test"]
			if !ok {
				t.Fatal("test field not set")
			}
			if got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestJSONDisableTimestampPreservesUserTimeField(t *testing.T) {
	entry := formatJSONEntry(t, &logrus.JSONFormatter{DisableTimestamp: true}, logrus.Fields{
		"time": "from application",
	})

	if entry["time"] != "from application" {
		t.Errorf("Expected 'time' field to be 'from application', got %v", entry["time"])
	}
	if _, ok := entry["fields.time"]; ok {
		t.Errorf("Unexpected 'fields.time' present: %v", entry["fields.time"])
	}
}

func TestJSONDisableTimestampWithCustomFieldMap(t *testing.T) {
	entry := formatJSONEntry(t, &logrus.JSONFormatter{
		DisableTimestamp: true,
		FieldMap: logrus.FieldMap{
			logrus.FieldKeyTime: "@timestamp",
		},
	}, logrus.Fields{
		"@timestamp": "from application",
		"time":       "normal time field",
	})

	if entry["@timestamp"] != "from application" {
		t.Errorf("Expected '@timestamp' field to be 'from application', got %v", entry["@timestamp"])
	}
	if entry["time"] != "normal time field" {
		t.Errorf("Expected 'time' field to be 'normal time field', got %v", entry["time"])
	}
	if _, ok := entry["fields.@timestamp"]; ok {
		t.Errorf("Unexpected 'fields.@timestamp' present: %v", entry["fields.@timestamp"])
	}
}

func TestJSONEnableTimestampRenamesUserTimeField(t *testing.T) {
	entry := formatJSONEntry(t, &logrus.JSONFormatter{}, logrus.Fields{
		"time": "from application",
	})

	if entry["fields.time"] != "from application" {
		t.Errorf("Expected 'fields.time' field to be 'from application', got %v", entry["fields.time"])
	}
	if entry["time"] == "from application" {
		t.Errorf("Expected 'time' field to be automatic timestamp, got %v", entry["time"])
	}
}
