package logrus

import "testing"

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
