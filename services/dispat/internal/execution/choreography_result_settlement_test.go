// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

const resultSettlementBuiltOutcome = ""

type resultSettlementFixture struct {
	fixture  *mailboxFixture
	persist  *GitChoreographyPersist
	broker   *FirstNodeBroker
	opts     FirstNodeBrokerOptions
	binding  ChoreographyRunBinding
	build    ChoreographyTaskSpec
	consumer ChoreographyTaskSpec
	claim    ChoreographyReceipt
	proposal ChoreographyClaimProposal
}

func newResultSettlementFixture(t *testing.T) resultSettlementFixture {
	t.Helper()
	fixture, persist, binding, build := newChoreographyLedgerFixture(t,
		ChoreographyTaskSpec{Task: "core:build", Package: "core"},
		ChoreographyTaskSpec{Task: "consumer:build", Package: "consumer",
			Predecessors: []string{"core:build"}})
	opts := choreographyFixtureBrokerOptions(persist)
	opts.OutcomePolicy = preparedBrokerPolicy{}
	broker, err := RecoverFirstNodeBroker(t.Context(), opts)
	require.NoError(t, err)
	proposal := ChoreographyClaimProposal{ChoreographyRunBinding: binding,
		Task: build.Task, Attempt: 1, Node: "node-a", Branch: build.Branch,
		ExpectedOID: build.ReservationOID, InputsDigest: build.InputsDigest,
		PickupID: NewChoreographyPickupID(), ProposalID: "settlement-claim"}
	completeChoreographyFixtureClaim(t, persist, &proposal)
	claim, err := broker.AcceptClaim(t.Context(), proposal)
	require.NoError(t, err)
	require.True(t, claim.Accepted)
	return resultSettlementFixture{fixture: fixture, persist: persist, broker: broker, opts: opts,
		binding: binding, build: build, consumer: persist.opts.Tasks[1], claim: claim, proposal: proposal}
}

func (f resultSettlementFixture) lastEvents(count int) []ChoreographyEvent {
	return f.persist.events[len(f.persist.events)-count:]
}

// TestResultSettlementWritesAcceptanceAndTerminalInOneTransaction: a
// successful Result whose outputs the coordinator's check accepts is final
// for its attempt. Its acceptance and its terminal land in one push, the
// broker releases the pickup's capacity at once, and the package settlement
// stays for the release executor, exactly as after a separate decision. A
// restarted first node replays the same state.
func TestResultSettlementWritesAcceptanceAndTerminalInOneTransaction(t *testing.T) {
	f := newResultSettlementFixture(t)
	defer f.broker.RegisterResultValidator(f.build.Task, func(Result) error { return nil })()
	counter := &ledgerChainCountingTransport{transportx: f.fixture.mailbox.remote}
	f.fixture.mailbox.remote = counter
	receipt := acceptPackageFixtureResult(t, f.fixture, f.broker, f.binding, f.build,
		f.claim, f.proposal, "settlement-result", StatusSucceeded)
	require.Len(t, counter.pushes, 1, "acceptance and terminal share one push")
	events := f.lastEvents(2)
	require.Equal(t, ChoreographyResultAccepted, events[0].Kind)
	require.Equal(t, ChoreographyTerminal, events[1].Kind)
	require.True(t, events[1].Succeeded)
	require.Equal(t, receipt.OID, events[1].ResultReceiptOID)
	require.Equal(t, events[0].Sequence+1, events[1].Sequence)
	task := f.broker.tasks[f.build.Task]
	require.True(t, task.terminal)
	require.True(t, task.pickups[f.proposal.PickupID].settled)
	require.Zero(t, f.broker.nodeUsed["node-a"])
	require.True(t, task.pendingPackageSettlement, "the package settles after output admission, as before")
	require.Equal(t, 1, f.broker.tasks[f.consumer.Task].remaining)
	require.Error(t, f.broker.DecideAttempt(t.Context(), ChoreographyDecision{
		ChoreographyRunBinding: f.binding, Task: f.build.Task, Branch: f.build.Branch,
		Attempt: 1, Node: "node-a", ResultOID: receipt.OID, Succeeded: true}),
		"a decided attempt is not decided twice")

	restarted, err := NewGitChoreographyPersist(f.persist.opts)
	require.NoError(t, err)
	f.opts.Persist = restarted
	cold, err := RecoverFirstNodeBroker(t.Context(), f.opts)
	require.NoError(t, err)
	require.True(t, cold.tasks[f.build.Task].terminal)
	require.True(t, cold.tasks[f.build.Task].pickups[f.proposal.PickupID].settled)
	require.Zero(t, cold.nodeUsed["node-a"])
	require.True(t, cold.tasks[f.build.Task].pendingPackageSettlement)
	require.NoError(t, f.broker.SettleTaskPackage(t.Context(), ChoreographyTaskPackageSettlement{
		TaskID: f.build.Task, PackageOutcome: resultSettlementBuiltOutcome}))
	require.Zero(t, f.broker.tasks[f.consumer.Task].remaining)
}

