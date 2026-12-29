// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"io"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/logger"
)

func TestGitLoggerDisabledLevelsDoNotAllocate(t *testing.T) {
	var writerless zerolog.Logger
	sinks := []zerolog.Logger{zerolog.New(io.Discard).Level(zerolog.InfoLevel), writerless.Level(zerolog.TraceLevel)}
	const allocationProbeRuns = 100
	for _, sink := range sinks {
		for _, level := range []logger.Level{logger.LevelTrace, logger.LevelDebug} {
			require.False(t, gitLogger(sink, level).IsEnabled(level))
			require.Zero(t, testing.AllocsPerRun(allocationProbeRuns, func() {
				gitLogger(sink, level).IsEnabled(level)
			}))
		}
	}
}
