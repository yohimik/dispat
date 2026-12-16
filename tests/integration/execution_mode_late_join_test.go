// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, distribution modes: CCME §28.8 vector 41 in interpretation and
// hybrid, on the compiled late-join fixture.

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	executionModeRunJoinedMessage   = "choreographer joined run"
	executionModeRunJoinedLateField = "late"
	executionModePlanDerivedMessage = "plan independently derived"
	executionModeClaimProposed      = "claim proposed"
	executionModeLineAbsent         = -1
)

// executionModeLineIndex is the position of the first line with this message,
// or executionModeLineAbsent.
func executionModeLineIndex(events []harness.Event, message string) int {
	return slices.IndexFunc(events, func(event harness.Event) bool { return event.Str("message") == message })
}

// TestExecutionLateWorkerJoinsActiveReleaseInEachMode: in interpretation and
// in hybrid, a preauthorized late choreographer absent from the first
// roster joins after a first-only build has started, finishes the existing
// worker-only task while the first node's slot is held, adds no task ref and
// pushes no canonical task ref. It reports the run as joined late in that
// mode, and in interpretation it derives the plan itself before it proposes
// a claim.
func TestExecutionLateWorkerJoinsActiveReleaseInEachMode(t *testing.T) {
	skipDistributedModeOnWindows(t)
	for _, mode := range executionModeNamesAfterCompilation {
		t.Run(mode, func(t *testing.T) {
			events := executionEvents(executionLateWorkerJoinsActiveRelease(t, mode))
			joined := executionModeLineIndex(events, executionModeRunJoinedMessage)
			require.NotEqual(t, executionModeLineAbsent, joined, "the late node reports the run it joined")
			require.Equal(t, mode, events[joined].Str(executionModeLogField))
			require.Equal(t, true, events[joined][executionModeRunJoinedLateField], "it joined late")
			proposed := executionModeLineIndex(events, executionModeClaimProposed)
			require.NotEqual(t, executionModeLineAbsent, proposed, "the late node proposed its claim")
			derived := executionModeLineIndex(events, executionModePlanDerivedMessage)
			if mode != executionInterpretationModeName {
				require.Equal(t, executionModeLineAbsent, derived, "a %s node runs compiled descriptors", mode)
				return
			}
			require.NotEqual(t, executionModeLineAbsent, derived, "the interpreting node derived the plan")
			require.Less(t, derived, proposed, "it derived the plan before it proposed a claim")
		})
	}
}

// TestExecutionLateWorkerDeadlineSignsNoClaimInEachMode: in interpretation
// and in hybrid, a worker-only task whose only eligible node can never be
// admitted reaches signed no-claim finality at the admission deadline while
// unrelated first-node work still runs; the decision fabricates no command
// result, no worker command runs, and the release fails.
func TestExecutionLateWorkerDeadlineSignsNoClaimInEachMode(t *testing.T) {
	skipDistributedModeOnWindows(t)
	for _, mode := range executionModeNamesAfterCompilation {
		t.Run(mode, func(t *testing.T) {
			executionLateWorkerDeadlineSignsNoClaim(t, mode)
		})
	}
}
