package logrus

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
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

func TestFormatting(t *testing.T) {
	var buf bytes.Buffer

	tf := &TextFormatter{
		DisableColors:    true,
		DisableTimestamp: true,
	}

	logger := New()
	logger.SetOutput(&buf)
	logger.SetFormatter(tf)

	tests := []struct {
		value    string
		expected string
	}{
		{`foo`, "level=info test=foo\n"},
	}

	for _, tc := range tests {
		buf.Reset()
		logger.WithField("test", tc.value).Info("")

		if buf.String() != tc.expected {
			t.Errorf("formatting expected for %q (result was %q instead of %q)", tc.value, buf.String(), tc.expected)
		}
	}
}

func TestQuoting(t *testing.T) {
	var buf bytes.Buffer

	tf := &TextFormatter{DisableColors: true}

	logger := New()
	logger.SetOutput(&buf)
	logger.SetFormatter(tf)

	checkQuoting := func(q bool, value any) {
		buf.Reset()
		logger.WithField("test", value).Info("")

		_, after, _ := bytes.Cut(buf.Bytes(), []byte("test="))
		cont := bytes.Contains(after, []byte("\""))
		if cont != q {
			if q {
				t.Errorf("quoting expected for: %#v", value)
			} else {
				t.Errorf("quoting not expected for: %#v", value)
			}
		}
	}

	checkQuoting(false, "")
	checkQuoting(false, "abcd")
	checkQuoting(false, "v1.0")
	checkQuoting(false, "1234567890")
	checkQuoting(false, "/foobar")
	checkQuoting(false, "foo_bar")
	checkQuoting(false, "foo@bar")
	checkQuoting(false, "foobar^")
	checkQuoting(false, "+/-_^@f.oobar")
	checkQuoting(true, "foo\n\rbar")
	checkQuoting(true, "foobar$")
	checkQuoting(true, "&foobar")
	checkQuoting(true, "x y")
	checkQuoting(true, "x,y")

	// New/explicit: bool fast path (never needs quoting unless forced).
	checkQuoting(false, true)
	checkQuoting(false, false)

	// New/explicit: numeric fast path (never needs quoting unless forced).
	checkQuoting(false, 0)
	checkQuoting(false, int64(-123))
	checkQuoting(false, uint64(123))
	checkQuoting(false, float64(3.14))

	// New/explicit: []byte fast path.
	checkQuoting(false, []byte("abcd"))
	checkQuoting(true, []byte("x y"))

	// Error path (string fast path via Error()).
	checkQuoting(false, errors.New("invalid"))
	checkQuoting(true, errors.New("invalid argument"))

	// Test for quoting empty fields.
	tf.QuoteEmptyFields = true
	checkQuoting(true, "")
	checkQuoting(false, "abcd")
	checkQuoting(true, "foo\n\rbar")
	checkQuoting(true, errors.New("invalid argument"))

	// New/explicit: QuoteEmptyFields shouldn't affect non-empty primitives.
	checkQuoting(false, 0)
	checkQuoting(false, true)
	checkQuoting(false, []byte("abcd"))

	// Test forcing quotes.
	tf.ForceQuote = true
	checkQuoting(true, "")
	checkQuoting(true, "abcd")
	checkQuoting(true, "foo\n\rbar")
	checkQuoting(true, errors.New("invalid argument"))

	// New/explicit: ForceQuote should quote numeric/bool/[]byte too.
	checkQuoting(true, 0)
	checkQuoting(true, true)
	checkQuoting(true, []byte("abcd"))

	// Test forcing quotes when also disabling them.
	tf.DisableQuote = true
	checkQuoting(true, "")
	checkQuoting(true, "abcd")
	checkQuoting(true, "foo\n\rbar")
	checkQuoting(true, errors.New("invalid argument"))

	// Test disabling quotes
	tf.ForceQuote = false
	tf.QuoteEmptyFields = false
	checkQuoting(false, "")
	checkQuoting(false, "abcd")
	checkQuoting(false, "foo\n\rbar")
	checkQuoting(false, errors.New("invalid argument"))

	// New/explicit: DisableQuote should keep primitives unquoted.
	checkQuoting(false, 0)
	checkQuoting(false, true)
	checkQuoting(false, []byte("x y"))
}

