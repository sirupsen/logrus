package logrus

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTextFormatterFieldMap verifies that built-in fields can be renamed
// without changing their values or retaining their original keys.
func TestTextFormatterFieldMap(t *testing.T) {
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	entry := &Entry{
		Message: "oh hai",
		Level:   InfoLevel,
		Time:    ts,
	}

	tests := []struct {
		doc      string
		fieldMap FieldMap
		want     string
	}{
		{
			doc:      "message",
			fieldMap: FieldMap{FieldKeyMsg: "message"},
			want:     `time="2026-01-02T03:04:05Z" level=info message="oh hai"`,
		},
		{
			doc:      "level",
			fieldMap: FieldMap{FieldKeyLevel: "somelevel"},
			want:     `time="2026-01-02T03:04:05Z" somelevel=info msg="oh hai"`,
		},
		{
			doc:      "timestamp",
			fieldMap: FieldMap{FieldKeyTime: "timeywimey"},
			want:     `timeywimey="2026-01-02T03:04:05Z" level=info msg="oh hai"`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			f := &TextFormatter{
				DisableColors: true,
				FieldMap:      tc.fieldMap,
			}

			b, err := f.Format(entry)
			require.NoError(t, err)
			assert.Equal(t, tc.want+"\n", string(b))
		})
	}
}

// TestTextFormatterFieldClashes verifies that user fields conflicting with
// built-in fields are prefixed without losing their values.
func TestTextFormatterFieldClashes(t *testing.T) {
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	tests := []struct {
		doc              string
		fieldMap         FieldMap
		disableTimestamp bool
		fields           Fields
		wantPlain        string
		wantColored      string
	}{
		{
			doc: "default keys",
			fields: Fields{
				"time":         "user time",
				"msg":          "user message",
				"level":        "user level",
				"logrus_error": "user error",
				"other":        "untouched",
			},
			wantPlain: `time="2026-01-02T03:04:05Z" level=info msg="oh hai"` +
				` fields.level="user level"` +
				` fields.logrus_error="user error"` +
				` fields.msg="user message"` +
				` fields.time="user time"` +
				` other=untouched`,
			wantColored: "\x1b[36mINFO\x1b[0m[2026-01-02T03:04:05Z]" +
				fmt.Sprintf(" %-44s ", "oh hai") +
				" \x1b[36mfields.level\x1b[0m=\"user level\"" +
				" \x1b[36mfields.logrus_error\x1b[0m=\"user error\"" +
				" \x1b[36mfields.msg\x1b[0m=\"user message\"" +
				" \x1b[36mfields.time\x1b[0m=\"user time\"" +
				" \x1b[36mother\x1b[0m=untouched",
		},
		{
			doc: "remapped keys",
			fieldMap: FieldMap{
				FieldKeyTime:        "@timestamp",
				FieldKeyMsg:         "@message",
				FieldKeyLevel:       "@level",
				FieldKeyLogrusError: "@error",
			},
			fields: Fields{
				"@timestamp":   "user time",
				"@message":     "user message",
				"@level":       "user level",
				"@error":       "user error",
				"time":         "time",
				"msg":          "msg",
				"level":        "level",
				"logrus_error": "logrus_error",
			},
			wantPlain: `@timestamp="2026-01-02T03:04:05Z" @level=info @message="oh hai"` +
				` fields.@error="user error"` +
				` fields.@level="user level"` +
				` fields.@message="user message"` +
				` fields.@timestamp="user time"` +
				` level=level logrus_error=logrus_error msg=msg time=time`,
			wantColored: "\x1b[36mINFO\x1b[0m[2026-01-02T03:04:05Z]" +
				fmt.Sprintf(" %-44s ", "oh hai") +
				" \x1b[36mfields.@error\x1b[0m=\"user error\"" +
				" \x1b[36mfields.@level\x1b[0m=\"user level\"" +
				" \x1b[36mfields.@message\x1b[0m=\"user message\"" +
				" \x1b[36mfields.@timestamp\x1b[0m=\"user time\"" +
				" \x1b[36mlevel\x1b[0m=level" +
				" \x1b[36mlogrus_error\x1b[0m=logrus_error" +
				" \x1b[36mmsg\x1b[0m=msg" +
				" \x1b[36mtime\x1b[0m=time",
		},
		{
			doc:              "timestamp disabled",
			disableTimestamp: true,
			fields: Fields{
				"time": "user time",
			},
			wantPlain: `level=info msg="oh hai" time="user time"`,
			wantColored: "\x1b[36mINFO\x1b[0m" +
				fmt.Sprintf(" %-44s ", "oh hai") +
				" \x1b[36mtime\x1b[0m=\"user time\"",
		},
		{
			doc:              "remapped timestamp disabled",
			disableTimestamp: true,
			fieldMap: FieldMap{
				FieldKeyTime: "@timestamp",
			},
			fields: Fields{
				"time":       "time",
				"@timestamp": "user time",
			},
			wantPlain: `level=info msg="oh hai" @timestamp="user time" time=time`,
			wantColored: "\x1b[36mINFO\x1b[0m" +
				fmt.Sprintf(" %-44s ", "oh hai") +
				" \x1b[36m@timestamp\x1b[0m=\"user time\"" +
				" \x1b[36mtime\x1b[0m=time",
		},
	}

	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			for _, colored := range []bool{false, true} {
				t.Run(fmt.Sprintf("colored=%t", colored), func(t *testing.T) {
					f := &TextFormatter{
						ForceColors:      colored,
						DisableColors:    !colored,
						DisableTimestamp: tc.disableTimestamp,
						FullTimestamp:    true,
						FieldMap:         tc.fieldMap,
					}

					original := maps.Clone(tc.fields)
					b, err := f.Format(&Entry{
						Data:    tc.fields,
						Message: "oh hai",
						Level:   InfoLevel,
						Time:    ts,
					})
					require.NoError(t, err)
					assert.Equal(t, original, tc.fields, "formatting must not modify user fields")

					want := tc.wantPlain
					if colored {
						want = tc.wantColored
					}
					assert.Equal(t, want+"\n", string(b))
				})
			}
		})
	}
}

