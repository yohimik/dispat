// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"syscall"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecisionWaitLogsWarningRepeatsAndRecoveryAtTheirLevels(t *testing.T) {
	f := newDecisionWaitFixture(t, decisionWaitTestBound, &unstoredDecisionPersist{})
	cause := syscall.EIO
	claim := f.failOnce(t, unstoredDecisionPeer, cause)
	f.clock.Advance(decisionWaitTestTick)
	f.failOnce(t, unstoredDecisionPeer, cause)
	f.assertOpen(t, decisionWaitTestOneWait)

	opened := f.lines(t, decisionWaitOpenedLogMessage)
	require.Len(t, opened, 1)
	assert.Equal(t, zerolog.LevelWarnValue, opened[0][zerolog.LevelFieldName])
	require.Equal(t, claim.Task, opened[0][ChoreographyTaskLogField])
	require.Equal(t, string(decisionWaitKindClaim), opened[0][decisionWaitKindLogField])
	require.Contains(t, opened[0][zerolog.ErrorFieldName], cause.Error())

	repeated := f.lines(t, decisionWaitRepeatedLogMessage)
	require.Len(t, repeated, 1)
	require.Equal(t, zerolog.LevelDebugValue, repeated[0][zerolog.LevelFieldName])
	require.Equal(t, float64(2), repeated[0][decisionWaitFailuresLogField])

	receipt, err := f.broker.AcceptClaim(t.Context(), claim)
	require.NoError(t, err)
	require.True(t, receipt.Accepted)
	f.assertOpen(t, decisionWaitNoneOpen)
	f.waits.isReplay = true
	_, err = f.broker.AcceptClaim(t.Context(), claim)
	require.NoError(t, err)

	recovered := f.lines(t, decisionWaitClosedLogMessage)
	require.Len(t, recovered, 1)
	assert.Equal(t, zerolog.LevelInfoValue, recovered[0][zerolog.LevelFieldName])
	require.Equal(t, claim.Task, recovered[0][ChoreographyTaskLogField])
	require.Equal(t, string(decisionWaitKindClaim), recovered[0][decisionWaitKindLogField])
	require.Equal(t, float64(2), recovered[0][decisionWaitFailuresLogField])
}

func TestSettlementRepairLogsTaskAndKindOnceAtInfo(t *testing.T) {
	policy := &brokerErrorsPolicy{applyErr: brokerErrorsCause}
	f := repeatedSettlementNoClaimPending(t, policy)
	var buffer bytes.Buffer
	logs := &unstoredDecisionFixture{logs: &buffer}
	f.broker.log = zerolog.New(&buffer).Level(zerolog.InfoLevel)
	const message = "repaired broker state from the signed settlement"
	ctx, task := t.Context(), f.spec.Task

	require.ErrorIs(t, f.broker.SettleNoClaimFailure(ctx, task, repeatedSettlementFailed), brokerErrorsCause)
	require.Empty(t, logs.lines(t, message))
	landed, err := f.persist.LedgerHead(ctx)
	require.NoError(t, err)
	policy.applyErr = nil
	require.NoError(t, f.broker.SettleNoClaimFailure(ctx, task, repeatedSettlementFailed))
	require.NoError(t, f.broker.SettleNoClaimFailure(ctx, task, repeatedSettlementFailed))

	after, err := f.persist.LedgerHead(ctx)
	require.NoError(t, err)
	require.Equal(t, landed, after)
	events := logs.lines(t, message)
	require.Len(t, events, 1)
	require.Equal(t, zerolog.LevelInfoValue, events[0][zerolog.LevelFieldName])
	require.Equal(t, task, events[0][ChoreographyTaskLogField])
	require.Equal(t, string(ChoreographyNoClaimPackageSettled), events[0]["settlementKind"])
}

func TestNoClaimExpiryErrorLogsOriginalDeadlineAndLivenessCutoff(t *testing.T) {
	for _, tc := range []struct {
		name      string
		lateStart bool
	}{
		{name: "original deadline applies"},
		{name: "liveness extends original deadline", lateStart: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, _ := newChoreographyElapsedAdmissionFixture(t)
			clk, window := silentNodeFixtureClock(t, s.persist)
			if tc.lateStart {
				clk.Advance(window)
			} else {
				clk.Advance(-window)
			}
			broker := recoverSilentNodeFixture(t, s.persist, clk)
			var buffer bytes.Buffer
			logs := &unstoredDecisionFixture{logs: &buffer}
			broker.log = zerolog.New(&buffer).Level(zerolog.ErrorLevel)
			cutoff := clk.Now().Add(window)
			task := s.graph.spec.Task

			clk.Advance(window - time.Nanosecond)
			disposition := choreographyNoClaimDispositionDeadlineFuture
			if tc.lateStart {
				disposition = choreographyNoClaimDispositionEligible
			}
			requireNoClaimDisposition(t, broker.ExpireUnclaimed(t.Context(), task), disposition)
			require.Empty(t, logs.lines(t, choreographyNoClaimExpiredMessage))
			// A later observer still reports the cutoff that applied.
			clk.Advance(window)
			require.NoError(t, broker.ExpireUnclaimed(t.Context(), task))
			events := logs.lines(t, choreographyNoClaimExpiredMessage)
			require.Len(t, events, 1)
			require.Equal(t, zerolog.LevelErrorValue, events[0][zerolog.LevelFieldName])
			require.Equal(t, task, events[0][ChoreographyTaskLogField])
			require.Equal(t, broker.admissionDeadlineUTC, events[0][ChoreographyDeadlineLogField])
			require.Equal(t, cutoff.UTC().Format(choreographyAdmissionTimeFormat), events[0]["livenessCutoff"])
		})
	}
}

func TestClaimHeldAheadLogsItsReleaseAndChargeTransferAtDebug(t *testing.T) {
	for _, tc := range []struct {
		name      string
		release   string
		eventText string
	}{
		{name: "ahead claim ends", release: "d", eventText: "released claim held ahead"},
		{name: "running claim ends", release: "a", eventText: "moved the claim held ahead onto the node's capacity"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newClaimAheadFixture(t, true)
			claims := make(map[string]string)
			for _, task := range []string{"a", "b", "d"} {
				receipt := f.claim(t, task)
				require.True(t, receipt.Accepted)
				claims[task] = receipt.OID
			}
			var buffer bytes.Buffer
			logs := &unstoredDecisionFixture{logs: &buffer}
			f.broker.log = zerolog.New(&buffer).Level(zerolog.DebugLevel)

			f.broker.mu.Lock()
			f.broker.releaseNodeClaimLocked("node-a", f.broker.tasks[tc.release], claims[tc.release])
			f.broker.releaseNodeClaimLocked("node-a", f.broker.tasks["b"], claims["b"])
			f.broker.mu.Unlock()
			events := logs.lines(t, tc.eventText)
			require.Len(t, events, 1)
			require.Equal(t, zerolog.LevelDebugValue, events[0][zerolog.LevelFieldName])
			require.Equal(t, "d", events[0][ChoreographyTaskLogField])
			require.Equal(t, "node-a", events[0]["worker"])
			require.Equal(t, tc.release, events[0]["releasedTask"])
		})
	}
}
