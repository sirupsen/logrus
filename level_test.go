package logrus_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
)

var levelTests = []struct {
	name  string
	level logrus.Level
}{
	{name: "panic", level: logrus.PanicLevel},
	{name: "fatal", level: logrus.FatalLevel},
	{name: "error", level: logrus.ErrorLevel},
	{name: "warning", level: logrus.WarnLevel},
	{name: "info", level: logrus.InfoLevel},
	{name: "debug", level: logrus.DebugLevel},
	{name: "trace", level: logrus.TraceLevel},
}

// TestAllLevels verifies that the test table covers all supported levels.
func TestAllLevels(t *testing.T) {
	levels := make([]logrus.Level, 0, len(levelTests))
	for _, tc := range levelTests {
		levels = append(levels, tc.level)
	}
	require.ElementsMatch(t, logrus.AllLevels, levels)
}

// TestLevelJSONEncoding verifies that levels are encoded as their
// canonical names rather than their numeric values.
func TestLevelJSONEncoding(t *testing.T) {
	for _, tc := range levelTests {
		t.Run(tc.name, func(t *testing.T) {
			b, err := json.Marshal(tc.level)
			require.NoError(t, err)
			require.JSONEq(t, `"`+tc.name+`"`, string(b))

			var level logrus.Level
			require.NoError(t, json.Unmarshal(b, &level))
			require.Equal(t, tc.level, level)
		})
	}
}

func TestLevelString(t *testing.T) {
	for _, tc := range levelTests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.name, tc.level.String())
		})
	}

	t.Run("invalid", func(t *testing.T) {
		require.Equal(t, "unknown", logrus.Level(32000).String())
	})
}

// TestLevelUnmarshalText verifies that unmarshaling accepts the same
// level names as ParseLevel and leaves the receiver unchanged on error.
func TestLevelUnmarshalText(t *testing.T) {
	for _, tc := range levelTests {
		for _, name := range []string{tc.name, strings.ToUpper(tc.name)} {
			t.Run(name, func(t *testing.T) {
				var level logrus.Level
				require.NoError(t, level.UnmarshalText([]byte(name)))
				require.Equal(t, tc.level, level)
			})
		}
	}

	for _, name := range []string{"warn", "WARN"} {
		t.Run(name, func(t *testing.T) {
			var level logrus.Level
			require.NoError(t, level.UnmarshalText([]byte(name)))
			require.Equal(t, logrus.WarnLevel, level)
		})
	}

	t.Run("invalid", func(t *testing.T) {
		level := logrus.InfoLevel
		err := level.UnmarshalText([]byte("invalid"))
		require.EqualError(t, err, `not a valid logrus Level: "invalid"`)
		require.Equal(t, logrus.InfoLevel, level)
	})
}

func TestLevelMarshalText(t *testing.T) {
	for _, tc := range levelTests {
		t.Run(tc.name, func(t *testing.T) {
			b, err := tc.level.MarshalText()
			require.NoError(t, err)
			require.Equal(t, tc.name, string(b))
		})
	}

	t.Run("invalid", func(t *testing.T) {
		b, err := logrus.Level(32000).MarshalText()
		require.EqualError(t, err, "not a valid logrus level 32000")
		require.Nil(t, b)
	})
}

// TestParseLevel verifies that level names are case-insensitive
// and that both "warn" and "warning" are accepted.
func TestParseLevel(t *testing.T) {
	for _, tc := range levelTests {
		for _, name := range []string{tc.name, strings.ToUpper(tc.name)} {
			t.Run(name, func(t *testing.T) {
				level, err := logrus.ParseLevel(name)
				require.NoError(t, err)
				require.Equal(t, tc.level, level)
			})
		}
	}

	for _, name := range []string{"warn", "WARN"} {
		t.Run(name, func(t *testing.T) {
			level, err := logrus.ParseLevel(name)
			require.NoError(t, err)
			require.Equal(t, logrus.WarnLevel, level)
		})
	}

	t.Run("invalid", func(t *testing.T) {
		_, err := logrus.ParseLevel("invalid")
		require.EqualError(t, err, `not a valid logrus Level: "invalid"`)
	})
}