// TestTextFormatterTimestamp verifies timestamp formatting and suppression
// in both plain and colored output.
func TestTextFormatterTimestamp(t *testing.T) {
	ts := time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.UTC)

	tests := []struct {
		doc     string
		format  string
		disable bool
		want    string
	}{
		{
			doc:  "default",
			want: "2026-01-02T03:04:05Z",
		},
		{
			doc:    "nanoseconds",
			format: time.RFC3339Nano,
			want:   "2026-01-02T03:04:05.123456789Z",
		},
		{
			doc:    "custom",
			format: time.ANSIC,
			want:   "Fri Jan  2 03:04:05 2026",
		},
		{
			doc:     "disabled",
			disable: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			for _, colored := range []bool{false, true} {
				t.Run(fmt.Sprintf("colored=%t", colored), func(t *testing.T) {
					f := &TextFormatter{
						ForceColors:      colored,
						DisableColors:    !colored,
						DisableTimestamp: tc.disable,
						FullTimestamp:    true,
						TimestampFormat:  tc.format,
					}

					b, err := f.Format(&Entry{
						Level:   InfoLevel,
						Time:    ts,
						Message: "test",
					})
					require.NoError(t, err)

					if colored {
						want := "\x1b[36mINFO\x1b[0m"
						if !tc.disable {
							want += "[" + tc.want + "]"
						}
						want += fmt.Sprintf(" %-44s ", "test")
						assert.Equal(t, want+"\n", string(b))
					} else {
						want := "level=info msg=test"
						if !tc.disable {
							want = "time=" + strconv.Quote(tc.want) + " " + want
						}
						assert.Equal(t, want+"\n", string(b))
					}
				})
			}
		})
	}

	t.Run("relative", func(t *testing.T) {
		f := &TextFormatter{ForceColors: true}

		for _, tc := range []struct {
			elapsed time.Duration
			want    string
		}{
			{elapsed: 0, want: "0000"},
			{elapsed: 42 * time.Second, want: "0042"},
			{elapsed: 9999 * time.Second, want: "9999"},
			{elapsed: 10000 * time.Second, want: "10000"},
			{elapsed: -42 * time.Second, want: "-042"},
			{elapsed: -999 * time.Second, want: "-999"},
			{elapsed: -1000 * time.Second, want: "-1000"},
		} {
			t.Run(tc.elapsed.String(), func(t *testing.T) {
				b, err := f.Format(&Entry{
					Level:   InfoLevel,
					Time:    baseTimestamp.Add(tc.elapsed),
					Message: "test",
				})
				require.NoError(t, err)
				assert.Equal(t, "\x1b[36mINFO\x1b[0m["+tc.want+"]"+
					fmt.Sprintf(" %-44s \n", "test"), string(b))
			})
		}
	})
}

// TestTextFormatterCaller verifies caller formatting in plain and colored
// output, including customization and suppression by CallerPrettyfier.
func TestTextFormatterCaller(t *testing.T) {
	caller := &runtime.Frame{
		Function: "pkg.Fn",
		File:     "f.go",
		Line:     10,
	}

	tests := []struct {
		doc         string
		caller      *runtime.Frame
		prettyfier  func(*runtime.Frame) (string, string)
		wantPlain   string
		wantColored string
	}{
		{
			doc: "no caller",
		},
		{
			doc:         "default",
			caller:      caller,
			wantPlain:   ` func=pkg.Fn file="f.go:10"`,
			wantColored: "f.go:10 pkg.Fn()",
		},
		{
			doc:         "no function",
			caller:      &runtime.Frame{File: "f.go", Line: 10},
			wantPlain:   ` file="f.go:10"`,
			wantColored: "f.go:10",
		},
		{
			doc:    "custom",
			caller: caller,
			prettyfier: func(*runtime.Frame) (string, string) {
				return "customFunc", "customFile"
			},
			wantPlain:   " func=customFunc file=customFile",
			wantColored: "customFile customFunc",
		},
		{
			doc:    "suppress function",
			caller: caller,
			prettyfier: func(*runtime.Frame) (string, string) {
				return "", "customFile"
			},
			wantPlain:   " file=customFile",
			wantColored: "customFile",
		},
		{
			doc:    "suppress file",
			caller: caller,
			prettyfier: func(*runtime.Frame) (string, string) {
				return "customFunc", ""
			},
			wantPlain:   " func=customFunc",
			wantColored: "customFunc",
		},
		{
			doc:    "suppress both",
			caller: caller,
			prettyfier: func(*runtime.Frame) (string, string) {
				return "", ""
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			for _, colored := range []bool{false, true} {
				t.Run(fmt.Sprintf("colored=%t", colored), func(t *testing.T) {
					f := &TextFormatter{
						ForceColors:      colored,
						DisableColors:    !colored,
						DisableTimestamp: true,
						CallerPrettyfier: tc.prettyfier,
					}

					b, err := f.Format(&Entry{
						Level:   InfoLevel,
						Message: "test",
						Caller:  tc.caller,
					})
					require.NoError(t, err)

					if colored {
						want := "\x1b[36mINFO\x1b[0m" + tc.wantColored +
							fmt.Sprintf(" %-44s \n", "test")
						assert.Equal(t, want, string(b))
					} else {
						assert.Equal(t, "level=info msg=test"+tc.wantPlain+"\n", string(b))
					}
				})
			}
		})
	}
}

