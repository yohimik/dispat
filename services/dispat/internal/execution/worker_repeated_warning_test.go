// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const repeatedWarningTestPolls = 12

// TestRepeatedWarningsAreLoggedOncePerCauseAndInterval: the first warning of
// a subject is logged, its identical repeats are counted instead, a new
// cause is logged at once, and the same cause again after the interval, each
// naming how many were left out.
func TestRepeatedWarningsAreLoggedOncePerCauseAndInterval(t *testing.T) {
	var warnings repeatedWarnings
	start := time.Unix(0, 0)

	isLogged, suppressed := warnings.admit("api:build", "unreadable", start)
	assert.True(t, isLogged)
	assert.Zero(t, suppressed)
	for poll := 1; poll <= 3; poll++ {
		isLogged, suppressed = warnings.admit("api:build", "unreadable", start.Add(time.Duration(poll)*minimumPollInterval))
		assert.False(t, isLogged)
		assert.Equal(t, poll, suppressed)
	}
	isLogged, _ = warnings.admit("cli:build", "unreadable", start)
	assert.True(t, isLogged, "another subject is its own")
	isLogged, suppressed = warnings.admit("api:build", "journal locked", start.Add(time.Second))
	assert.True(t, isLogged, "a changed cause is logged at once")
	assert.Equal(t, 3, suppressed)
	isLogged, suppressed = warnings.admit("api:build", "journal locked", start.Add(time.Second+workerRepeatedWarningInterval))
	assert.True(t, isLogged, "a persisting cause is logged again after the interval")
	assert.Zero(t, suppressed)
}

// TestPersistingSelectionFailureWarnsOncePerTaskAndCause: a pinned read that
// keeps failing on every poll is one warning, not one per poll.
func TestPersistingSelectionFailureWarnsOncePerTaskAndCause(t *testing.T) {
	fixture := newCompiledRefreshFixture(t)
	var logs bytes.Buffer
	fixture.worker.Log = zerolog.New(&logs)
	cause := errors.New("pinned object unreadable")
	fixture.run.interpreted = &InterpretedRun{
		PrepareReady: func(context.Context, InterpretedReadyInput) (InterpretedReadyFrame, error) {
			return InterpretedReadyFrame{}, cause
		},
	}
	for range repeatedWarningTestPolls {
		_, err := fixture.worker.pickCompiledTasks(t.Context(), fixture.run)
		require.NoError(t, err)
	}
	warnings := strings.Count(logs.String(), compiledSelectionRetryMessage)
	assert.Equal(t, 2, warnings, "one warning for each of the two ready tasks, not one per poll: %s", logs.String())
}
