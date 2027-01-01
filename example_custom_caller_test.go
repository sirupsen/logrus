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

// callerHook adds caller information to selected log levels.
type callerHook struct{}

func (callerHook) Levels() []logrus.Level {
	return []logrus.Level{
		logrus.PanicLevel,
		logrus.FatalLevel,
		logrus.ErrorLevel,
		logrus.WarnLevel,
	}
}

func (callerHook) Fire(entry *logrus.Entry) error {
	if entry.Caller != nil {
		return nil
	}

	var pcs [32]uintptr
	n := runtime.Callers(2, pcs[:])
	frames := runtime.CallersFrames(pcs[:n])

	for {
		frame, more := frames.Next()
		// Skip frames belonging to Logrus itself.
		if frame.Function != "" &&
			!strings.HasPrefix(frame.Function, "github.com/sirupsen/logrus.") {
			entry.Caller = &frame
			return nil
		}
		if !more {
			return nil
		}
	}
}

// ExampleHook_caller demonstrates how to enable caller reporting
// for selected log levels without enabling it for all messages.
func ExampleHook_caller() {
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
	l.AddHook(callerHook{})

	l.Info("without caller")
	l.Warn("with caller")

	// Output:
	// {"level":"info","msg":"without caller"}
	// {"file":"example_custom_caller_test.go","func":"ExampleHook_caller","level":"warning","msg":"with caller"}
}