// TestTextFormatterCallerFieldClashes verifies that user fields conflicting with
// caller fields are prefixed when caller information is available, even
// if [TextFormatter.CallerPrettyfier] suppresses the built-in fields.
// Without caller information, user fields retain their original keys.
func TestTextFormatterCallerFieldClashes(t *testing.T) {
	caller := &runtime.Frame{
		Function: "pkg.Fn",
		File:     "f.go",
		Line:     10,
	}

	tests := []struct {
		doc         string
		caller      *runtime.Frame
		fieldMap    FieldMap
		prettyfier  func(*runtime.Frame) (string, string)
		fields      Fields
		wantPlain   string
		wantColored string
	}{
		{
			// Regression test for https://github.com/sirupsen/logrus/issues/852.
			doc: "without caller",
			fields: Fields{
				"func": "userfunc",
				"file": "userfile",
			},
			wantPlain: `level=info msg="oh hai" file=userfile func=userfunc`,
			wantColored: "\x1b[36mINFO\x1b[0m" +
				fmt.Sprintf(" %-44s ", "oh hai") +
				" \x1b[36mfile\x1b[0m=userfile" +
				" \x1b[36mfunc\x1b[0m=userfunc",
		},
		{
			doc:    "with caller",
			caller: caller,
			fields: Fields{
				"func": "userfunc",
				"file": "userfile",
			},
			wantPlain: `level=info msg="oh hai" func=pkg.Fn file="f.go:10"` +
				` fields.file=userfile fields.func=userfunc`,
			wantColored: "\x1b[36mINFO\x1b[0mf.go:10 pkg.Fn()" +
				fmt.Sprintf(" %-44s ", "oh hai") +
				" \x1b[36mfields.file\x1b[0m=userfile" +
				" \x1b[36mfields.func\x1b[0m=userfunc",
		},
		{
			// Suppressing caller fields through CallerPrettyfier must not
			// cause conflicting user fields to reappear under reserved keys.
			doc:    "caller suppressed",
			caller: caller,
			prettyfier: func(*runtime.Frame) (string, string) {
				return "", ""
			},
			fields: Fields{
				"func": "userfunc",
				"file": "userfile",
			},
			wantPlain: `level=info msg="oh hai" fields.file=userfile fields.func=userfunc`,
			wantColored: "\x1b[36mINFO\x1b[0m" +
				fmt.Sprintf(" %-44s ", "oh hai") +
				" \x1b[36mfields.file\x1b[0m=userfile" +
				" \x1b[36mfields.func\x1b[0m=userfunc",
		},
		{
			doc:    "remapped caller keys",
			caller: caller,
			fieldMap: FieldMap{
				FieldKeyFunc: "@func",
				FieldKeyFile: "@file",
			},
			fields: Fields{
				"func":  "userfunc",
				"file":  "userfile",
				"@func": "remapped userfunc",
				"@file": "remapped userfile",
			},
			wantPlain: `level=info msg="oh hai" @func=pkg.Fn @file="f.go:10"` +
				` fields.@file="remapped userfile"` +
				` fields.@func="remapped userfunc"` +
				` file=userfile func=userfunc`,
			wantColored: "\x1b[36mINFO\x1b[0mf.go:10 pkg.Fn()" +
				fmt.Sprintf(" %-44s ", "oh hai") +
				" \x1b[36mfields.@file\x1b[0m=\"remapped userfile\"" +
				" \x1b[36mfields.@func\x1b[0m=\"remapped userfunc\"" +
				" \x1b[36mfile\x1b[0m=userfile" +
				" \x1b[36mfunc\x1b[0m=userfunc",
		},
		{
			doc: "prefixed keys",
			fields: Fields{
				"level":        "user level",
				"fields.level": "existing level",
			},
			wantPlain: `level=info msg="oh hai"` +
				` fields.fields.level="user level"` +
				` fields.level="existing level"`,
			wantColored: "\x1b[36mINFO\x1b[0m" +
				fmt.Sprintf(" %-44s ", "oh hai") +
				" \x1b[36mfields.fields.level\x1b[0m=\"user level\"" +
				" \x1b[36mfields.level\x1b[0m=\"existing level\"",
		},
		{
			doc: "nested prefixed keys",
			fieldMap: FieldMap{
				FieldKeyLevel: "@level",
			},
			fields: Fields{
				"@level":               "user level",
				"fields.@level":        "existing level",
				"fields.fields.@level": "nested level",
			},
			wantPlain: `@level=info msg="oh hai"` +
				` fields.@level="existing level"` +
				` fields.fields.@level="nested level"` +
				` fields.fields.fields.@level="user level"`,
			wantColored: "\x1b[36mINFO\x1b[0m" +
				fmt.Sprintf(" %-44s ", "oh hai") +
				" \x1b[36mfields.@level\x1b[0m=\"existing level\"" +
				" \x1b[36mfields.fields.@level\x1b[0m=\"nested level\"" +
				" \x1b[36mfields.fields.fields.@level\x1b[0m=\"user level\"",
		},
	}

	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			for _, colored := range []bool{false, true} {
				t.Run(fmt.Sprintf("colored=%t", colored), func(t *testing.T) {
					f := &TextFormatter{
						ForceColors:      colored,
						DisableColors:    !colored,
						DisableTimestamp: true,
						FieldMap:         tc.fieldMap,
						CallerPrettyfier: tc.prettyfier,
					}

					original := maps.Clone(tc.fields)
					b, err := f.Format(&Entry{
						Message: "oh hai",
						Level:   InfoLevel,
						Caller:  tc.caller,
						Data:    tc.fields,
					})
					require.NoError(t, err)
					assert.Equal(t, original, tc.fields, "formatting must not modify user fields")

					want := tc.wantPlain
					if colored {
						want = tc.wantColored
					}
					assert.Equal(t, want+"\n", string(b))
				})
			}
		})
	}
}

