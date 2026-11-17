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
		"zero-time": `unexpected key "time": a Handler should ignore a zero Record.Time`,

		// The handler flattens groups into dot-separated keys ("G.c"),
		// whereas slogtest expects groups to be represented as nested maps.
		"groups":                    `missing group "G": a Handler should handle Group attributes`,
		"WithGroup":                 `missing group "G": a Handler should handle the WithGroup method`,
		"multi-With":                `missing group "G": a Handler should handle multiple WithGroup and WithAttr calls`,
		"empty-group-record":        `missing group "G": a Handler should not output groups if there are no attributes`,
		"nested-empty-group-record": `missing group "G": a Handler should not output nested groups if there are no attributes`, // Go 1.25+
		"resolve-groups":            `missing group "G": a Handler should call Resolve on attribute values in groups`,
		"resolve-WithAttrs-groups":  `missing group "G": a Handler should call Resolve on attribute values in groups from WithAttrs`,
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
		return m
	}

	slogtest.Run(t, newHandler, result)
}
