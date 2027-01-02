package logrus_test

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"log"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sirupsen/logrus"
)

func ExampleLogger_Writer_httpServer() {
	logger := logrus.New()
	w := logger.Writer()
	defer w.Close()

	srv := http.Server{
		// create a stdlib log.Logger that writes to
		// logrus.Logger.
		ErrorLog: log.New(w, "", 0),
	}

	if err := srv.ListenAndServe(); err != nil {
		logger.Fatal(err)
	}
}

func ExampleLogger_Writer_stdlib() {
	logger := logrus.New()
	logger.Formatter = &logrus.JSONFormatter{}

	// Use logrus for standard log output
	// Note that `log` here references stdlib's log
	// Not logrus imported under the name `log`.
	log.SetOutput(logger.Writer())
}

type bufferWithMu struct {
	buf *bytes.Buffer
	mu  sync.RWMutex
}

func (b *bufferWithMu) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *bufferWithMu) Read(p []byte) (int, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.buf.Read(p)
}

func (b *bufferWithMu) String() string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.buf.String()
}

// TestWriterLevels verifies that writers log at the expected level
// and preserve fields from the originating entry.
func TestWriterLevels(t *testing.T) {
	tests := []struct {
		doc    string
		level  logrus.Level
		writer func(*logrus.Logger) *io.PipeWriter
		fields logrus.Fields
	}{
		{
			doc:   "logger/default",
			level: logrus.InfoLevel,
			writer: func(l *logrus.Logger) *io.PipeWriter {
				return l.Writer()
			},
			fields: logrus.Fields{},
		},
		{
			doc:   "entry/default",
			level: logrus.InfoLevel,
			writer: func(l *logrus.Logger) *io.PipeWriter {
				return l.WithField("foo", "bar").Writer()
			},
			fields: logrus.Fields{"foo": "bar"},
		},
	}

	for _, level := range logrus.AllLevels {
		if level == logrus.PanicLevel || level == logrus.FatalLevel {
			// Fatal and panic levels terminate execution in the scanner
			// goroutine and require separate tests.
			continue
		}
		tests = append(tests,
			struct {
				doc    string
				level  logrus.Level
				writer func(*logrus.Logger) *io.PipeWriter
				fields logrus.Fields
			}{
				doc:   "entry/" + level.String(),
				level: level,
				writer: func(l *logrus.Logger) *io.PipeWriter {
					return l.WithField("foo", "bar").WriterLevel(level)
				},
				fields: logrus.Fields{"foo": "bar"},
			},
		)
	}

	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			logger, hook := test.NewNullLogger()
			logger.SetLevel(logrus.TraceLevel)

			writer := tc.writer(logger)
			defer func() { _ = writer.Close() }()

			_, err := io.WriteString(writer, "hello\n")
			require.NoError(t, err)
			require.NoError(t, writer.Close())

			require.Eventually(t, func() bool { return len(hook.AllEntries()) == 1 }, 5*time.Second, 10*time.Millisecond)

			entry := hook.LastEntry()
			assert.Equal(t, tc.level, entry.Level)
			assert.Equal(t, "hello", entry.Message)
			assert.Equal(t, tc.fields, entry.Data)
		})
	}
}

// TestWriterError verifies that errors reading from the pipe are logged.
func TestWriterError(t *testing.T) {
	logger, hook := test.NewNullLogger()
	writer := logger.Writer()
	defer func() { _ = writer.Close() }()

	require.NoError(t, writer.CloseWithError(errors.New("test error")))
	require.Eventually(t, func() bool { return len(hook.AllEntries()) == 1 }, 5*time.Second, 10*time.Millisecond)

	entry := hook.LastEntry()
	require.NotNil(t, entry)
	assert.Equal(t, logrus.ErrorLevel, entry.Level)
	assert.Equal(t, "Error while reading from Writer: test error", entry.Message)
}

