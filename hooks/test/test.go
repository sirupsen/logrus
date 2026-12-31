// Package test is used for testing logrus.
// It provides a simple hooks which register logged messages.
package test

import (
	"io"
	"maps"
	"slices"
	"sync"

	"github.com/sirupsen/logrus"
)

// Hook is a hook designed for dealing with logs in test scenarios.
type Hook struct {
	// Entries is an array of all entries that have been received by this hook.
	// For safe access, use the AllEntries() method, rather than reading this
	// value directly.
	Entries []logrus.Entry
	mu      sync.RWMutex
}

var _ logrus.Hook = (*Hook)(nil)

// NewGlobal installs a test hook for the global logger.
func NewGlobal() *Hook {
	hook := new(Hook)
	logrus.AddHook(hook)

	return hook
}

// NewLocal installs a test hook for a given local logger.
func NewLocal(logger *logrus.Logger) *Hook {
	hook := new(Hook)
	logger.AddHook(hook)

	return hook
}

// NewNullLogger creates a discarding logger and installs the test hook.
func NewNullLogger() (*logrus.Logger, *Hook) {
	logger := logrus.New()
	logger.Out = io.Discard

	return logger, NewLocal(logger)
}

func (t *Hook) Fire(e *logrus.Entry) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Entries = append(t.Entries, *e)
	return nil
}

func (t *Hook) Levels() []logrus.Level {
	return logrus.AllLevels
}

// LastEntry returns a shallow copy of the last entry that was logged,
// or nil if no entries have been logged. The Data map is also copied,
// but its values are not deep-copied.
func (t *Hook) LastEntry() *logrus.Entry {
	t.mu.RLock()
	defer t.mu.RUnlock()
	i := len(t.Entries) - 1
	if i < 0 {
		return nil
	}
	entry := t.Entries[i]
	entry.Data = maps.Clone(entry.Data)
	return &entry
}

// AllEntries returns shallow copies of all entries that were logged.
// The Data maps are also copied, but their values are not deep-copied.
func (t *Hook) AllEntries() []*logrus.Entry {
	t.mu.RLock()
	defer t.mu.RUnlock()

	copies := slices.Clone(t.Entries)
	entries := make([]*logrus.Entry, len(copies))
	for i := range copies {
		copies[i].Data = maps.Clone(copies[i].Data)
		entries[i] = &copies[i]
	}
	return entries
}

// Reset removes all Entries from this test hook.
func (t *Hook) Reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Entries = make([]logrus.Entry, 0)
}
