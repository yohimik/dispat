//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// A one-slot node whose Result was accepted by the first node but whose
// report never heard so keeps the task's lease, and its share of the run's
// budget, while the attempt has no signed decision. Once the decision is in
// the run's signed ledger the serving node releases that lease itself, with
// no restart and no hand settlement, and its one slot takes the next task.
func TestAOneSlotNodeReservesAgainOnceAFailedReturnsFinalityIsSigned(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	require.NoError(t, os.Chmod(root, 0o700))
	authority, err := OpenNodeSlotAuthority(ctx, root, "node-a", 1)
	require.NoError(t, err)
	task := "pkg:build"
	canonical, persist, binding, spec := newChoreographyLedgerFixtureWithAuthority(t,
		authority.AuthorityID(), ChoreographyTaskSpec{Task: task, Kind: KindBuild,
			Placement: PlacementOrchestrator, EligibleNodes: []string{"node-a"}})
	peer := canonical.second(t)
	brokerOptions := choreographyFixtureBrokerOptions(persist)
	brokerOptions.Members[0].AuthorityID = authority.AuthorityID()
	broker, err := RecoverFirstNodeBroker(ctx, brokerOptions)
	require.NoError(t, err)
	head, err := persist.LedgerHead(ctx)
	require.NoError(t, err)
	proposal := ChoreographyClaimProposal{ChoreographyRunBinding: binding,
		Task: task, Attempt: 1, Node: "node-a", Branch: spec.Branch,
		ExpectedOID: spec.ReservationOID, ExpectedLedgerOID: head.OID,
		InputsDigest: spec.InputsDigest, PickupID: NewChoreographyPickupID(), ProposalID: "failed-return"}
	completeChoreographyFixtureClaim(t, persist, &proposal)
	query, err := FormatClaimReceiptQuery(proposal)
	require.NoError(t, err)
	lease, acquired, err := authority.TryReserve(ctx, NodeSlotIntent{Run: binding.Run,
		Task: task, Attempt: 1, PickupID: proposal.PickupID, Weight: 1, Recovery: &NodeSlotRecoveryLocator{
			Binding: binding, CanonicalEndpoint: canonical.endpoint, BootstrapOID: persist.opts.BootstrapOID,
			TaskBranch: spec.Branch, Kind: KindBuild,
			ExpectedTaskOID: spec.ReservationOID, GraphRootOID: persist.opts.GraphRootOID,
			TemplateDigest:    spec.TemplateDigest,
			ExpectedLedgerOID: head.OID, ProposalDigest: query.ProposalDigest, Node: "node-a"}})
	require.NoError(t, err)
	require.True(t, acquired)
	claim, err := broker.AcceptClaim(ctx, proposal)
	require.NoError(t, err)
	require.True(t, claim.Accepted)
	view, err := canonical.mailbox.OpenCarriedAssignment(ctx, claim.AssignmentOID, 1<<20)
	require.NoError(t, err)
	result := Result{Header: view.Assignment.Header, Assignment: claim.OID, Status: StatusSucceeded}
	_, err = peer.mailbox.Reread(ctx, spec.Branch)
	require.NoError(t, err)
	prepared, pack := prepareChoreographyFixturePickupResult(t, peer,
		choreographyFixturePickupResult{Claim: proposal, Accepted: claim,
			Result: result, ProposalID: "failed-return-result"})
	resultReceipt, err := broker.AcceptResult(ctx, prepared, pack)
	require.NoError(t, err)
	require.True(t, resultReceipt.Accepted)

	w := &Worker{Node: "node-a", Endpoint: canonical.endpoint, Mailbox: peer.mailbox,
		NodeSlots: authority, Report: NodeReport{Limits: TransferLimits{
			MaxManifestBytes: 1 << 20, MaxPackBytes: 1 << 20}}, Log: zerolog.Nop()}
	serving, stopServing := context.WithCancel(ctx)
	defer stopServing()
	claimed := &claimedTask{assignment: view.Assignment,
		tip:     ChainTip{OID: claim.AssignmentOID, Branch: spec.Branch},
		claimed: claim.OID, slotLease: lease, servingCtx: serving}
	isSettled, err := w.settleFailedReturnLease(ctx, lease)
	require.NoError(t, err)
	require.False(t, isSettled, "an accepted Result with no signed decision keeps the lease")
	next := NodeSlotIntent{Run: binding.Run, Task: "pkg:next", Attempt: 1, Weight: 1}
	_, acquired, err = authority.TryReserve(ctx, next)
	require.NoError(t, err)
	require.False(t, acquired, "the one slot is still the failed return's")

	waited := make(chan struct{})
	go func() {
		defer close(waited)
		w.awaitFailedReturnFinality(claimed, w.Log)
	}()
	require.NoError(t, broker.DecideAttempt(ctx, ChoreographyDecision{
		ChoreographyRunBinding: binding, Task: task, Branch: spec.Branch, Attempt: 1,
		Node: "node-a", ResultOID: resultReceipt.OID, Succeeded: true}))
	// The feed's finality event naming the pickup is what wakes it.
	claimed.finalityNotifications()
	claimed.finalityWake <- struct{}{}
	select {
	case <-waited:
	case <-time.After(time.Minute):
		t.Fatal("the failed return's lease was not settled while the node served")
	}
	held, err := authority.Held(ctx)
	require.NoError(t, err)
	require.Empty(t, held, "released by its signed finality, without a restart")
	_, acquired, err = authority.TryReserve(ctx, next)
	require.NoError(t, err)
	require.True(t, acquired, "the one slot takes the next task")
}

// A failed return's wait for finality ends with the poll loop, whatever the
// ledger reads came to, and a task claimed outside Serve does not wait.
func TestAFailedReturnsWaitEndsWithThePollLoop(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.Chmod(root, 0o700))
	authority, err := OpenNodeSlotAuthority(t.Context(), root, "node-a", 1)
	require.NoError(t, err)
	lease := NodeSlotLease{ID: "lease", Intent: NodeSlotIntent{Run: "run", Task: "pkg:build",
		Attempt: 1, Weight: 1, Recovery: &NodeSlotRecoveryLocator{Node: "node-a"}}}
	w := &Worker{Node: "node-a", NodeSlots: authority, Log: zerolog.Nop()}
	serving, stopServing := context.WithCancel(t.Context())
	stopServing()
	w.awaitFailedReturnFinality(&claimedTask{slotLease: lease, servingCtx: serving}, w.Log)
	w.awaitFailedReturnFinality(&claimedTask{slotLease: lease}, w.Log)
}