// TestTextFormatterFieldValueError verifies that errors from unsupported
// field values are reported without losing valid fields, even when the
// unsupported value is subsequently replaced.
func TestTextFormatterFieldValueError(t *testing.T) {
	tests := []struct {
		doc     string
		entry   func(*Logger) *Entry
		want    string
		wantErr bool
	}{
		{
			doc: "good value",
			entry: func(l *Logger) *Entry {
				return l.WithField("ok", "ok")
			},
			want: "ok=ok",
		},
		{
			// If we dropped an unsupported field, the FieldKeyLogrusError should
			// contain a message that we did.
			doc: "bad and good value",
			entry: func(l *Logger) *Entry {
				return l.WithField("func", func() {}).WithField("ok", "ok")
			},
			want:    "ok=ok",
			wantErr: true,
		},
		{
			// This is testing the current behavior; error is preserved, even if an
			// unsupported value was dropped and replaced with a supported value for
			// the same field.
			doc: "replace bad value",
			entry: func(l *Logger) *Entry {
				return l.WithField("func", func() {}).
					WithField("ok", "ok").
					WithField("func", "not-a-func")
			},
			want:    "func=not-a-func ok=ok",
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			formatter := &TextFormatter{
				DisableTimestamp: true,
				DisableColors:    true,
			}
			entry := tc.entry(New())
			entry.Level = InfoLevel
			entry.Message = "test"

			b, err := formatter.Format(entry)
			require.NoError(t, err)

			out := string(b)
			if tc.wantErr {
				prefix := "level=info msg=test logrus_error="
				require.True(t, strings.HasPrefix(out, prefix))

				// Verify the error is present without depending on its wording.
				errorField, fields, ok := strings.Cut(
					strings.TrimPrefix(out, prefix), " "+tc.want+"\n",
				)
				require.True(t, ok)
				assert.NotEmpty(t, errorField)
				assert.Empty(t, fields)
			} else {
				assert.Equal(t, "level=info msg=test "+tc.want+"\n", out)
			}
		})
	}
}

// TestTextFormatterFieldValueErrorColored verifies that colored output reports
// unsupported field values under the mapped name, without passing that name to
// SortingFunc or losing a user field that has the same name.
func TestTextFormatterFieldValueErrorColored(t *testing.T) {
	t.Run("bad value", func(t *testing.T) {
		var buf bytes.Buffer
		l := New()
		l.SetOutput(&buf)
		l.SetFormatter(&TextFormatter{DisableTimestamp: true, ForceColors: true})

		l.WithField("fn", func() {}).Info("test")

		assert.Contains(t, buf.String(), colorize(InfoLevel, FieldKeyLogrusError)+`="skipping unsupported field \"fn\""`)
		assert.NotContains(t, buf.String(), colorize(InfoLevel, "fn")+"=")
	})

	t.Run("conflicting field", func(t *testing.T) {
		var buf bytes.Buffer
		var sorted []string
		l := New()
		l.SetOutput(&buf)
		l.SetFormatter(&TextFormatter{
			DisableTimestamp: true,
			ForceColors:      true,
			FieldMap:         FieldMap{FieldKeyLogrusError: "diagnostic"},
			SortingFunc:      func(keys []string) { sorted = keys },
		})

		l.WithField("diagnostic", "user").WithField("fn", func() {}).Warn("test")

		assert.Equal(t, []string{"fields.diagnostic"}, sorted)
		assert.Contains(t, buf.String(), colorize(WarnLevel, "diagnostic")+`="skipping unsupported field \"fn\""`)
		assert.Contains(t, buf.String(), colorize(WarnLevel, "fields.diagnostic")+"=user")
	})
}

type panicError string

func (e panicError) Error() string { panic(string(e)) }

type panicStringer string

func (s panicStringer) String() string { panic(string(s)) }

type nilError struct{}

func (*nilError) Error() string { panic("boom") }

type nilValueError struct{}

func (nilValueError) Error() string { return "" }

type nilStringer struct{}

func (*nilStringer) String() string { panic("boom") }

type nilValueStringer struct{}

func (nilValueStringer) String() string { return "" }