func TestWriterSplitNewlines(t *testing.T) {
	const line = "bar\nfoo\n"

	for _, tc := range []struct {
		name  string
		count int
	}{
		{
			name:  "short write",
			count: 1,
		},
		{
			// Regression test for https://github.com/sirupsen/logrus/issues/1628.
			name:  "write exceeding scanner buffer",
			count: bufio.MaxScanTokenSize/len(line) + 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			buf := &bufferWithMu{
				buf: bytes.NewBuffer(nil),
			}

			logger := logrus.New()
			logger.Formatter = &logrus.TextFormatter{
				DisableColors:    true,
				DisableTimestamp: true,
			}
			logger.SetOutput(buf)
			writer := logger.Writer()
			defer func() { _ = writer.Close() }()

			_, err := writer.Write([]byte(strings.Repeat(line, tc.count)))
			require.NoError(t, err)
			require.NoError(t, writer.Close())

			// The writer processes input asynchronously and may still be
			// logging entries after the pipe is closed.
			require.Eventually(t, func() bool {
				lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
				return len(lines) == tc.count*2
			}, 5*time.Second, 10*time.Millisecond)
		})
	}
}

// TestWriterSplitsMax64KB verifies that oversized lines are split into
// chunks of at most 64 KiB, independently of write boundaries.
func TestWriterSplitsMax64KB(t *testing.T) {
	buf := &bufferWithMu{
		buf: bytes.NewBuffer(nil),
	}
	logger := logrus.New()
	logger.Formatter = &logrus.TextFormatter{
		DisableColors:    true,
		DisableTimestamp: true,
	}
	logger.SetOutput(buf)
	writer := logger.Writer()
	defer func() { _ = writer.Close() }()

	// write more than 64KB
	const bigWriteLen = bufio.MaxScanTokenSize + 100
	output := bytes.Repeat([]byte("A"), bigWriteLen)

	for range 3 {
		n, err := writer.Write(output)
		require.NoError(t, err, "writer.Write failed")
		assert.Equal(t, bigWriteLen, n, "bytes written")
	}
	require.NoError(t, writer.Close())

	// The writer processes input asynchronously and may still be
	// logging entries after the pipe is closed.
	//
	// Expect three full 64 KiB chunks and one partial chunk.
	require.Eventually(t, func() bool {
		lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
		return len(lines) == 4
	}, 5*time.Second, 10*time.Millisecond)
}

