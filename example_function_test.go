package logrus_test

import (
	"io"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
)

func TestLogger_LogFn(t *testing.T) {
	log := logrus.New()
	log.SetOutput(io.Discard)
	log.SetFormatter(&logrus.JSONFormatter{})
	log.SetLevel(logrus.WarnLevel)

	notCalled := 0
	disabledFn := func() []any {
		notCalled++
		return []any{
			"Hello",
		}
	}
	log.InfoFn(disabledFn)
	assert.Equal(t, 0, notCalled)

	// PrintFn logs at InfoLevel, so it must be skipped like InfoFn.
	log.PrintFn(disabledFn)
	assert.Equal(t, 0, notCalled)

	called := 0
	log.ErrorFn(func() []any {
		called++
		return []any{
			"Oopsi",
		}
	})
	assert.Equal(t, 1, called)
}