// TestTextFormatterPanickingValue verifies panicking Error and Stringer
// methods are recovered.
//
// regression test for https://github.com/sirupsen/logrus/issues/1580
func TestTextFormatterPanickingValue(t *testing.T) {
	var (
		nilErr         *nilError
		nilValueErr    *nilValueError
		nilString      *nilStringer
		nilValueString *nilValueStringer
	)

	tests := []struct {
		doc   string
		value any
		want  string

		skipTiny bool
	}{
		{
			doc:   "error",
			value: panicError("boom"),
			want:  `level=info test="%!v(PANIC=Error method: boom)"` + "\n",
		},
		{
			doc:   "stringer",
			value: panicStringer("boom"),
			want:  `level=info test="%!v(PANIC=String method: boom)"` + "\n",
		},
		{
			doc:   "nil pointer-receiver error",
			value: nilErr,
			want:  `level=info test="<nil>"` + "\n",
		},
		{
			doc:      "nil value-receiver error",
			value:    nilValueErr,
			want:     `level=info test="<nil>"` + "\n",
			skipTiny: true,
		},
		{
			doc:   "nil pointer-receiver stringer",
			value: nilString,
			want:  `level=info test="<nil>"` + "\n",
		},
		{
			doc:      "nil value-receiver stringer",
			value:    nilValueString,
			want:     `level=info test="<nil>"` + "\n",
			skipTiny: true,
		},
	}

	formatter := &TextFormatter{
		DisableColors:    true,
		DisableTimestamp: true,
	}

	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			if tc.skipTiny && runtime.Compiler == "tinygo" {
				t.Skip("TinyGo does not panic when invoking a value-receiver method through a nil pointer")
			}
			got, err := formatter.Format(&Entry{
				Level: InfoLevel,
				Data:  Fields{"test": tc.value},
			})
			require.NoError(t, err)
			assert.Equal(t, tc.want, string(got))
		})
	}
}

// TestTextFormatterFieldValues verifies field value formatting,
// including quoting, escaping, and precedence of quoting options.
func TestTextFormatterFieldValues(t *testing.T) {
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	tests := []struct {
		doc   string
		value any
		want  string
		raw   string
	}{
		{doc: "nil", value: nil, want: `"<nil>"`, raw: "<nil>"},
		{doc: "empty", value: "", want: "", raw: ""},
		{doc: "string", value: "abcd", want: "abcd", raw: "abcd"},
		{doc: "version", value: "v1.0", want: "v1.0", raw: "v1.0"},
		{doc: "digits", value: "1234567890", want: "1234567890", raw: "1234567890"},
		{doc: "path", value: "/foobar", want: "/foobar", raw: "/foobar"},
		{doc: "underscore", value: "foo_bar", want: "foo_bar", raw: "foo_bar"},
		{doc: "at", value: "foo@bar", want: "foo@bar", raw: "foo@bar"},
		{doc: "caret", value: "foobar^", want: "foobar^", raw: "foobar^"},
		{doc: "safe punctuation", value: "+/-_^@f.oobar", want: "+/-_^@f.oobar", raw: "+/-_^@f.oobar"},
		{doc: "newline", value: "foo\n\rbar", want: `"foo\n\rbar"`, raw: "foo\n\rbar"},
		{doc: "dollar", value: "foobar$", want: `"foobar$"`, raw: "foobar$"},
		{doc: "ampersand", value: "&foobar", want: `"&foobar"`, raw: "&foobar"},
		{doc: "space", value: "x y", want: `"x y"`, raw: "x y"},
		{doc: "comma", value: "x,y", want: `"x,y"`, raw: "x,y"},
		{doc: "double quote", value: `ba"r`, want: `"ba\"r"`, raw: `ba"r`},
		{doc: "single quote", value: "ba'r", want: `"ba'r"`, raw: "ba'r"},
		{doc: "true", value: true, want: "true", raw: "true"},
		{doc: "false", value: false, want: "false", raw: "false"},
		{doc: "int", value: int(0), want: "0", raw: "0"},
		{doc: "int8", value: int8(math.MinInt8), want: "-128", raw: "-128"},
		{doc: "int16", value: int16(math.MinInt16), want: "-32768", raw: "-32768"},
		{doc: "int32", value: int32(math.MinInt32), want: "-2147483648", raw: "-2147483648"},
		{doc: "int64", value: int64(math.MinInt64), want: "-9223372036854775808", raw: "-9223372036854775808"},
		{doc: "uint", value: uint(42), want: "42", raw: "42"},
		{doc: "uint8", value: uint8(math.MaxUint8), want: "255", raw: "255"},
		{doc: "uint16", value: uint16(math.MaxUint16), want: "65535", raw: "65535"},
		{doc: "uint32", value: uint32(math.MaxUint32), want: "4294967295", raw: "4294967295"},
		{doc: "uint64", value: uint64(math.MaxUint64), want: "18446744073709551615", raw: "18446744073709551615"},
		{doc: "uintptr", value: uintptr(42), want: "42", raw: "42"},
		{doc: "float32", value: float32(3.1415927), want: "3.1415927", raw: "3.1415927"},
		{doc: "float64", value: float64(3.14), want: "3.14", raw: "3.14"},
		{doc: "bytes", value: []byte("abcd"), want: "abcd", raw: "abcd"},
		{doc: "bytes with space", value: []byte("x y"), want: `"x y"`, raw: "x y"},
		{doc: "empty bytes", value: []byte{}, want: "", raw: ""},
		{doc: "nil bytes", value: []byte(nil), want: "", raw: ""},
		{doc: "error", value: errors.New("invalid"), want: "invalid", raw: "invalid"},
		{doc: "error with space", value: errors.New("invalid argument"), want: `"invalid argument"`, raw: "invalid argument"},
		{doc: "error with punctuation", value: errors.New("error: something went wrong"), want: `"error: something went wrong"`, raw: "error: something went wrong"},
		{doc: "time", value: ts, want: strconv.Quote(ts.String()), raw: ts.String()},

		// Generic fallbacks
		{doc: "struct", value: struct{ Value int }{Value: 42}, want: `"{42}"`, raw: "{42}"},
		{doc: "slice", value: []int{1, 2}, want: `"[1 2]"`, raw: "[1 2]"},
	}

	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			variants := []struct {
				doc              string
				forceQuote       bool
				disableQuote     bool
				quoteEmptyFields bool
				want             string
			}{
				{
					doc:  "default",
					want: tc.want,
				},
				{
					doc:              "quote empty",
					quoteEmptyFields: true,
					want:             tc.want,
				},
				{
					doc:        "force quote",
					forceQuote: true,
					want:       strconv.Quote(tc.raw),
				},
				{
					doc:          "force and disable quote",
					forceQuote:   true,
					disableQuote: true,
					want:         strconv.Quote(tc.raw),
				},
				{
					doc:          "disable quote",
					disableQuote: true,
					want:         tc.raw,
				},
			}

			for _, variant := range variants {
				t.Run(variant.doc, func(t *testing.T) {
					f := &TextFormatter{
						DisableColors:    true,
						DisableTimestamp: true,
						ForceQuote:       variant.forceQuote,
						DisableQuote:     variant.disableQuote,
						QuoteEmptyFields: variant.quoteEmptyFields,
					}

					want := variant.want
					if variant.quoteEmptyFields && tc.raw == "" {
						want = `""`
					}

					b, err := f.Format(&Entry{
						Level: InfoLevel,
						Data:  Fields{"test": tc.value},
					})
					require.NoError(t, err)

					level := "info"
					if variant.forceQuote {
						level = `"info"`
					}
					assert.Equal(t, "level="+level+" test="+want+"\n", string(b))
				})
			}
		})
	}
}