// TestResultSettlementLeavesUndecidedResultsAlone: a Result the coordinator
// does not wait for, whose outputs its check refuses, or that failed is
// accepted alone; its attempt is decided later, as before.
func TestResultSettlementLeavesUndecidedResultsAlone(t *testing.T) {
	for _, tc := range []struct {
		name     string
		validate func(Result) error
		status   string
	}{
		{name: "no waiting coordinator", status: StatusSucceeded},
		{name: "outputs refused", status: StatusSucceeded,
			validate: func(Result) error { return errors.New("export outside its roots") }},
		{name: "failed", status: StatusFailed, validate: func(Result) error { return nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newResultSettlementFixture(t)
			defer f.broker.RegisterResultValidator(f.build.Task, tc.validate)()
			acceptPackageFixtureResult(t, f.fixture, f.broker, f.binding, f.build,
				f.claim, f.proposal, "undecided-result", tc.status)
			require.Equal(t, ChoreographyResultAccepted, f.lastEvents(1)[0].Kind)
			require.False(t, f.broker.tasks[f.build.Task].terminal)
			require.False(t, f.broker.tasks[f.build.Task].pickups[f.proposal.PickupID].settled)
			require.Equal(t, 1, f.broker.nodeUsed["node-a"])
		})
	}
}

// TestResultSettlementFallsBackWhenTheTransactionIsRefused: a remote that
// refuses the transaction (here: any ledger update of more than one commit)
// still gets the Result's acceptance alone; the terminal follows later.
func TestResultSettlementFallsBackWhenTheTransactionIsRefused(t *testing.T) {
	f := newResultSettlementFixture(t)
	defer f.broker.RegisterResultValidator(f.build.Task, func(Result) error { return nil })()
	hook := "#!/bin/sh\n" +
		"while read old new ref; do\n" +
		"  case \"$ref\" in refs/heads/dispat-ledger-*)\n" +
		"    if [ \"$(git rev-list --count --first-parent \"$old..$new\")\" -gt 1 ]; then\n" +
		"      printf '%s\\n' 'pre-receive hook declined a transaction' >&2\n" +
		"      exit 1\n" +
		"    fi;;\n" +
		"  esac\n" +
		"done\n"
	hookPath := filepath.Join(f.fixture.endpoint, "hooks", "pre-receive")
	require.NoError(t, os.WriteFile(hookPath, []byte(hook), choreographyRefusalHookFileMode))
	acceptPackageFixtureResult(t, f.fixture, f.broker, f.binding, f.build,
		f.claim, f.proposal, "fallback-result", StatusSucceeded)
	require.Equal(t, ChoreographyResultAccepted, f.lastEvents(1)[0].Kind)
	require.False(t, f.broker.tasks[f.build.Task].pickups[f.proposal.PickupID].settled)
	require.Nil(t, f.persist.pending)
}

// TestResultSettlementAnswersOnlyAfterTheTransactionIsDurable: the Result is
// answered only once its transaction is durable. A push whose outcome stays
// unknown answers nothing, releases no capacity and decides nothing.
func TestResultSettlementAnswersOnlyAfterTheTransactionIsDurable(t *testing.T) {
	f := newResultSettlementFixture(t)
	defer f.broker.RegisterResultValidator(f.build.Task, func(Result) error { return nil })()
	f.fixture.mailbox.remote = &choreographyAtomicUnknownTransport{transportx: f.fixture.mailbox.remote, always: true}
	result := Result{Header: Header{Protocol: ChoreographyProtocolVersion,
		Kind: f.build.Kind, Run: f.binding.Run, Generation: f.binding.Generation,
		PlanDigest: f.binding.PlanDigest, Task: f.build.Task, Attempt: 1,
		Node: "node-a", Branch: f.build.Branch}, Assignment: f.claim.OID, Status: StatusSucceeded}
	proposal, pack := prepareChoreographyFixturePickupResult(t, f.fixture,
		choreographyFixturePickupResult{Claim: f.proposal, Accepted: f.claim,
			Result: result, ProposalID: "unknown-result"})
	receipt, err := f.broker.AcceptResult(t.Context(), proposal, pack)
	require.ErrorIs(t, err, errChoreographyAtomicUnresolved)
	require.False(t, receipt.Accepted)
	pickup := f.broker.tasks[f.build.Task].pickups[f.proposal.PickupID]
	require.Empty(t, pickup.resultReceiptOID)
	require.False(t, pickup.settled)
	require.Equal(t, 1, f.broker.nodeUsed["node-a"])
	require.Len(t, f.persist.pending.mutations, 2, "the whole transaction stays pending")
}
