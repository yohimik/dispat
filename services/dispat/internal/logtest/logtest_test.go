// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package logtest

import (
	"bytes"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/logger"
)

func TestCaptureWritesEveryLevelAsJSONLines(t *testing.T) {
	var out bytes.Buffer
	log := Capture(&out)
	log.Trace("traced", logger.Int("n", 1))
	log.Error("failed", logger.Err(errors.New("boom")))

	lines := Lines(t, out.String())
	require.Len(t, lines, 2)
	assert.Equal(t, map[string]any{"level": "trace", "n": float64(1), "message": "traced"}, lines[0])
	assert.Equal(t, map[string]any{"level": "error", "error": "boom", "message": "failed"}, lines[1])
}

func TestCaptureAtDropsLowerLevels(t *testing.T) {
	var out bytes.Buffer
	log := CaptureAt(&out, logger.LevelInfo)
	assert.False(t, log.IsEnabled(logger.LevelDebug))
	log.Debug("hidden")
	log.Info("shown")
	lines := Lines(t, out.String())
	require.Len(t, lines, 1)
	assert.Equal(t, "shown", lines[0]["message"])
}

func TestSilentEnablesNothing(t *testing.T) {
	log := Silent()
	assert.False(t, log.IsEnabled(logger.LevelFatal))
	log.Error("hidden")
}