type customFormattedValue struct{}

func (customFormattedValue) Format(state fmt.State, verb rune) {
	_, _ = fmt.Fprint(state, "custom format")
}

type customFormattedError struct{ customFormattedValue }

func (customFormattedError) Error() string { return "error text" }

type customFormattedStringer struct{ customFormattedValue }

func (customFormattedStringer) String() string { return "string text" }

func TestTextFormatterCustomFormatter(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value any
	}{
		{name: "formatter", value: customFormattedValue{}},
		{name: "formatter and error", value: customFormattedError{}},
		{name: "formatter and stringer", value: customFormattedStringer{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			logger := New()
			logger.SetOutput(&buf)
			logger.SetFormatter(&TextFormatter{DisableColors: true, DisableTimestamp: true})
			logger.WithField("value", tc.value).Info("test")
			assert.Equal(t, "level=info msg=test value=\"custom format\"\n", buf.String())
		})
	}
}

// TestTextFormatterQuotedValuesBufferCapacity verifies that formatting,
// quoting, and escaping produce identical output regardless of the
// available buffer capacity.
func TestTextFormatterQuotedValuesBufferCapacity(t *testing.T) {
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	caller := &runtime.Frame{
		Function: "pkg.Fn",
		File:     "f.go",
		Line:     10,
	}

	for _, colored := range []bool{false, true} {
		t.Run(fmt.Sprintf("colored=%t", colored), func(t *testing.T) {
			f := &TextFormatter{
				ForceColors:   colored,
				DisableColors: !colored,
				FullTimestamp: true,
			}

			for _, value := range []string{
				"short value",
				strings.Repeat("line\t\"\xff\n", 30),
			} {
				want := `time="2026-01-02T03:04:05Z" level=info msg=` +
					strconv.Quote(value) +
					` func=pkg.Fn file="f.go:10" detail=` +
					strconv.Quote(value) + "\n"

				if colored {
					want = "\x1b[36mINFO\x1b[0m[2026-01-02T03:04:05Z]f.go:10 pkg.Fn()" +
						fmt.Sprintf(" %-44s ", strings.TrimSuffix(value, "\n")) +
						" \x1b[36mdetail\x1b[0m=" + strconv.Quote(value) + "\n"
				}

				for _, size := range []int{0, 256, len(want)} {
					for _, field := range []any{value, []byte(value), errors.New(value)} {
						t.Run(fmt.Sprintf("%T/len=%d/cap=%d", field, len(value), size), func(t *testing.T) {
							var buf bytes.Buffer
							buf.Grow(size)

							out, err := f.Format(&Entry{
								Level:   InfoLevel,
								Time:    ts,
								Message: value,
								Caller:  caller,
								Buffer:  &buf,
								Data:    Fields{"detail": field},
							})
							require.NoError(t, err)
							assert.Equal(t, want, string(out))
						})
					}
				}
			}
		})
	}
}

// TestTextFormatterLevelText verifies level truncation and padding
// in colored output, including precedence of PadLevelText.
func TestTextFormatterLevelText(t *testing.T) {
	tests := []struct {
		level     Level
		truncated string
		full      string
		padded    string
	}{
		{level: PanicLevel, truncated: "PANI", full: "PANIC", padded: "PANIC  "},
		{level: FatalLevel, truncated: "FATA", full: "FATAL", padded: "FATAL  "},
		{level: ErrorLevel, truncated: "ERRO", full: "ERROR", padded: "ERROR  "},
		{level: WarnLevel, truncated: "WARN", full: "WARNING", padded: "WARNING"},
		{level: InfoLevel, truncated: "INFO", full: "INFO", padded: "INFO   "},
		{level: DebugLevel, truncated: "DEBU", full: "DEBUG", padded: "DEBUG  "},
		{level: TraceLevel, truncated: "TRAC", full: "TRACE", padded: "TRACE  "},
	}

	for _, tc := range tests {
		t.Run(tc.level.String(), func(t *testing.T) {
			variants := []struct {
				doc                    string
				disableLevelTruncation bool
				padLevelText           bool
				want                   string
			}{
				{
					doc:  "default",
					want: tc.truncated,
				},
				{
					doc:                    "full",
					disableLevelTruncation: true,
					want:                   tc.full,
				},
				{
					doc:          "padded",
					padLevelText: true,
					want:         tc.padded,
				},
				{
					doc:                    "full and padded",
					disableLevelTruncation: true,
					padLevelText:           true,
					want:                   tc.padded,
				},
			}

			for _, variant := range variants {
				t.Run(variant.doc, func(t *testing.T) {
					f := &TextFormatter{
						ForceColors:            true,
						DisableTimestamp:       true,
						DisableLevelTruncation: variant.disableLevelTruncation,
						PadLevelText:           variant.padLevelText,
					}

					b, err := f.Format(&Entry{
						Level:   tc.level,
						Message: "test",
					})
					require.NoError(t, err)
					// Include both ANSI sequence boundaries to verify the exact
					// level text, including truncation and padding.
					assert.Contains(t, string(b), "m"+variant.want+"\x1b[0m")
				})
			}
		})
	}
}

