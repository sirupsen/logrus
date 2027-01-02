package logrus_test

import (
	"bytes"
	"fmt"
	"io"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
)

type benchStringer string

func (s benchStringer) String() string { return string(s) }

type benchFormatter string

func (s benchFormatter) String() string { return string(s) }

func (s benchFormatter) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, string(s))
}

var numericFields = logrus.Fields{
	"i":   int(42),
	"i64": int64(-1234567890),
	"u":   uint(99),
	"u64": uint64(18446744073709551615),
	"f32": float32(3.1415927),
	"f64": float64(-1.2345e6),
}

var boolFields = logrus.Fields{
	"t":   true,
	"f":   false,
	"x":   true,
	"y":   false,
	"yes": true,
	"no":  false,
}

var stringerFields = logrus.Fields{
	"s1": benchStringer("alpha"),
	"s2": benchStringer("beta"),
	"s3": benchStringer("gamma-delta"), // includes '-' (still unquoted)
	"s4": benchStringer("needs quote"), // includes space -> quoted path
	"s5": benchStringer(`needs "quote"`),
	"s6": benchStringer(`needs 'quote'`),
}

var formatterFields = logrus.Fields{
	"s1": benchFormatter("alpha"),
	"s2": benchFormatter("beta"),
	"s3": benchFormatter("gamma-delta"),
	"s4": benchFormatter("needs quote"),
	"s5": benchFormatter(`needs "quote"`),
	"s6": benchFormatter(`needs 'quote'`),
}

var structFields = logrus.Fields{
	"foo": struct{ Value string }{"bar"},
	"baz": struct{ Value int }{42},
}

// smallFields is a small size data set for benchmarking
var smallFields = logrus.Fields{
	"foo":   "bar",
	"baz":   "qux",
	"one":   "two",
	"three": "four",
}

// largeFields is a large size data set for benchmarking
var largeFields = logrus.Fields{
	"foo":       "bar",
	"baz":       "qux",
	"one":       "two",
	"three":     "four",
	"five":      "six",
	"seven":     "eight",
	"nine":      "ten",
	"eleven":    "twelve",
	"thirteen":  "fourteen",
	"fifteen":   "sixteen",
	"seventeen": "eighteen",
	"nineteen":  "twenty",
	"a":         "b",
	"c":         "d",
	"e":         "f",
	"g":         "h",
	"i":         "j",
	"k":         "l",
	"m":         "n",
	"o":         "p",
	"q":         "r",
	"s":         "t",
	"u":         "v",
	"w":         "x",
	"y":         "z",
	"this":      "will",
	"make":      "thirty",
	"entries":   "yeah",
}

var errorFields = logrus.Fields{
	"foo": fmt.Errorf("bar"),
	"baz": fmt.Errorf("qux"),
}

// collisionFields contains a user field that conflicts with a reserved field.
var collisionFields = logrus.Fields{
	"level": "custom",
	"foo":   "bar",
	"baz":   "qux",
}

// nestedCollisionFields contains conflicting fields that require
// repeated prefixing to preserve all user-provided values.
var nestedCollisionFields = logrus.Fields{
	"level":               "custom",
	"fields.level":        "existing",
	"fields.fields.level": "nested",
}