// TestWriterSplitsOversizedLines verifies that oversized lines are split
// without losing data or cutting UTF-8 encodings in half.
func TestWriterSplitsOversizedLines(t *testing.T) {
	const chunkSize = bufio.MaxScanTokenSize

	tests := []struct {
		doc    string
		writes []string
		want   []string
	}{
		{
			doc:    "ASCII",
			writes: []string{strings.Repeat("A", chunkSize) + strings.Repeat("B", 100) + "\n"},
			want:   []string{strings.Repeat("A", chunkSize), strings.Repeat("B", 100)},
		},
		{
			doc:    "two-byte rune",
			writes: []string{strings.Repeat("A", chunkSize-1) + "é" + strings.Repeat("B", 100) + "\n"},
			want:   []string{strings.Repeat("A", chunkSize-1), "é" + strings.Repeat("B", 100)},
		},
		{
			doc:    "three-byte rune",
			writes: []string{strings.Repeat("A", chunkSize-2) + "€" + strings.Repeat("B", 100) + "\n"},
			want:   []string{strings.Repeat("A", chunkSize-2), "€" + strings.Repeat("B", 100)},
		},
		{
			doc:    "four-byte rune",
			writes: []string{strings.Repeat("A", chunkSize-3) + "😀" + strings.Repeat("B", 100) + "\n"},
			want:   []string{strings.Repeat("A", chunkSize-3), "😀" + strings.Repeat("B", 100)},
		},
		{
			doc:    "rune ends at boundary",
			writes: []string{strings.Repeat("A", chunkSize-4) + "😀" + strings.Repeat("B", 100) + "\n"},
			want:   []string{strings.Repeat("A", chunkSize-4) + "😀", strings.Repeat("B", 100)},
		},
		{
			doc:    "invalid byte at boundary",
			writes: []string{strings.Repeat("A", chunkSize-1) + "\xff" + strings.Repeat("B", 100) + "\n"},
			want:   []string{strings.Repeat("A", chunkSize-1) + "\xff", strings.Repeat("B", 100)},
		},
		{
			doc:    "stray continuation bytes at boundary",
			writes: []string{strings.Repeat("A", chunkSize-4) + "\x80\x80\x80\x80" + strings.Repeat("B", 100) + "\n"},
			want:   []string{strings.Repeat("A", chunkSize-4) + "\x80\x80\x80\x80", strings.Repeat("B", 100)},
		},
		{
			// Regression test for https://github.com/sirupsen/logrus/pull/1681.
			doc:    "newline at boundary",
			writes: []string{strings.Repeat("A", chunkSize) + "\n"},
			want:   []string{strings.Repeat("A", chunkSize)},
		},
		{
			doc:    "CRLF at boundary",
			writes: []string{strings.Repeat("A", chunkSize) + "\r\n"},
			want:   []string{strings.Repeat("A", chunkSize)},
		},
		{
			doc:    "rune ends at boundary before newline",
			writes: []string{strings.Repeat("A", chunkSize-4) + "😀\n"},
			want:   []string{strings.Repeat("A", chunkSize-4) + "😀"},
		},
		{
			doc:    "split CRLF at boundary",
			writes: []string{strings.Repeat("A", chunkSize), "\r", "\n"},
			want:   []string{strings.Repeat("A", chunkSize)},
		},
		{
			doc:    "blank line after chunk",
			writes: []string{strings.Repeat("A", chunkSize) + "\n\n"},
			want:   []string{strings.Repeat("A", chunkSize), ""},
		},
		{
			doc:    "blank line after partial chunk",
			writes: []string{strings.Repeat("A", chunkSize) + "end\n\n"},
			want:   []string{strings.Repeat("A", chunkSize), "end", ""},
		},
		{
			doc:    "ordinary blank lines",
			writes: []string{"\n\r\n"},
			want:   []string{"", ""},
		},
	}

	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			buf := &bufferWithMu{
				buf: bytes.NewBuffer(nil),
			}
			logger := logrus.New()
			logger.Formatter = &logrus.TextFormatter{
				DisableColors:    true,
				DisableQuote:     true, // Disable quoting to compare the original message bytes.
				DisableTimestamp: true,
			}
			logger.SetOutput(buf)
			writer := logger.Writer()
			defer func() { _ = writer.Close() }()

			for _, part := range tc.writes {
				n, err := io.WriteString(writer, part)
				require.NoError(t, err)
				assert.Equal(t, len(part), n)
			}
			_, err := io.WriteString(writer, "done\n")
			require.NoError(t, err)

			var want string
			for _, msg := range tc.want {
				if msg == "" {
					want += "level=info\n"
				} else {
					want += "level=info msg=" + msg + "\n"
				}
			}
			want += "level=info msg=done\n"

			require.Eventually(t, func() bool {
				return strings.HasSuffix(buf.String(), "level=info msg=done\n")
			}, 5*time.Second, 10*time.Millisecond)
			require.NoError(t, writer.Close())

			// Avoid assert.Equal because its string diff cannot handle lines exceeding bufio.MaxScanTokenSize.
			//
			// nolint:testifylint
			assert.True(t, want == buf.String(), "unexpected log output")
		})
	}
}

// TestWriterFatalGoexit verifies that the pipe is closed when a custom
// ExitFunc terminates the scanner goroutine using [runtime.Goexit].
//
// Regression test for https://github.com/sirupsen/logrus/issues/1629.
func TestWriterFatalGoexit(t *testing.T) {
	logger := logrus.New()
	logger.SetOutput(io.Discard)

	exited := make(chan struct{})
	logger.ExitFunc = func(int) {
		defer close(exited)
		runtime.Goexit()
	}

	writer := logger.WriterLevel(logrus.FatalLevel)
	defer func() { _ = writer.Close() }()

	_, err := writer.Write([]byte("fatal\n"))
	require.NoError(t, err)

	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for ExitFunc")
	}

	done := make(chan error, 1)
	go func() {
		_, err := writer.Write([]byte("another line\n"))
		done <- err
	}()

	select {
	case err := <-done:
		require.ErrorIs(t, err, io.ErrClosedPipe)
	case <-time.After(5 * time.Second):
		t.Fatal("write blocked after scanner goroutine exited")
	}
}