func TestEscaping(t *testing.T) {
	var buf bytes.Buffer

	tf := &TextFormatter{DisableColors: true}

	logger := New()
	logger.SetOutput(&buf)
	logger.SetFormatter(tf)

	ts := time.Now()

	tests := []struct {
		value    any
		expected string
	}{
		{`ba"r`, `ba\"r`},
		{`ba'r`, `ba'r`},
		{ts, fmt.Sprintf("\"%s\"", ts.String())},
		{errors.New("error: something went wrong"), "\"error: something went wrong\""},
	}

	for _, tc := range tests {
		buf.Reset()
		logger.WithField("test", tc.value).Info("")

		if !bytes.Contains(buf.Bytes(), []byte(tc.expected)) {
			t.Errorf("escaping expected for %q (result was %q instead of %q)", tc.value, buf.String(), tc.expected)
		}
	}
}

// TestTimestampFormat verifies that TextFormatter honors TimestampFormat
// and defaults to RFC3339 when no format is specified.
func TestTimestampFormat(t *testing.T) {
	ts := time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.UTC)

	for _, format := range []string{
		"2006-01-02T15:04:05.000000000Z07:00",
		"Mon Jan _2 15:04:05 2006",
		"",
	} {
		t.Run(format, func(t *testing.T) {
			tf := &TextFormatter{
				DisableColors:   true,
				TimestampFormat: format,
			}

			b, err := tf.Format(&Entry{Time: ts})
			require.NoError(t, err)

			if format == "" {
				format = time.RFC3339
			}
			assert.Contains(t, string(b), ts.Format(format))
		})
	}
}

func TestDisableLevelTruncation(t *testing.T) {
	entry := &Entry{
		Time:    time.Now(),
		Message: "testing",
	}
	checkDisableTruncation := func(disabled bool, level Level) {
		tf := &TextFormatter{
			DisableLevelTruncation: disabled,
			ForceColors:            true,
			DisableTimestamp:       true,
		}
		entry.Level = level
		out, err := tf.Format(entry)
		if err != nil {
			t.Errorf("error formatting log entry: %s", err)
		}
		logLine := string(out)
		if disabled {
			expected := strings.ToUpper(level.String())
			if !strings.Contains(logLine, expected) {
				t.Errorf("level string expected to be %s when truncation disabled", expected)
			}
		} else {
			expected := strings.ToUpper(level.String())
			if len(level.String()) > 4 {
				if strings.Contains(logLine, expected) {
					t.Errorf("level string %s expected to be truncated to %s when truncation is enabled", expected, expected[0:4])
				}
			} else {
				if !strings.Contains(logLine, expected) {
					t.Errorf("level string expected to be %s when truncation is enabled and level string is below truncation threshold", expected)
				}
			}
		}
	}

	checkDisableTruncation(true, DebugLevel)
	checkDisableTruncation(true, InfoLevel)
	checkDisableTruncation(false, ErrorLevel)
	checkDisableTruncation(false, InfoLevel)
}

