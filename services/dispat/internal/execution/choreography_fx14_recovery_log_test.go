// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"syscall"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func TestDecisionWaitLogsInfoOnlyWhenTheWholeWarningIsResolved(t *testing.T) {
	f := newDecisionWaitFixture(t, decisionWaitTestBound, &unstoredDecisionPersist{})
	key := decisionWaitKey{task: f.spec.Task, kind: decisionWaitKindClaim}
	cause := syscall.EIO
	older := decisionFailure{ctx: t.Context(), key: key, node: unstoredDecisionPeer, err: cause,
		ledgerSequence: decisionReplayFirstLedgerSequence}
	f.broker.noteDecisionFailure(older)
	f.clock.Advance(decisionWaitTestTick)
	newer := older
	newer.ledgerSequence = decisionReplaySecondLedgerSequence
	f.broker.noteDecisionFailure(newer)

	f.broker.closeDecisionWait(key, decisionWaitResolution{ledgerSequence: newer.ledgerSequence, hasLedger: true})
	f.assertOpen(t, decisionWaitTestOneWait)
	require.Empty(t, f.lines(t, decisionWaitClosedLogMessage))
	progress := f.lines(t, "a stored decision resolved part of the wait")
	require.Len(t, progress, 1)
	require.Equal(t, zerolog.LevelDebugValue, progress[0][zerolog.LevelFieldName])

	f.broker.closeDecisionWait(key, decisionWaitResolution{ledgerSequence: newer.ledgerSequence + 1, hasLedger: true})
	f.assertOpen(t, decisionWaitNoneOpen)
	opened := f.lines(t, decisionWaitOpenedLogMessage)
	require.Len(t, opened, 1)
	require.Equal(t, zerolog.LevelWarnValue, opened[0][zerolog.LevelFieldName])
	recovered := f.lines(t, decisionWaitClosedLogMessage)
	require.Len(t, recovered, 1)
	require.Equal(t, zerolog.LevelInfoValue, recovered[0][zerolog.LevelFieldName])
}

func TestSettlementTransportRepairLogsOnlyAfterExactConfirmation(t *testing.T) {
	const message = "confirmed the signed settlement after a failed push response"
	for _, tc := range []struct {
		name      string
		loseReply bool
		unread    bool
		readback  string
	}{
		{name: "healthy"},
		{name: "confirmed by exact readback", loseReply: true, readback: "immediate"},
		{name: "confirmed on later signed read", loseReply: true, unread: true, readback: "indexed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := repeatedSettlementNoClaimPending(t, preparedBrokerPolicy{})
			mailbox := f.persist.opts.Mailbox
			var buffer bytes.Buffer
			logs := &unstoredDecisionFixture{logs: &buffer}
			mailbox.log = zerolog.New(&buffer).Level(zerolog.InfoLevel)
			probe := &settlementUnreadPush{transportx: mailbox.remote, ledgerBranch: f.persist.opts.Ledger.Branch,
				unreadable: tc.unread}
			if tc.loseReply {
				mailbox.remote = probe
			}
			ctx, task := t.Context(), f.spec.Task
			if tc.unread {
				require.ErrorIs(t, f.broker.SettleNoClaimFailure(ctx, task, repeatedSettlementFailed), errChoreographyAtomicUnresolved)
				require.Empty(t, logs.lines(t, message))
				require.NotNil(t, f.persist.pending)
				probe.unreadable = false
				probe.wrongRef = f.spec.Branch
				require.ErrorIs(t, f.broker.SettleNoClaimFailure(ctx, task, repeatedSettlementFailed), errChoreographyAtomicUnresolved)
				require.Positive(t, probe.mismatches)
				require.Empty(t, logs.lines(t, message))
				require.NotNil(t, f.persist.pending)
				probe.wrongRef = ""
			}
			require.NoError(t, f.broker.SettleNoClaimFailure(ctx, task, repeatedSettlementFailed))
			require.NoError(t, f.broker.SettleNoClaimFailure(ctx, task, repeatedSettlementFailed))
			require.Nil(t, f.persist.pending)
			events := logs.lines(t, message)
			if !tc.loseReply {
				require.Empty(t, events)
				return
			}
			require.Equal(t, 1, probe.pushes)
			require.Len(t, events, 1)
			require.Equal(t, zerolog.LevelInfoValue, events[0][zerolog.LevelFieldName])
			require.Equal(t, task, events[0][ChoreographyTaskLogField])
			require.Equal(t, string(ChoreographyNoClaimPackageSettled), events[0]["settlementKind"])
			require.Equal(t, tc.readback, events[0]["readback"])
		})
	}
}
