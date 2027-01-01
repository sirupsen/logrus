package writer_test

import (
	"bytes"
	"io"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/writer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestHookLevelRouting verifies that entries are sent to all matching
// writers and that unregistered levels are ignored.
func TestHookLevelRouting(t *testing.T) {
	var a, b bytes.Buffer

	logger := logrus.New()
	logger.SetLevel(logrus.TraceLevel)
	logger.SetOutput(io.Discard)
	logger.SetFormatter(&logrus.TextFormatter{
		DisableTimestamp: true,
		DisableColors:    true,
	})

	logger.AddHook(&writer.Hook{
		Writer: &a,
		LogLevels: []logrus.Level{
			logrus.PanicLevel,
			logrus.FatalLevel,
			logrus.ErrorLevel,
			logrus.WarnLevel,
		},
	})
	logger.AddHook(&writer.Hook{
		Writer: &b,
		LogLevels: []logrus.Level{
			logrus.WarnLevel,
			logrus.InfoLevel,
			logrus.DebugLevel,
		},
	})

	tests := []struct {
		level logrus.Level
		wantA string
		wantB string
	}{
		{level: logrus.PanicLevel, wantA: "level=panic msg=test\n"},
		{level: logrus.FatalLevel, wantA: "level=fatal msg=test\n"},
		{level: logrus.ErrorLevel, wantA: "level=error msg=test\n"},
		{level: logrus.WarnLevel, wantA: "level=warning msg=test\n", wantB: "level=warning msg=test\n"},
		{level: logrus.InfoLevel, wantB: "level=info msg=test\n"},
		{level: logrus.DebugLevel, wantB: "level=debug msg=test\n"},
		{level: logrus.TraceLevel},
	}

	for _, tc := range tests {
		t.Run(tc.level.String(), func(t *testing.T) {
			a.Reset()
			b.Reset()

			logger.Log(tc.level, "test")

			assert.Equal(t, tc.wantA, a.String())
			assert.Equal(t, tc.wantB, b.String())
		})
	}
}

type shortWriter struct {
	err error
}

func (w shortWriter) Write(p []byte) (int, error) {
	return len(p) - 1, w.err
}

// TestHookReportsShortWrite verifies that short writes without an error
// are reported as [io.ErrShortWrite], and that underlying writer errors
// are preserved.
//
// Regression test for https://github.com/sirupsen/logrus/issues/1595.
func TestHookReportsShortWrite(t *testing.T) {
	log := logrus.New()

	t.Run("without error", func(t *testing.T) {
		hook := &writer.Hook{Writer: shortWriter{}}
		err := hook.Fire(log.WithField("key", "value"))
		assert.ErrorIs(t, err, io.ErrShortWrite)
	})

	t.Run("with error", func(t *testing.T) {
		hook := &writer.Hook{Writer: shortWriter{err: io.ErrClosedPipe}}
		err := hook.Fire(log.WithField("key", "value"))
		assert.ErrorIs(t, err, io.ErrClosedPipe)
	})
}

// TestHookReportsFormatError verifies that formatting errors are
// returned without writing to the destination.
func TestHookReportsFormatError(t *testing.T) {
	var buf bytes.Buffer

	logger := logrus.New()
	logger.SetFormatter(&logrus.JSONFormatter{})

	hook := &writer.Hook{Writer: &buf}
	err := hook.Fire(logger.WithField("unsupported", make(chan int)))

	require.Error(t, err)
	assert.Empty(t, buf.String())
}