func TestPadLevelText(t *testing.T) {
	// A note for future maintainers / committers:
	//
	// This test denormalizes the level text as a part of its assertions.
	// Because of that, its not really a "unit test" of the PadLevelText functionality.
	// So! Many apologies to the potential future person who has to rewrite this test
	// when they are changing some completely unrelated functionality.
	params := []struct {
		name            string
		level           Level
		paddedLevelText string
	}{
		{
			name:            "PanicLevel",
			level:           PanicLevel,
			paddedLevelText: "PANIC  ", // 2 extra spaces
		},
		{
			name:            "FatalLevel",
			level:           FatalLevel,
			paddedLevelText: "FATAL  ", // 2 extra spaces
		},
		{
			name:            "ErrorLevel",
			level:           ErrorLevel,
			paddedLevelText: "ERROR  ", // 2 extra spaces
		},
		{
			name:  "WarnLevel",
			level: WarnLevel,
			// WARNING is already the max length, so we don't need to assert a paddedLevelText
		},
		{
			name:            "DebugLevel",
			level:           DebugLevel,
			paddedLevelText: "DEBUG  ", // 2 extra spaces
		},
		{
			name:            "TraceLevel",
			level:           TraceLevel,
			paddedLevelText: "TRACE  ", // 2 extra spaces
		},
		{
			name:            "InfoLevel",
			level:           InfoLevel,
			paddedLevelText: "INFO   ", // 3 extra spaces
		},
	}

	// We create a "default" TextFormatter to do a control test.
	// We also create a TextFormatter with PadLevelText, which is the parameter we want to do our most relevant assertions against.
	tfDefault := TextFormatter{ForceColors: true}
	tfWithPadding := TextFormatter{ForceColors: true, PadLevelText: true}

	for _, val := range params {
		t.Run(val.name, func(t *testing.T) {
			out, err := tfDefault.Format(&Entry{Level: val.level})
			if err != nil {
				t.Errorf("error formatting log entry: %s", err)
			}
			logLineDefault := string(out)

			out, err = tfWithPadding.Format(&Entry{Level: val.level})
			if err != nil {
				t.Errorf("error formatting log entry: %s", err)
			}
			logLineWithPadding := string(out)

			// Control: the level text should not be padded by default
			if val.paddedLevelText != "" && strings.Contains(logLineDefault, val.paddedLevelText) {
				t.Errorf("log line %q should not contain the padded level text %q by default", logLineDefault, val.paddedLevelText)
			}

			// Assertion: the level text should still contain the string representation of the level
			if !strings.Contains(strings.ToLower(logLineWithPadding), val.level.String()) {
				t.Errorf("log line %q should contain the level text %q when padding is enabled", logLineWithPadding, val.level.String())
			}

			// Assertion: the level text should be in its padded form now
			if val.paddedLevelText != "" && !strings.Contains(logLineWithPadding, val.paddedLevelText) {
				t.Errorf("log line %q should contain the padded level text %q when padding is enabled", logLineWithPadding, val.paddedLevelText)
			}
		})
	}
}

// TestDisableTimestampWithColoredOutput verifies that DisableTimestamp
// suppresses timestamps even when colored output is enabled.
func TestDisableTimestampWithColoredOutput(t *testing.T) {
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	tf := &TextFormatter{
		DisableTimestamp: true,
		ForceColors:      true,
		FullTimestamp:    true,
	}

	b, err := tf.Format(&Entry{Time: ts})
	require.NoError(t, err)
	assert.NotContains(t, string(b), ts.Format(time.RFC3339))
}