// TestTextFormatterMessagePadding verifies that colored messages are
// padded to a minimum width of 44 runes, rather than bytes.
func TestTextFormatterMessagePadding(t *testing.T) {
	f := &TextFormatter{
		ForceColors:      true,
		DisableTimestamp: true,
	}

	for _, tc := range []struct {
		doc     string
		message string
	}{
		{doc: "empty"},
		{doc: "short", message: "test"},
		{doc: "exact width", message: strings.Repeat("a", 44)},
		{doc: "long", message: strings.Repeat("a", 45)},
		{doc: "unicode", message: "héllo 🐳🦭🐙"},
		{doc: "unicode exact width", message: strings.Repeat("é", 44)},
		{doc: "unicode long", message: strings.Repeat("é", 45)},
		{doc: "invalid UTF-8", message: "hello\xffworld"},
	} {
		t.Run(tc.doc, func(t *testing.T) {
			b, err := f.Format(&Entry{
				Level:   InfoLevel,
				Message: tc.message,
			})
			require.NoError(t, err)
			assert.Equal(t, "\x1b[36mINFO\x1b[0m"+
				fmt.Sprintf(" %-44s \n", tc.message), string(b))
		})
	}
}

// TestTextFormatterNewlineBehavior verifies that colored formatting trims
// exactly one trailing newline to avoid adding an extra newline, consistent
// with the standard library log package.
//
// TODO(thaJeztah): consider escaping embedded newlines and other control characters to prevent malformed log records and log injection.
func TestTextFormatterNewlineBehavior(t *testing.T) {
	tf := &TextFormatter{ForceColors: true}

	for _, tc := range []struct {
		doc     string
		message string
		want    string
	}{
		{doc: "no newline", message: "test message", want: "test message "},
		{doc: "single newline", message: "test message\n", want: "test message "},
		{doc: "double newline", message: "test message\n\n", want: "test message\n "},
	} {
		t.Run(tc.doc, func(t *testing.T) {
			e := NewEntry(StandardLogger())
			e.Message = tc.message

			b, err := tf.Format(e)
			require.NoError(t, err)
			assert.Contains(t, string(b), tc.want)
			assert.Equal(t, tc.message, e.Message, "formatting must not modify the entry")
		})
	}
}

func TestTextFormatterIsColored(t *testing.T) {
	tests := []struct {
		name         string
		expected     bool
		isTerminal   bool
		disableColor bool
		forceColors  bool
		envVars      []string
	}{
		{
			// Default values
			name: "default",
		},
		{
			// Output on terminal
			name:       "tty",
			expected:   true,
			isTerminal: true,
		},
		{
			// Output on terminal with color disabled
			name:         "tty,DisableColors=1",
			expected:     false,
			isTerminal:   true,
			disableColor: true,
		},
		{
			// Output not on terminal with color disabled
			name:         "DisableColors=1",
			expected:     false,
			disableColor: true,
		},
		{
			// Output not on terminal with color forced
			name:        "ForceColors=1",
			expected:    true,
			forceColors: true,
		},
		{
			// Output on terminal with clicolor set to "0"
			name:       "tty,CLICOLOR=0",
			expected:   false,
			isTerminal: true,
			envVars:    []string{"CLICOLOR=0"},
		},
		{
			// Output on terminal with clicolor set to "1"
			name:       "tty,CLICOLOR=1",
			expected:   true,
			isTerminal: true,
			envVars:    []string{"CLICOLOR=1"},
		},
		{
			// Output not on terminal with clicolor set to "0"
			name:     "CLICOLOR=0",
			expected: false,
			envVars:  []string{"CLICOLOR=0"},
		},
		{
			// Output not on terminal with clicolor set to "1"
			name:     "CLICOLOR=1",
			expected: false,
			envVars:  []string{"CLICOLOR=1"},
		},
		{
			// Output not on terminal with clicolor set to "1" and force color
			name:        "ForceColors=1,CLICOLOR=1",
			expected:    true,
			forceColors: true,
			envVars:     []string{"CLICOLOR=1"},
		},
		{
			// Output not on terminal with clicolor set to "0" and force color
			name:        "ForceColors=1,CLICOLOR=0",
			expected:    false,
			forceColors: true,
			envVars:     []string{"CLICOLOR=0"},
		},
		{
			// Output not on terminal with clicolor_force set to "1"
			name:     "CLICOLOR_FORCE=1",
			expected: true,
			envVars:  []string{"CLICOLOR_FORCE=1"},
		},
		{
			// Output not on terminal with clicolor_force set to "0"
			name:     "CLICOLOR_FORCE=0",
			expected: false,
			envVars:  []string{"CLICOLOR_FORCE=0"},
		},
		{
			// Output on terminal with clicolor_force set to "0"
			name:       "tty,CLICOLOR_FORCE=0",
			expected:   false,
			isTerminal: true,
			envVars:    []string{"CLICOLOR_FORCE=0"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Unset existing vars to prevent them from interfering with the test.
			unsetEnv(t, "CLICOLOR")
			unsetEnv(t, "CLICOLOR_FORCE")
			for _, envVar := range tc.envVars {
				k, v, _ := strings.Cut(envVar, "=")
				t.Setenv(k, v)
			}
			tf := TextFormatter{
				DisableColors:             tc.disableColor,
				ForceColors:               tc.forceColors,
				EnvironmentOverrideColors: len(tc.envVars) > 0,
			}

			// TODO(thaJeztah): need a way to mock "isTerminal" and check "isColored" for testing
			//  without depending on non-exported methods and fields.
			res := tf.isColored(tc.isTerminal) // tc.isTerminal avoids depending on a real TTY
			assert.Equal(t, tc.expected, res)
		})
	}
}

