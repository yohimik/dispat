// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, distribution modes: CCME §28.8 vectors 48 to 50 (cancellation
// finality) in interpretation and hybrid, on the compiled cancellation
// fixtures.

import "testing"

// TestExecutionModeCancelBeforeCommandStartsNothing (vector 48): in
// interpretation and in hybrid, a release interrupted while the peer's
// accepted pickup is not yet confirmed signs Cancel before the command
// could start; the peer never starts the command, retains a cancelled
// pickup outcome, acknowledges, and the first node signs the decision.
func TestExecutionModeCancelBeforeCommandStartsNothing(t *testing.T) {
	skipDistributedModeOnWindows(t)
	for _, mode := range executionModeNamesAfterCompilation {
		t.Run(mode, func(t *testing.T) { executionCancelledBeforeWorkerCommand(t, mode) })
	}
}

// TestExecutionModeInterruptCancelsRemoteTask (vector 49): in
// interpretation and in hybrid, a release interrupted while the peer's
// command runs signs Cancel, receives Ack only after the command stopped
// and signs the decision; the command started once, no failure hook or
// publication ran, and the peer keeps serving.
func TestExecutionModeInterruptCancelsRemoteTask(t *testing.T) {
	skipDistributedModeOnWindows(t)
	for _, mode := range executionModeNamesAfterCompilation {
		t.Run(mode, func(t *testing.T) { executionInterruptCancelsRemoteTask(t, mode) })
	}
}

// TestExecutionModeWithdrawalBeatsLateResult (vector 50): in interpretation
// and in hybrid, the peer's finished Result is held while the first node
// signs Cancel; the late Result cannot win, the peer acknowledges, its
// immutable outcome stays as evidence, the build is not offered again,
// nothing is published and the lock is released.
func TestExecutionModeWithdrawalBeatsLateResult(t *testing.T) {
	skipDistributedModeOnWindows(t)
	for _, mode := range executionModeNamesAfterCompilation {
		t.Run(mode, func(t *testing.T) { executionWithdrawalBeatsResult(t, mode) })
	}
}

// TestExecutionModeTaskTimeoutCancelsAndSettlesAttempts (vector 51): in
// interpretation and in hybrid, with uncertain-attempt retry asserted and
// three total attempts, each accepted attempt of a build that outlives its
// task deadline gets Cancel and its exact Ack before the next attempt, the
// task gets one failed decision, no command of another package runs twice,
// the package is not published and the lock is given back.
func TestExecutionModeTaskTimeoutCancelsAndSettlesAttempts(t *testing.T) {
	skipDistributedModeOnWindows(t)
	for _, mode := range executionModeNamesAfterCompilation {
		t.Run(mode, func(t *testing.T) { executionTaskTimeoutCancelsAndSettles(t, mode) })
	}
}
