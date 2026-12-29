package logrus_test

import (
	"os"
	"path"
	"runtime"
	"strings"

	"github.com/sirupsen/logrus"
)

// withCallerAt returns a copy of the entry with caller information
// obtained from the given stack depth. A skip of zero identifies
// the caller of withCallerAt.
func withCallerAt(entry *logrus.Entry, skip int) *logrus.Entry {
	var pcs [1]uintptr
	if runtime.Callers(skip+2, pcs[:]) == 0 {
		return entry
	}

	frame, _ := runtime.CallersFrames(pcs[:]).Next()
	entry = entry.Dup()
	entry.Caller = &frame
	return entry
}

// ExampleEntry_customCaller demonstrates how logging wrappers can
// attribute log messages to their caller instead of the wrapper itself.
func ExampleEntry_customCaller() {
	l := logrus.New()
	l.Out = os.Stdout
	l.Formatter = &logrus.JSONFormatter{
		DisableTimestamp: true,
		CallerPrettyfier: func(f *runtime.Frame) (string, string) {
			s := strings.Split(f.Function, ".")
			funcname := s[len(s)-1]
			_, filename := path.Split(f.File)
			return funcname, filename
		},
	}

	log := func(msg string) {
		withCallerAt(logrus.NewEntry(l), 1).Info(msg)
	}
	log("example of custom caller")

	// Output:
	// {"file":"example_custom_caller_test.go","func":"ExampleEntry_customCaller","level":"info","msg":"example of custom caller"}
}

func ExampleJSONFormatter_CallerPrettyfier() {
	l := logrus.New()
	l.SetReportCaller(true)
	l.Out = os.Stdout
	l.Formatter = &logrus.JSONFormatter{
		DisableTimestamp: true,
		CallerPrettyfier: func(f *runtime.Frame) (string, string) {
			s := strings.Split(f.Function, ".")
			funcname := s[len(s)-1]
			_, filename := path.Split(f.File)
			return funcname, filename
		},
	}
	l.Info("example of custom format caller")
	// Output:
	// {"file":"example_custom_caller_test.go","func":"ExampleJSONFormatter_CallerPrettyfier","level":"info","msg":"example of custom format caller"}
}
