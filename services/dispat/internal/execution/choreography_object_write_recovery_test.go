//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	choreographyObjectWriteFaultText     = "local Git object write was refused"
	choreographyObjectWriteAckID         = "ack-after-object-store-recovers"
	choreographyObjectWriteLocalTaskID   = "core:prepare"
	choreographyObjectWriteLocalPackage  = "core"
	choreographyObjectWriteShortPackSize = 1
	choreographyObjectWriteTempBlocker   = "pack-directory-unavailable"
)

func refuseChoreographyMessageWrite(t *testing.T, mailbox *GitMailbox) func() {
	t.Helper()
	git, err := exec.LookPath("git")
	require.NoError(t, err)
	dir := t.TempDir()
	shim := fmt.Sprintf(`#!/bin/sh
case " $* " in
  *' unpack-objects '*) printf '%%s\n' %q >&2; exit 1 ;;
esac
exec %q "$@"
`, choreographyObjectWriteFaultText, git)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "git"), []byte(shim), 0o755))
	path := os.Getenv("PATH")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+path)
	// A handle without a shared reader uses Git's normal message writer.
	original := mailbox.plumbing
	mailbox.plumbing = &gitx.LocalGitx{Dir: original.Dir, Log: original.Log}
	t.Cleanup(func() { mailbox.plumbing = original })
	return func() {
		t.Setenv("PATH", path)
		mailbox.plumbing = original
	}
}

func TestChoreographyCancelAndAckRetryWithoutAdvancingARefOnObjectWriteFailure(t *testing.T) {
	ctx := t.Context()
	f := newCompiledStageRecoveryFixture(t, KindBuild)
	proposal, claim := f.acceptClaim(t)
	cancel := ChoreographyCancellation{ChoreographyRunBinding: f.binding,
		Task: f.provider.Task, Branch: f.provider.Branch, Attempt: proposal.Attempt, Node: proposal.Node,
		ClaimOID: claim.OID, AssignmentOID: claim.AssignmentOID}
	allow := refuseChoreographyMessageWrite(t, f.mailbox.mailbox)
	cancelOID, err := f.broker.CancelClaim(ctx, cancel)
	require.ErrorContains(t, err, choreographyObjectWriteFaultText)
	require.Empty(t, cancelOID)
	require.Equal(t, claim.OID, remoteChoreographyOID(t, f.mailbox, f.provider.Branch))
	require.Equal(t, claim.Cursor.OID, remoteChoreographyOID(t, f.mailbox, f.persist.opts.Ledger.Branch))
	allow()
	cancelOID, err = f.broker.CancelClaim(ctx, cancel)
	require.NoError(t, err)
	page, err := f.persist.ReadEvents(ctx, claim.Cursor, compiledStageRecoveryLedgerEvents)
	require.NoError(t, err)
	cancelled := requireStageRecoverySingleEvent(t, page)
	require.Equal(t, ChoreographyCancelIssued, cancelled.Kind)
	require.Equal(t, cancelOID, cancelled.TaskOID)

	ack := ChoreographyAckProposal{ChoreographyRunBinding: f.binding, Task: f.provider.Task,
		Branch: f.provider.Branch, Attempt: proposal.Attempt, Node: proposal.Node,
		AssignmentOID: claim.AssignmentOID, CancelOID: cancelOID, ProposalID: choreographyObjectWriteAckID,
		Phase: PhaseAuthorizationWait}
	allow = refuseChoreographyMessageWrite(t, f.mailbox.mailbox)
	failed, err := f.broker.AcceptAck(ctx, ack)
	require.ErrorContains(t, err, choreographyObjectWriteFaultText)
	require.Empty(t, failed)
	require.Equal(t, cancelOID, remoteChoreographyOID(t, f.mailbox, f.provider.Branch))
	require.Equal(t, page.Cursor.OID, remoteChoreographyOID(t, f.mailbox, f.persist.opts.Ledger.Branch))
	require.Equal(t, f.provider.Weight, f.broker.nodeUsed[proposal.Node])
	allow()
	accepted, err := f.broker.AcceptAck(ctx, ack)
	require.NoError(t, err)
	require.True(t, accepted.Accepted)
	require.Equal(t, claim.PickupID, accepted.PickupID)
	page, err = f.persist.ReadEvents(ctx, page.Cursor, compiledStageRecoveryLedgerEvents)
	require.NoError(t, err)
	event := requireStageRecoverySingleEvent(t, page)
	require.Equal(t, ChoreographyAckAccepted, event.Kind)
	require.Equal(t, accepted.OID, event.TaskOID)
	require.Equal(t, cancelOID, event.PriorTaskOID)
}

func TestChoreographyBlockedTaskKeepsItsReservationUntilTheFailureIsDurable(t *testing.T) {
	ctx := t.Context()
	f := newCompiledStageRecoveryFixture(t, KindBuild)
	before, err := f.persist.LedgerHead(ctx)
	require.NoError(t, err)
	failure := ChoreographyDelegatedFailure{TaskID: f.provider.Task, Part: release.PartInputs,
		ErrorSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(compiledWaitLocalFailure))), Outcome: release.OutcomeFailed}
	allow := refuseChoreographyMessageWrite(t, f.mailbox.mailbox)
	require.ErrorContains(t, f.coordinator.BlockChoreographyDelegatedFailure(ctx, failure), choreographyObjectWriteFaultText)
	require.Equal(t, before.OID, remoteChoreographyOID(t, f.mailbox, f.persist.opts.Ledger.Branch))
	require.Equal(t, f.provider.ReservationOID, remoteChoreographyOID(t, f.mailbox, f.provider.Branch))
	require.Positive(t, f.broker.tasks[f.consumer.Task].remaining)
	allow()
	require.NoError(t, f.coordinator.BlockChoreographyDelegatedFailure(ctx, failure))
	page, err := f.persist.ReadEvents(ctx, before, compiledStageRecoveryLedgerEvents)
	require.NoError(t, err)
	event := requireStageRecoverySingleEvent(t, page)
	require.Equal(t, ChoreographyBlocked, event.Kind)
	require.Equal(t, f.provider.ReservationOID, event.PriorTaskOID)
	require.Equal(t, f.provider.Package, event.BlockedBy)
	require.Equal(t, event.TaskOID, remoteChoreographyOID(t, f.mailbox, f.provider.Branch))
}

