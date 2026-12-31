package logrus_test

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	. "github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
)

// hookFunc implements Hook by calling a function for all log levels.
type hookFunc func(*Entry) error

func (h hookFunc) Levels() []Level         { return AllLevels }
func (h hookFunc) Fire(entry *Entry) error { return h(entry) }

// leveledHook restricts a hookFunc to the specified log levels.
type leveledHook struct {
	hookFunc
	levels []Level
}

func (h leveledHook) Levels() []Level { return h.levels }

// recordingFormatter records the number of calls and a shallow copy
// of the last formatted entry's data. It returns the raw message as bytes.
type recordingFormatter struct {
	calls     int
	entryData Fields
}

func (f *recordingFormatter) Format(entry *Entry) ([]byte, error) {
	f.calls++
	f.entryData = maps.Clone(entry.Data)
	return []byte(entry.Message), nil
}

// TestHookFires verifies that a registered hook is invoked when logging.
func TestHookFires(t *testing.T) {
	logger, hook := test.NewNullLogger()
	assert.Empty(t, hook.AllEntries())
	logger.Print("test")
	assert.Len(t, hook.AllEntries(), 1)
}

// TestHookCanModifyEntry verifies that modifications made by a hook
// are preserved when the entry is passed to the formatter.
func TestHookCanModifyEntry(t *testing.T) {
	formatter := &recordingFormatter{}
	logger := New()
	logger.SetOutput(discardWriter{io.Discard})
	logger.SetFormatter(formatter)
	logger.AddHook(hookFunc(func(entry *Entry) error {
		entry.Data["wow"] = "whale"
		return nil
	}))

	logger.WithField("wow", "elephant").Print("test")

	assert.Equal(t, 1, formatter.calls)
	assert.Equal(t, Fields{"wow": "whale"}, formatter.entryData)
}

// TestHookFireMultiple verifies that multiple hooks are fired
// and that entry modifications are visible to subsequent hooks
// and the formatter.
func TestHookFireMultiple(t *testing.T) {
	formatter := &recordingFormatter{}

	logger := New()
	logger.SetOutput(discardWriter{io.Discard})
	logger.SetFormatter(formatter)
	logger.AddHook(hookFunc(func(entry *Entry) error {
		entry.Data["wow"] = "whale"
		return nil
	}))

	var calls int
	logger.AddHook(hookFunc(func(entry *Entry) error {
		calls++
		assert.Equal(t, Fields{"wow": "whale"}, entry.Data)
		return nil
	}))

	logger.WithField("wow", "elephant").Print("test")

	assert.Equal(t, 1, calls)
	assert.Equal(t, 1, formatter.calls)
	assert.Equal(t, Fields{"wow": "whale"}, formatter.entryData)
}

// TestHookEntryIsPristine tests that each log gets a pristine copy of Entry,
// and changes from modifying hooks are not persisted.
//
// Regression test for https://github.com/sirupsen/logrus/issues/795
func TestHookEntryIsPristine(t *testing.T) {
	formatter := &recordingFormatter{}

	l := New()
	l.SetOutput(discardWriter{io.Discard})
	l.SetFormatter(formatter)

	var calls int
	l.AddHook(leveledHook{
		levels: []Level{InfoLevel},
		hookFunc: func(entry *Entry) error {
			calls++
			entry.Data["wow"] = "whale"
			return nil
		},
	})

	// Initial message should have a pristine copy of Entry.
	l.Error("first")
	assert.Zero(t, calls)
	assert.Equal(t, 1, formatter.calls)
	require.Empty(t, formatter.entryData)

	// Info message modifies data through the hook.
	l.Info("second")
	assert.Equal(t, 1, calls)
	assert.Equal(t, 2, formatter.calls)
	require.Equal(t, Fields{"wow": "whale"}, formatter.entryData)

	// Should have a pristine copy of Entry.
	l.Error("third")
	assert.Equal(t, 1, calls)
	assert.Equal(t, 3, formatter.calls)
	require.Empty(t, formatter.entryData)
}