// TestNewlineBehavior verifies that colored formatting trims exactly one
// trailing newline to avoid adding an extra newline, consistent with the
// standard library log package.
//
// TODO(thaJeztah): consider escaping embedded newlines and other control characters to prevent malformed log records and log injection.
func TestNewlineBehavior(t *testing.T) {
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

func TestTextFormatterFieldMap(t *testing.T) {
	formatter := &TextFormatter{
		DisableColors: true,
		FieldMap: FieldMap{
			FieldKeyMsg:   "message",
			FieldKeyLevel: "somelevel",
			FieldKeyTime:  "timeywimey",
		},
	}

	entry := &Entry{
		Message: "oh hi",
		Level:   WarnLevel,
		Time:    time.Date(1981, time.February, 24, 4, 28, 3, 100, time.UTC),
		Data: Fields{
			"field1":     "f1",
			"message":    "messagefield",
			"somelevel":  "levelfield",
			"timeywimey": "timeywimeyfield",
		},
	}

	b, err := formatter.Format(entry)
	if err != nil {
		t.Fatal("Unable to format entry: ", err)
	}

	assert.Equal(t,
		`timeywimey="1981-02-24T04:28:03Z" `+
			`somelevel=warning `+
			`message="oh hi" `+
			`field1=f1 `+
			`fields.message=messagefield `+
			`fields.somelevel=levelfield `+
			`fields.timeywimey=timeywimeyfield`+"\n",
		string(b),
		"Formatted output doesn't respect FieldMap")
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

func TestCustomSorting(t *testing.T) {
	formatter := &TextFormatter{
		DisableColors: true,
		SortingFunc: func(keys []string) {
			slices.SortFunc(keys, func(a, b string) int {
				switch {
				case a == "prefix" && b != "prefix":
					return -1
				case b == "prefix" && a != "prefix":
					return 1
				default:
					return cmp.Compare(a, b)
				}
			})
		},
	}

	b, err := formatter.Format(&Entry{
		Message: "Testing custom sort function",
		Time:    time.Now(),
		Level:   InfoLevel,
		Data: Fields{
			"test":      "testvalue",
			"prefix":    "the application prefix",
			"blablabla": "blablabla",
		},
	})
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(string(b), "prefix="), "format output is %q", string(b))
}

// TestCustomSorting_FirstFormat tests that color and terminal settings
// are performed on the first message, and the message is properly
// formatted with default (fixedKeys) fields excluded.
//
// regression test for https://github.com/sirupsen/logrus/issues/1298
func TestCustomSorting_FirstFormat(t *testing.T) {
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

func TestTextEntryFieldValueError(t *testing.T) {
	t.Run("good value", func(t *testing.T) {
		var buf bytes.Buffer
		l := New()
		l.SetOutput(&buf)
		l.SetFormatter(&TextFormatter{DisableTimestamp: true, DisableColors: true})

		l.WithField("ok", "ok").Info("test")

		out := buf.String()
		if field := FieldKeyLogrusError + "="; strings.Contains(out, field) {
			t.Errorf(`Unexpected "logrus_error" field in log entry: %v`, out)
		}
		if field := `ok=ok`; !strings.Contains(out, field) {
			t.Errorf(`Expected log entry to contain "ok=ok": %v`, out)
		}
	})

	// If we dropped an unsupported field, the FieldKeyLogrusError should
	// contain a message that we did.
	t.Run("bad and good value", func(t *testing.T) {
		var buf bytes.Buffer
		l := New()
		l.SetOutput(&buf)
		l.SetFormatter(&TextFormatter{DisableTimestamp: true, DisableColors: true})

		l.WithField("func", func() {}).WithField("ok", "ok").Info("test")

		out := buf.String()
		if field := FieldKeyLogrusError + "="; !strings.Contains(out, field) {
			t.Errorf(`Expected log entry to contain a "logrus_error" field: %v`, out)
		}
		if field := `func=`; strings.Contains(out, field) {
			t.Errorf(`Expected "func" field to be removed from log entry: %v`, out)
		}
		if field := `ok=ok`; !strings.Contains(out, field) {
			t.Errorf(`Expected log entry to contain "ok=ok": %v`, out)
		}
	})

	// This is testing the current behavior; error is preserved, even if an
	// unsupported value was dropped and replaced with a supported value for
	// the same field.
	t.Run("replace bad value", func(t *testing.T) {
		var buf bytes.Buffer
		l := New()
		l.SetOutput(&buf)
		l.SetFormatter(&TextFormatter{DisableTimestamp: true, DisableColors: true})

		l.WithField("func", func() {}).WithField("ok", "ok").WithField("func", "not-a-func").Info("test")

		out := buf.String()
		if field := FieldKeyLogrusError + "="; !strings.Contains(out, field) {
			t.Errorf(`Expected log entry to contain a "logrus_error" field: %v`, out)
		}
		if field := `func=not-a-func`; !strings.Contains(out, field) {
			t.Errorf(`Expected log entry to contain "func=not-a-func": %v`, out)
		}
		if field := `ok=ok`; !strings.Contains(out, field) {
			t.Errorf(`Expected log entry to contain "ok=ok": %v`, out)
		}
	})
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

// A user field that clashes with a reserved key is renamed to "fields.<key>", so
// that the reserved key emitted by the formatter is never shadowed. That holds
// for "time", "msg", "level" and "logrus_error"; "func" and "file" must behave
// the same way when the caller is reported, otherwise the reserved key is
// emitted twice.
func TestTextFormatterCallerFieldClash(t *testing.T) {
	newEntry := func(data Fields) *Entry {
		return &Entry{
			Logger:  New(),
			Message: "hello",
			Level:   InfoLevel,
			Caller:  &runtime.Frame{Function: "pkg.Fn", File: "f.go", Line: 10},
			Data:    data,
		}
	}

	t.Run("reserved func and file keys are not emitted twice", func(t *testing.T) {
		f := &TextFormatter{DisableTimestamp: true, DisableColors: true}

		b, err := f.Format(newEntry(Fields{"func": "userfunc", "file": "userfile"}))
		require.NoError(t, err)

		assert.Equal(t,
			`level=info msg=hello func=pkg.Fn file="f.go:10" fields.file=userfile fields.func=userfunc`+"\n",
			string(b),
			"clashing func/file fields must be moved to fields.func/fields.file, not duplicated")
	})

	t.Run("clashing FieldMap keys are not emitted twice", func(t *testing.T) {
		f := &TextFormatter{
			DisableTimestamp: true,
			DisableColors:    true,
			FieldMap:         FieldMap{FieldKeyFunc: "@caller", FieldKeyFile: "@location"},
		}

		b, err := f.Format(newEntry(Fields{"@caller": "userfunc", "@location": "userfile"}))
		require.NoError(t, err)

		assert.Equal(t,
			`level=info msg=hello @caller=pkg.Fn @location="f.go:10" fields.@caller=userfunc fields.@location=userfile`+"\n",
			string(b),
			"clashing FieldMap keys must be moved to fields.*, not duplicated")
	})

	// CallerPrettyfier documents that returning an empty string removes the
	// corresponding key. A clashing user field must not resurrect it.
	t.Run("caller prettyfier can still remove the keys", func(t *testing.T) {
		f := &TextFormatter{
			DisableTimestamp: true,
			DisableColors:    true,
			CallerPrettyfier: func(*runtime.Frame) (string, string) { return "", "" },
		}

		b, err := f.Format(newEntry(Fields{"func": "userfunc", "file": "userfile"}))
		require.NoError(t, err)

		assert.Equal(t,
			`level=info msg=hello fields.file=userfile fields.func=userfunc`+"\n",
			string(b),
			"keys removed by CallerPrettyfier must not be emitted with empty values")
	})
}

// TestTextFormatterCallerFieldsWithoutCaller verifies that user-supplied
// caller fields are preserved when caller information is absent.
//
// Regression test for https://github.com/sirupsen/logrus/issues/852.
func TestTextFormatterCallerFieldsWithoutCaller(t *testing.T) {
	for _, colored := range []bool{false, true} {
		t.Run(fmt.Sprintf("colored=%t", colored), func(t *testing.T) {
			f := &TextFormatter{
				ForceColors:      colored,
				DisableColors:    !colored,
				DisableTimestamp: true,
			}
			b, err := f.Format(&Entry{
				Level:   InfoLevel,
				Message: "test",
				Data: Fields{
					"func": "userfunc",
					"file": "userfile",
				},
			})
			require.NoError(t, err)
			assert.Contains(t, string(b), "userfunc")
			assert.Contains(t, string(b), "userfile")
		})
	}
}

// TestTextFormatterQuotedValues verifies that quoting and escaping produce
// identical output regardless of the available buffer capacity.
func TestTextFormatterQuotedValues(t *testing.T) {
	f := TextFormatter{DisableColors: true, DisableTimestamp: true}

	for _, value := range []string{
		"short value",
		strings.Repeat("line\t\"\xff\n", 30),
	} {
		want := "level=info msg=" + strconv.Quote(value) + " detail=" + strconv.Quote(value) + "\n"

		for _, size := range []int{0, 256, len(want)} {
			for _, field := range []any{value, []byte(value), errors.New(value)} {
				t.Run(fmt.Sprintf("%T/len=%d/cap=%d", field, len(value), size), func(t *testing.T) {
					var buf bytes.Buffer
					buf.Grow(size)

					out, err := f.Format(&Entry{
						Level:   InfoLevel,
						Message: value,
						Buffer:  &buf,
						Data:    Fields{"detail": field},
					})
					require.NoError(t, err)
					assert.Equal(t, want, string(out))
				})
			}
		}
	}
}

func TestTextFormatterDisableTimestampPreservesUserTimeField(t *testing.T) {
	t.Run("plain output preserves user time field", func(t *testing.T) {
		tf := &TextFormatter{
			DisableTimestamp: true,
			DisableColors:    true,
		}

		entry := &Entry{
			Message: "event",
			Level:   InfoLevel,
			Data:    Fields{"time": "from application"},
		}

		b, err := tf.Format(entry)
		require.NoError(t, err)

		assert.Equal(t, "level=info msg=event time=\"from application\"\n", string(b))
	})

	t.Run("colored output preserves user time field", func(t *testing.T) {
		tf := &TextFormatter{
			DisableTimestamp: true,
			ForceColors:      true,
		}

		entry := &Entry{
			Message: "event",
			Level:   InfoLevel,
			Data:    Fields{"time": "from application"},
		}

		b, err := tf.Format(entry)
		require.NoError(t, err)

		assert.Contains(t, string(b), colorize(InfoLevel, "time")+`="from application"`)
		assert.NotContains(t, string(b), "fields.time")
		assert.NotContains(t, string(b), "[0000]")
	})

	t.Run("custom field map preserves mapped time key when timestamp disabled", func(t *testing.T) {
		tf := &TextFormatter{
			DisableTimestamp: true,
			DisableColors:    true,
			FieldMap: FieldMap{
				FieldKeyTime: "@timestamp",
			},
		}

		entry := &Entry{
			Message: "event",
			Level:   InfoLevel,
			Data: Fields{
				"@timestamp": "from application",
				"time":       "normal time",
			},
		}

		b, err := tf.Format(entry)
		require.NoError(t, err)

		assert.Equal(t, "level=info msg=event @timestamp=\"from application\" time=\"normal time\"\n", string(b))
	})

	t.Run("timestamp enabled still renames user time field to fields.time", func(t *testing.T) {
		tf := &TextFormatter{
			DisableTimestamp: false,
			DisableColors:    true,
			TimestampFormat:  "2006-01-02",
		}

		entry := &Entry{
			Message: "event",
			Level:   InfoLevel,
			Time:    time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC),
			Data:    Fields{"time": "from application"},
		}

		b, err := tf.Format(entry)
		require.NoError(t, err)

		assert.Equal(t, "time=2023-01-01 level=info msg=event fields.time=\"from application\"\n", string(b))
	})

	t.Run("custom sorting with timestamp disabled preserves user time field", func(t *testing.T) {
		tf := &TextFormatter{
			DisableTimestamp: true,
			DisableColors:    true,
			SortingFunc: func(keys []string) {
				slices.Sort(keys)
			},
		}

		entry := &Entry{
			Message: "event",
			Level:   InfoLevel,
			Data:    Fields{"time": "from application"},
		}

		b, err := tf.Format(entry)
		require.NoError(t, err)

		assert.Equal(t, "level=info msg=event time=\"from application\"\n", string(b))
	})
}
