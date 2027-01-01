package logrus

import "testing"

// ReplaceBufferPool replaces the default buffer pool for the duration
// of the test. Tests using this helper must not run in parallel.
func ReplaceBufferPool(t *testing.T, pool BufferPool) {
	t.Helper()

	previous := bufferPool
	SetBufferPool(pool)
	t.Cleanup(func() {
		SetBufferPool(previous)
	})
}

// ReplaceStandardLogger replaces the standard logger for the duration
// of the test. Tests using this helper must not run in parallel.
func ReplaceStandardLogger(t *testing.T, logger *Logger) {
	t.Helper()

	previous := std
	std = logger
	t.Cleanup(func() {
		std = previous
	})
}