// unsetEnv calls [os.Unsetenv] to unset an environment
// variable if it is set, and uses t.Cleanup to restore
// the environment variable to its original value after
// the test.
//
// Because unsetEnv affects the whole process, it should
// not be used in parallel tests or tests with parallel
// ancestors.
func unsetEnv(t *testing.T, env string) {
	t.Helper()
	prevValue, ok := os.LookupEnv(env)
	if ok {
		_ = os.Unsetenv(env)
		t.Cleanup(func() {
			_ = os.Setenv(env, prevValue)
		})
	}
}

// TestTextFormatterSorting verifies default and custom field ordering
// in plain and colored output, and that DisableSorting takes precedence
// over SortingFunc.
func TestTextFormatterSorting(t *testing.T) {
	for _, colored := range []bool{false, true} {
		t.Run(fmt.Sprintf("colored=%t", colored), func(t *testing.T) {
			tests := []struct {
				doc            string
				customSorting  bool
				disableSorting bool
				wantKeys       []string
			}{
				{
					doc:      "default",
					wantKeys: []string{"a", "b", "c"},
				},
				{
					doc:           "custom",
					customSorting: true,
					wantKeys:      []string{"c", "b", "a"},
				},
				{
					doc:            "disabled",
					customSorting:  true,
					disableSorting: true,
				},
			}

			for _, tc := range tests {
				t.Run(tc.doc, func(t *testing.T) {
					f := &TextFormatter{
						ForceColors:      colored,
						DisableColors:    !colored,
						DisableTimestamp: true,
						DisableSorting:   tc.disableSorting,
					}

					var sortCalled bool
					if tc.customSorting {
						f.SortingFunc = func(keys []string) {
							sortCalled = true
							if colored {
								assert.ElementsMatch(t, []string{"a", "b", "c"}, keys)
							} else {
								assert.ElementsMatch(t, []string{"level", "msg", "a", "b", "c"}, keys)
							}
							slices.SortFunc(keys, func(a, b string) int {
								return cmp.Compare(b, a)
							})
						}
					}

					b, err := f.Format(&Entry{
						Level:   InfoLevel,
						Message: "test",
						Data:    Fields{"a": 1, "b": 2, "c": 3},
					})
					require.NoError(t, err)
					assert.Equal(t, tc.customSorting && !tc.disableSorting, sortCalled)

					out := string(b)
					if colored {
						out = strings.NewReplacer(
							"\x1b[36m", "",
							"\x1b[0m", "",
						).Replace(out)
					}

					var keys []string
					for _, field := range strings.Fields(out) {
						key, _, ok := strings.Cut(field, "=")
						if ok && key != "level" && key != "msg" {
							keys = append(keys, key)
						}
					}

					if tc.disableSorting {
						// Map iteration order is unspecified.
						assert.ElementsMatch(t, []string{"a", "b", "c"}, keys)
					} else {
						assert.Equal(t, tc.wantKeys, keys)
						if !colored && tc.customSorting {
							assert.Equal(t, "msg=test level=info c=3 b=2 a=1\n", string(b))
						}
					}
				})
			}
		})
	}
}

// TestTextFormatterCustomSorting_FirstFormat tests that color and terminal settings
// are performed on the first message, and the message is properly
// formatted with default (fixedKeys) fields excluded.
//
// regression test for https://github.com/sirupsen/logrus/issues/1298
func TestTextFormatterCustomSorting_FirstFormat(t *testing.T) {
	if !checkIfTerminal(os.Stderr) {
		t.Skip("test requires a TTY")
	}

	t.Setenv("CLICOLOR", "")
	t.Setenv("CLICOLOR_FORCE", "")

	logger := New()
	logger.SetOutput(os.Stderr) // don't discard output; we need terminal detection
	entry := &Entry{
		Logger:  logger,
		Message: `colored messages are pretty`,
		Level:   InfoLevel,
		Data:    Fields{"z": 2, "a": 1},
	}

	var sortCalled bool
	var otherFields []string
	tf := &TextFormatter{
		DisableTimestamp: true,
		SortingFunc: func(keys []string) {
			sortCalled = true
			slices.Sort(keys)
			for _, key := range keys {
				if _, ok := entry.Data[key]; !ok {
					// default ("fixedKeys") should not be included when printing colored.
					otherFields = append(otherFields, key)
				}
			}
		},
	}
	for _, name := range []string{"first", "second"} {
		t.Run(name, func(t *testing.T) {
			sortCalled = false
			otherFields = []string{}
			out, err := tf.Format(entry)
			require.NoError(t, err)
			assert.True(t, sortCalled)
			assert.Empty(t, otherFields)

			// sanity checks:
			assert.Contains(t, string(out), "\x1b[") // ANSI present
			assert.Contains(t, string(out), "colored messages are pretty")
		})
	}
}
