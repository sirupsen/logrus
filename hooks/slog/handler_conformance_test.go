// TinyGo currently (v0.45.0) doesn't support `runtime.Caller`;
// https://tinygo.org/docs/reference/lang-support/stdlib/#logslog
//
// The testing/slogtest package panics during initialization, so a build
// constraint is needed instead of t.Skip.
//
//go:build !tinygo

package slog_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"path"
	"strings"
	"testing"
	"testing/slogtest"

	"github.com/sirupsen/logrus"
	lslog "github.com/sirupsen/logrus/hooks/slog"
	"github.com/stretchr/testify/require"
)

// TestHandler_Conformance runs the standard library's [slogtest] suite
// against the Logrus slog handler, skipping known incompatibilities.
func TestHandler_Conformance(t *testing.T) {
	// Known failing test cases and their reported failures.
	exceptions := map[string]string{
		// Logrus replaces a zero Record.Time with time.Now().
		//
		// FIXME: Preserve zero Record.Time and omit the timestamp without changing Logrus's default behavior of using time.Now() for a zero Entry.Time.
		"zero-time": `unexpected key "time": a Handler should ignore a zero Record.Time`,
	}

	var buf bytes.Buffer

	newHandler := func(t *testing.T) slog.Handler {
		if reason, ok := exceptions[path.Base(t.Name())]; ok {
			t.Skip("known failure: " + reason)
		}
		buf.Reset()
		l := logrus.New()
		l.SetOutput(&buf)
		l.SetFormatter(&logrus.JSONFormatter{})
		return lslog.NewHandler(l, nil)
	}

	result := func(t *testing.T) map[string]any {
		var m map[string]any
		require.NoError(t, json.Unmarshal(buf.Bytes(), &m), "output: %q", buf.Bytes())

		// The handler flattens groups into dot-separated keys ("G.c"), whereas
		// slogtest expects groups to be represented as nested maps. Reconstruct
		// the groups for assertions, e.g.:
		//
		//	{"a":"b","G.c":"d"} -> {"a":"b","G":{"c":"d"}}
		//
		// This assumes the test cases do not use literal dots in attribute or
		// group names.
		normalized := make(map[string]any, len(m))
		for key, value := range m {
			dst := normalized
			parts := strings.Split(key, ".")
			for i, part := range parts[:len(parts)-1] {
				prefix := strings.Join(parts[:i+1], ".")
				require.NotContains(t, m, prefix, "conflicting group for key %q", key)

				if _, ok := dst[part]; !ok {
					dst[part] = make(map[string]any)
				}
				dst = dst[part].(map[string]any)
			}
			dst[parts[len(parts)-1]] = value
		}
		return normalized
	}

	slogtest.Run(t, newHandler, result)
}