// TestHookLevels verifies that hooks only fire for their registered levels.
func TestHookLevels(t *testing.T) {
	hook := &test.Hook{}

	logger := New()
	logger.SetOutput(io.Discard)
	logger.AddHook(leveledHook{
		levels:   []Level{ErrorLevel},
		hookFunc: hook.Fire,
	})

	logger.Info("test")
	assert.Empty(t, hook.AllEntries())

	logger.Error("test")
	assert.Len(t, hook.AllEntries(), 1)
}

// TestHookAddRace checks for races when adding a hook concurrently
// with logging. The hook may or may not fire, depending on whether
// it was added before the message was logged.
func TestHookAddRace(t *testing.T) {
	logger := New()
	logger.SetOutput(io.Discard)

	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		logger.AddHook(new(test.Hook))
	}()
	go func() {
		defer wg.Done()
		logger.Error("test")
	}()
	wg.Wait()

	// The message may have been logged before the hook was added,
	// so we cannot assert whether the hook fired.
}

// TestHookAddGlobalRace checks for races when registering hooks
// and logging concurrently through the standard logger.
func TestHookAddGlobalRace(t *testing.T) {
	// Test modifies the standard-logger; restore it afterward.
	stdLogger := StandardLogger()
	oldOut := stdLogger.Out
	oldHooks := stdLogger.ReplaceHooks(make(LevelHooks))
	t.Cleanup(func() {
		stdLogger.SetOutput(oldOut)
		stdLogger.ReplaceHooks(oldHooks)
	})
	stdLogger.SetOutput(io.Discard)

	for i := range 3 {
		testname := fmt.Sprintf("Test %d", i)
		t.Run(testname, func(t *testing.T) {
			t.Parallel()

			_ = test.NewGlobal()
			Info(testname)
		})
	}
}

// TestHookModifyEntryRace verifies that hooks can modify entry data
// safely while the same entry is used concurrently for logging and
// deriving new entries.
func TestHookModifyEntryRace(t *testing.T) {
	logger := New()
	logger.SetOutput(io.Discard)
	logger.AddHook(hookFunc(func(entry *Entry) error {
		entry.Data["wow"] = "whale"
		return nil
	}))
	entry := logger.WithField("context", "clue")

	var (
		wg    sync.WaitGroup
		mtx   sync.Mutex
		start bool
	)

	cond := sync.NewCond(&mtx)

	wg.Add(100)

	for range 50 {
		go func() {
			cond.L.Lock()
			for !start {
				cond.Wait()
			}
			cond.L.Unlock()
			for range 100 {
				entry.Info("info")
			}
			wg.Done()
		}()
	}

	for range 50 {
		go func() {
			cond.L.Lock()
			for !start {
				cond.Wait()
			}
			cond.L.Unlock()
			for range 100 {
				entry.WithField("another field", "with some data").Info("info")
			}
			wg.Done()
		}()
	}

	cond.L.Lock()
	start = true
	cond.L.Unlock()
	cond.Broadcast()
	wg.Wait()
}

// TestLevelHooksFireOrder verifies that hooks are fired in the
// order in which they were registered.
func TestLevelHooksFireOrder(t *testing.T) {
	var checkers []string
	h := LevelHooks{}

	for _, name := range []string{"first hook", "second hook", "third hook"} {
		h.Add(hookFunc(func(*Entry) error {
			checkers = append(checkers, name)
			return nil
		}))
	}
	require.NoError(t, h.Fire(InfoLevel, &Entry{}))
	require.Equal(t, []string{"first hook", "second hook", "third hook"}, checkers)
}

// TestLevelHooksFireError verifies that hook errors are propagated.
func TestLevelHooksFireError(t *testing.T) {
	want := errors.New("hook failed")

	hooks := make(LevelHooks)
	hooks.Add(hookFunc(func(*Entry) error {
		return want
	}))

	require.ErrorIs(t, hooks.Fire(InfoLevel, &Entry{}), want)
}
