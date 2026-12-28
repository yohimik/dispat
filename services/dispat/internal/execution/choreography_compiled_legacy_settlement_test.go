// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	compiledLegacyResultProposalID                        = "historical-result"
	compiledLegacyAckProposalID                           = "historical-ack"
	compiledLegacyResultPackName                          = "historical-result-*.pack"
	compiledLegacyCancelReplyUTC                          = "2099-01-02T03:04:05Z"
	compiledLegacyOneAdmission                            = 1
	compiledLegacyNoAdmissions                            = 0
	compiledLegacyUnsavedDecision                         = "terminal decision could not be written"
	compiledLegacyNoPackageOutcome release.PackageOutcome = ""
)

type compiledLegacySettlementFixture struct {
	mailbox *mailboxFixture
	persist *GitChoreographyPersist
	spec    ChoreographyTaskSpec
	claim   ChoreographyClaimProposal
	receipt ChoreographyReceipt
}

func newCompiledLegacySettlementFixture(t *testing.T) compiledLegacySettlementFixture {
	t.Helper()
	mailbox, persist, _, spec := newChoreographyLedgerFixture(t)
	claim := choreographyGitErrorsClaim(t, persist, spec)
	receipt, err := persist.PersistClaim(t.Context(), claim)
	require.NoError(t, err)
	require.True(t, receipt.Accepted)
	require.Empty(t, receipt.PickupID)
	return compiledLegacySettlementFixture{mailbox: mailbox, persist: persist, spec: spec, claim: claim, receipt: receipt}
}

func (f compiledLegacySettlementFixture) persistResult(t *testing.T) ChoreographyReceipt {
	t.Helper()
	ctx := t.Context()
	binding, spec, claim := f.claim.ChoreographyRunBinding, f.spec, f.claim
	worker := f.mailbox.second(t)
	outputOID := writeRetainedEvidence(t, worker, worker.signer, MessageResult, Result{
		Header: Header{Protocol: ChoreographyProtocolVersion, Kind: spec.Kind, Run: binding.Run,
			Generation: binding.Generation, PlanDigest: binding.PlanDigest, Task: spec.Task,
			Attempt: claim.Attempt, Node: claim.Node, Branch: spec.Branch},
		Assignment: f.receipt.OID, Status: StatusSucceeded})
	pack, err := os.CreateTemp(t.TempDir(), compiledLegacyResultPackName)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pack.Close() })
	require.NoError(t, worker.git.ExportCommitPack(ctx, outputOID, pack))
	proposal, err := PrepareChoreographyResult(ctx, ChoreographyResultProposal{
		ChoreographyRunBinding: binding, Task: spec.Task, Branch: spec.Branch, Attempt: claim.Attempt,
		Node: claim.Node, ClaimOID: f.receipt.OID, InputsDigest: claim.InputsDigest,
		ProposalID: compiledLegacyResultProposalID, ResultDigest: outputOID}, pack, f.persist.opts.MaxPackBytes)
	require.NoError(t, err)
	receipt, err := f.persist.PersistResult(ctx, proposal, pack)
	require.NoError(t, err)
	require.True(t, receipt.Accepted)
	return receipt
}

func (f compiledLegacySettlementFixture) persistAck(t *testing.T) ChoreographyReceipt {
	t.Helper()
	claim, receipt := f.claim, f.receipt
	cancelled, err := f.persist.PersistCancel(t.Context(), ChoreographyCancellation{
		ChoreographyRunBinding: claim.ChoreographyRunBinding, Task: claim.Task, Branch: claim.Branch, Attempt: claim.Attempt,
		Node: claim.Node, ClaimOID: receipt.OID, AssignmentOID: receipt.AssignmentOID,
		CancelReplyDeadlineUTC: compiledLegacyCancelReplyUTC})
	require.NoError(t, err)
	ack, err := f.persist.PersistAck(t.Context(), ChoreographyAckProposal{
		ChoreographyRunBinding: claim.ChoreographyRunBinding, Task: claim.Task, Branch: claim.Branch, Attempt: claim.Attempt,
		Node: claim.Node, AssignmentOID: receipt.AssignmentOID, CancelOID: cancelled.OID,
		ProposalID: compiledLegacyAckProposalID, Phase: PhaseAuthorizationWait})
	require.NoError(t, err)
	require.True(t, ack.Accepted)
	return ack
}