func BenchmarkFormatter(b *testing.B) {
	for _, tc := range []struct {
		name      string
		formatter logrus.Formatter
		fields    logrus.Fields
	}{
		{
			name:      "text/empty",
			formatter: &logrus.TextFormatter{DisableColors: true},
			fields:    logrus.Fields{},
		},
		{
			name:      "text/one_string",
			formatter: &logrus.TextFormatter{DisableColors: true},
			fields:    logrus.Fields{"foo": "bar"},
		},
		{
			name:      "text/one_numeric",
			formatter: &logrus.TextFormatter{DisableColors: true},
			fields:    logrus.Fields{"i": int(42)},
		},
		{
			name:      "text/one_bool",
			formatter: &logrus.TextFormatter{DisableColors: true},
			fields:    logrus.Fields{"t": true},
		},
		{
			name:      "text/numeric",
			formatter: &logrus.TextFormatter{DisableColors: true},
			fields:    numericFields,
		},
		{
			name:      "text/bool",
			formatter: &logrus.TextFormatter{DisableColors: true},
			fields:    boolFields,
		},
		{
			name:      "text/stringer",
			formatter: &logrus.TextFormatter{DisableColors: true},
			fields:    stringerFields,
		},
		{
			name:      "text/custom_formatter",
			formatter: &logrus.TextFormatter{DisableColors: true},
			fields:    formatterFields,
		},
		{
			name:      "text/struct",
			formatter: &logrus.TextFormatter{DisableColors: true},
			fields:    structFields,
		},
		{
			name:      "text/error",
			formatter: &logrus.TextFormatter{DisableColors: true},
			fields:    errorFields,
		},
		{
			name:      "text/small",
			formatter: &logrus.TextFormatter{DisableColors: true},
			fields:    smallFields,
		},
		{
			name:      "text/large",
			formatter: &logrus.TextFormatter{DisableColors: true},
			fields:    largeFields,
		},
		{
			name:      "text/collision",
			formatter: &logrus.TextFormatter{DisableColors: true},
			fields:    collisionFields,
		},
		{
			name:      "text/nested_collision",
			formatter: &logrus.TextFormatter{DisableColors: true},
			fields:    nestedCollisionFields,
		},
		{
			name: "text/custom_sort/small",
			formatter: &logrus.TextFormatter{
				DisableColors: true,
				SortingFunc:   slices.Sort[[]string, string],
			},
			fields: smallFields,
		},
		{
			name: "text/custom_sort/large",
			formatter: &logrus.TextFormatter{
				DisableColors: true,
				SortingFunc:   slices.Sort[[]string, string],
			},
			fields: largeFields,
		},
		{
			name:      "text/colored/small",
			formatter: &logrus.TextFormatter{ForceColors: true},
			fields:    smallFields,
		},
		{
			name:      "text/colored/large",
			formatter: &logrus.TextFormatter{ForceColors: true},
			fields:    largeFields,
		},
		{
			name: "text/colored/custom_sort/small",
			formatter: &logrus.TextFormatter{
				ForceColors: true,
				SortingFunc: slices.Sort[[]string, string],
			},
			fields: smallFields,
		},
		{
			name: "text/colored/custom_sort/large",
			formatter: &logrus.TextFormatter{
				ForceColors: true,
				SortingFunc: slices.Sort[[]string, string],
			},
			fields: largeFields,
		},
		{
			name:      "json/small",
			formatter: &logrus.JSONFormatter{},
			fields:    smallFields,
		},
		{
			name:      "json/large",
			formatter: &logrus.JSONFormatter{},
			fields:    largeFields,
		},
		{
			name:      "json/collision",
			formatter: &logrus.JSONFormatter{},
			fields:    collisionFields,
		},
		{
			name:      "json/nested_collision",
			formatter: &logrus.JSONFormatter{},
			fields:    nestedCollisionFields,
		},
	} {
		b.Run(tc.name, func(b *testing.B) {
			benchmarkFormat(b, tc.formatter, &logrus.Entry{
				Time:    time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
				Level:   logrus.InfoLevel,
				Message: "message",
				Data:    tc.fields,
				Logger:  logrus.New(),
				Buffer:  &bytes.Buffer{},
			})
		})
	}
}

// BenchmarkFormatter_TextQuoting measures quoting overhead for messages
// and byte fields, with and without reuse of the output buffer.
func BenchmarkFormatter_TextQuoting(b *testing.B) {
	long := strings.Repeat("upstream request failed: connection reset by peer; ", 8)

	for _, tc := range []struct {
		name   string
		msg    string
		fields logrus.Fields
	}{
		{name: "short", msg: "request failed"},
		{name: "long", msg: long},
		{name: "escaped", msg: strings.Repeat("key=\"value\"\n", 32)},
		{name: "short_bytes", fields: logrus.Fields{"detail": []byte("request failed")}},
		{name: "long_bytes", fields: logrus.Fields{"detail": []byte(long)}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			for _, reuse := range []bool{false, true} {
				name := "fresh"
				if reuse {
					name = "reused"
				}

				b.Run(name, func(b *testing.B) {
					f := &logrus.TextFormatter{
						DisableColors:    true,
						DisableTimestamp: true,
					}
					entry := &logrus.Entry{
						Level:   logrus.InfoLevel,
						Message: tc.msg,
						Data:    tc.fields,
					}
					if reuse {
						entry.Buffer = &bytes.Buffer{}
					}
					benchmarkFormat(b, f, entry)
				})
			}
		})
	}
}

func benchmarkFormat(b *testing.B, formatter logrus.Formatter, entry *logrus.Entry) {
	// Warm once to determine output size and validate.
	d, err := formatter.Format(entry)
	if err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(d)))

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if entry.Buffer != nil {
			entry.Buffer.Reset()
		}
		d, err = formatter.Format(entry)
		if err != nil {
			b.Fatal(err)
		}
	}
	runtime.KeepAlive(d)
}
