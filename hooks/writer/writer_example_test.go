package writer_test

import (
	"bytes"
	"fmt"
	"io"

	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/writer"
)

// ExampleHook demonstrates how to route log messages to different
// writers based on their severity, such as sending warnings and errors
// to stderr and informational and diagnostic messages to stdout.
func ExampleHook() {
	// Use buffers instead of os.Stdout and os.Stderr for this example.
	var stdout, stderr bytes.Buffer

	logger := logrus.New()
	logger.SetFormatter(&logrus.TextFormatter{
		DisableTimestamp: true,
		DisableColors:    true,
	})
	logger.SetLevel(logrus.TraceLevel)

	// Discard the default output; hooks handle log delivery.
	logger.SetOutput(io.Discard)

	// Send warnings and more severe messages to stderr.
	logger.AddHook(&writer.Hook{
		Writer: &stderr,
		LogLevels: []logrus.Level{
			logrus.PanicLevel,
			logrus.FatalLevel,
			logrus.ErrorLevel,
			logrus.WarnLevel,
		},
	})

	// Send informational and diagnostic messages to stdout.
	logger.AddHook(&writer.Hook{
		Writer: &stdout,
		LogLevels: []logrus.Level{
			logrus.InfoLevel,
			logrus.DebugLevel,
			logrus.TraceLevel,
		},
	})

	logger.Trace("trace message")
	logger.Debug("debug message")
	logger.Info("normal operation")
	logger.Warn("something went wrong")

	fmt.Print("stdout: ", stdout.String())
	fmt.Print("stderr: ", stderr.String())

	// Output:
	// stdout: level=trace msg="trace message"
	// level=debug msg="debug message"
	// level=info msg="normal operation"
	// stderr: level=warning msg="something went wrong"
}