func TestCompiledStageSettlesHistoricalResultAndAckAfterRestart(t *testing.T) {
	for _, row := range []struct {
		name                 string
		persist              func(compiledLegacySettlementFixture, *testing.T) ChoreographyReceipt
		admissions           int
		shouldRefuseDecision bool
	}{
		{name: "result", persist: compiledLegacySettlementFixture.persistResult, admissions: compiledLegacyOneAdmission},
		{name: "cancellation ack", persist: compiledLegacySettlementFixture.persistAck, admissions: compiledLegacyNoAdmissions},
		{name: "result with unavailable decision store", persist: compiledLegacySettlementFixture.persistResult,
			admissions: compiledLegacyOneAdmission, shouldRefuseDecision: true},
		{name: "cancellation ack with unavailable decision store", persist: compiledLegacySettlementFixture.persistAck,
			admissions: compiledLegacyNoAdmissions, shouldRefuseDecision: true},
	} {
		t.Run(row.name, func(t *testing.T) {
			f := newCompiledLegacySettlementFixture(t)
			effect := row.persist(f, t)
			ctx, cancel := context.WithTimeout(t.Context(), compiledStageRecoveryBound)
			defer cancel()
			cold, err := NewGitChoreographyPersist(f.persist.opts)
			require.NoError(t, err)
			broker, err := RecoverFirstNodeBroker(ctx, choreographyFixtureBrokerOptions(cold))
			require.NoError(t, err)
			require.Equal(t, f.spec.Weight, broker.nodeUsed[f.claim.Node])
			c := &Coordinator{Run: f.claim.Run, GraphRootOID: cold.opts.GraphRootOID,
				choreographyBroker: broker, choreographyPersist: cold, choreographyInitialized: true,
				canonicalMailbox: f.mailbox.mailbox, Log: zerolog.Nop(), outputs: newOutputRegistry(),
				Limits: TransferLimits{MaxManifestBytes: choreographyFixtureDefaultPackBytes}}
			if row.shouldRefuseDecision {
				c.Timeouts.Task = compiledStageRecoveryBound
			}
			options := compiledStageRecoveryWaitOptions(f.spec)
			admissions := compiledLegacyNoAdmissions
			options.Admit = func(_ context.Context, event ChoreographyEvent, result Result) (release.StageOutcome, error) {
				admissions++
				require.Equal(t, effect.OID, event.TaskOID)
				require.Equal(t, f.receipt.OID, result.Assignment)
				require.Equal(t, StatusSucceeded, result.Status)
				return release.StageOutcome{Node: event.Node}, nil
			}
			cause := errors.New(compiledLegacyUnsavedDecision)
			verifyFirst := cold.opts.VerifyFirst
			if row.shouldRefuseDecision {
				cold.opts.VerifyFirst = func(context.Context) error { return cause }
			}
			outcome, err := c.waitCompiledTask(ctx, options)
			if row.shouldRefuseDecision {
				require.ErrorIs(t, err, cause)
				require.Equal(t, release.StageOutcome{Node: f.claim.Node, UnresolvedOffer: true}, outcome)
				require.Equal(t, effect.OID, remoteChoreographyOID(t, f.mailbox, f.spec.Branch))
				head, err := cold.LedgerHead(ctx)
				require.NoError(t, err)
				require.Equal(t, effect.Cursor, head)
				require.Equal(t, f.spec.Weight, broker.nodeUsed[f.claim.Node])
				cold.opts.VerifyFirst = verifyFirst
				require.NoError(t, c.SettleChoreographyTask(ctx, f.spec.Task, compiledLegacyNoPackageOutcome))
			} else {
				if effect.Kind == MessageAck {
					require.ErrorContains(t, err, fmt.Sprintf(compiledStageAckErrorFormat, f.spec.Task))
				} else {
					require.NoError(t, err)
				}
				require.Equal(t, release.StageOutcome{Node: f.claim.Node}, outcome)
			}
			require.Equal(t, row.admissions, admissions)
			require.Zero(t, broker.nodeUsed[f.claim.Node])
			require.True(t, broker.tasks[f.spec.Task].terminal)
			page, err := cold.ReadEvents(ctx, effect.Cursor, compiledStageRecoveryLedgerEvents)
			require.NoError(t, err)
			terminal := requireStageRecoverySingleEvent(t, page)
			require.Equal(t, ChoreographyTerminal, terminal.Kind)
			require.Equal(t, effect.OID, terminal.ResultReceiptOID)
			require.Equal(t, effect.Kind != MessageAck, terminal.Succeeded)
			require.Equal(t, terminal.TaskOID, remoteChoreographyOID(t, f.mailbox, f.spec.Branch))
		})
	}
}
