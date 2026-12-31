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

func TestDifferentLevelsGoToDifferentWriters(t *testing.T) {
	var a, b bytes.Buffer

	log := logrus.New()
	log.SetFormatter(&logrus.TextFormatter{
		DisableTimestamp: true,
		DisableColors:    true,
	})
	log.SetOutput(io.Discard) // Send all logs to nowhere by default

	log.AddHook(&writer.Hook{
		Writer: &a,
		LogLevels: []logrus.Level{
			logrus.WarnLevel,
		},
	})
	log.AddHook(&writer.Hook{ // Send info and debug logs to stdout
		Writer: &b,
		LogLevels: []logrus.Level{
			logrus.InfoLevel,
		},
	})
	log.Warn("send to a")
	log.Info("send to b")

	assert.Equal(t, "level=warning msg=\"send to a\"\n", a.String())
	assert.Equal(t, "level=info msg=\"send to b\"\n", b.String())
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