func TestChoreographyNativeTicketRetainsItsClaimUntilTheExactResultCanBeWritten(t *testing.T) {
	ctx := t.Context()
	fixture, persist, binding, spec := newChoreographyLedgerFixture(t,
		ChoreographyTaskSpec{Task: choreographyObjectWriteLocalTaskID, Package: choreographyObjectWriteLocalPackage,
			ExecutorOwned: true, EligibleNodes: []string{workerCompiledChannelTestNode}})
	opts := choreographyFixtureBrokerOptions(persist)
	opts.OutcomePolicy = preparedBrokerPolicy{}
	broker, err := RecoverFirstNodeBroker(ctx, opts)
	require.NoError(t, err)
	coordinator := &Coordinator{Run: binding.Run, Generation: binding.Generation, PlanDigest: binding.PlanDigest,
		GraphDigest: binding.GraphDigest, BootstrapOID: persist.opts.BootstrapOID, GraphRootOID: persist.opts.GraphRootOID,
		Local: LocalNode{Name: workerCompiledChannelTestNode}, Links: []Link{{Name: workerCompiledChannelTestNode, Endpoint: fixture.endpoint}},
		mailboxes: map[string]*GitMailbox{workerCompiledChannelTestNode: fixture.mailbox}, canonicalMailbox: fixture.mailbox,
		choreographyInitialized: true, choreographyPersist: persist, choreographyBroker: broker, Log: zerolog.Nop(),
		Limits: TransferLimits{MaxManifestBytes: workerPickupTestDocumentLimit, MaxPackBytes: workerPickupTestDocumentLimit}}
	intent := NodeSlotIntent{Run: binding.Run, Task: spec.Task, Attempt: compiledStageFirstAttempt, Weight: spec.Weight}
	ticket, err := coordinator.BeginChoreographyLocalTask(ctx, spec.Task,
		NodeSlotLease{ID: nodeSlotLeaseID(intent), Intent: intent})
	require.NoError(t, err)
	claimed, err := persist.LedgerHead(ctx)
	require.NoError(t, err)
	assertClaimHeld := func() {
		t.Helper()
		require.Equal(t, ticket.claim, remoteChoreographyOID(t, fixture, spec.Branch))
		require.Equal(t, claimed.OID, remoteChoreographyOID(t, fixture, persist.opts.Ledger.Branch))
		require.Equal(t, spec.Weight, broker.nodeUsed[coordinator.Local.Name])
		require.Empty(t, ticket.receiptOID)
	}
	allow := refuseChoreographyMessageWrite(t, fixture.mailbox)
	require.ErrorContains(t, ticket.Finish(ctx, true, compiledStageRecoveryDeferredOutcome), choreographyObjectWriteFaultText)
	assertClaimHeld()
	require.Empty(t, ticket.resultOID)
	allow()

	temp := os.Getenv("TMPDIR")
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), choreographyObjectWriteTempBlocker))
	require.ErrorContains(t, ticket.Finish(ctx, true, compiledStageRecoveryDeferredOutcome), choreographyObjectWriteTempBlocker)
	assertClaimHeld()
	result := ticket.resultOID
	require.NotEmpty(t, result)
	t.Setenv("TMPDIR", temp)
	coordinator.Limits.MaxPackBytes = choreographyObjectWriteShortPackSize
	require.Error(t, ticket.Finish(ctx, true, compiledStageRecoveryDeferredOutcome))
	assertClaimHeld()
	require.Equal(t, result, ticket.resultOID)
	require.ErrorContains(t, ticket.Finish(ctx, false, compiledStageRecoveryDeferredOutcome), choreographyLocalSettlementChangedErrorText)
	coordinator.Limits.MaxPackBytes = workerPickupTestDocumentLimit

	git := choreographyGitErrorsInstall(t, persist, choreographyGitErrorsAtomicPush, 1)
	require.ErrorIs(t, ticket.Finish(ctx, true, compiledStageRecoveryDeferredOutcome), choreographyGitErrorsRemoteCause)
	accepted, err := persist.ReadEvents(ctx, claimed, compiledStageRecoveryLedgerEvents)
	require.NoError(t, err)
	resultEvent := requireStageRecoverySingleEvent(t, accepted)
	require.Equal(t, ChoreographyResultAccepted, resultEvent.Kind)
	require.Equal(t, result, resultEvent.OutputOID)
	require.Equal(t, resultEvent.TaskOID, ticket.receiptOID)
	require.Equal(t, spec.Weight, broker.nodeUsed[coordinator.Local.Name])
	fixture.mailbox.remote = git.transportx
	require.NoError(t, ticket.Finish(ctx, true, compiledStageRecoveryDeferredOutcome))
	page, err := persist.ReadEvents(ctx, accepted.Cursor, compiledStageRecoveryLedgerEvents)
	require.NoError(t, err)
	terminal := requireStageRecoverySingleEvent(t, page)
	require.Equal(t, ChoreographyTerminal, terminal.Kind)
	require.Equal(t, ticket.receiptOID, terminal.ResultReceiptOID)
	require.Equal(t, result, terminal.OutputOID)
	require.Zero(t, broker.nodeUsed[coordinator.Local.Name])
}
