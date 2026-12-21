// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const ledgerChainTaskA = "a"
const ledgerChainTaskB = "b"
const ledgerChainCapacity = 2
const ledgerChainEventLimit = choreographyLedgerPageMaxEvents

// ledgerChainFixture is a run with two tasks and room for both claims; its
// chain is claim a, claim b and a membership event: two task refs and the
// ledger move in one transaction.
type ledgerChainFixture struct {
	fixture *mailboxFixture
	persist *GitChoreographyPersist
	binding ChoreographyRunBinding
	specs   map[string]ChoreographyTaskSpec
}

func newLedgerChainFixture(t *testing.T) ledgerChainFixture {
	t.Helper()
	fixture, persist, binding, _ := newChoreographyLedgerFixtureWithSettings(t, choreographyLedgerFixtureSettings{
		AuthorityID: "0123456789abcdef0123456789abcdef", AdmissionSeconds: choreographyTestAdmissionSeconds,
		Capacity: ledgerChainCapacity, Protocol: ChoreographyDependencyScopedProtocolVersion,
		Tasks: []ChoreographyTaskSpec{{Task: ledgerChainTaskA}, {Task: ledgerChainTaskB}}})
	specs := make(map[string]ChoreographyTaskSpec)
	for _, spec := range persist.opts.Tasks {
		specs[spec.Task] = spec
	}
	return ledgerChainFixture{fixture: fixture, persist: persist, binding: binding, specs: specs}
}

func (f ledgerChainFixture) claimMutation(t *testing.T, task string) choreographyLedgerMutation {
	t.Helper()
	spec := f.specs[task]
	proposal := ChoreographyClaimProposal{ChoreographyRunBinding: f.binding,
		Task: task, Attempt: 1, Node: "node-a", Branch: spec.Branch,
		ExpectedOID: spec.ReservationOID, InputsDigest: spec.InputsDigest,
		PickupID: NewChoreographyPickupID(), ProposalID: "chain-claim-" + task}
	completeChoreographyFixtureClaim(t, f.persist, &proposal)
	mutation, _, err := f.persist.prepareClaimMutation(t.Context(), proposal)
	require.NoError(t, err)
	return mutation
}

func (f ledgerChainFixture) chain(t *testing.T) []choreographyLedgerMutation {
	t.Helper()
	return []choreographyLedgerMutation{f.claimMutation(t, ledgerChainTaskA),
		f.claimMutation(t, ledgerChainTaskB),
		{Identity: "chain-membership", NewTaskOID: f.persist.opts.GraphRootOID,
			Event: ChoreographyEvent{Kind: ChoreographyMemberCapacityChanged, Task: choreographyMembershipTaskID,
				Node: "node-b", TaskOID: f.persist.opts.GraphRootOID}}}
}

// tips answers the remote tips of both task refs and the ledger, in the
// transaction's ref order.
func (f ledgerChainFixture) tips(t *testing.T) []string {
	t.Helper()
	return []string{remoteChoreographyOID(t, f.fixture, f.specs[ledgerChainTaskA].Branch),
		remoteChoreographyOID(t, f.fixture, f.specs[ledgerChainTaskB].Branch),
		remoteChoreographyOID(t, f.fixture, f.persist.opts.Ledger.Branch)}
}

func (f ledgerChainFixture) coldEvents(t *testing.T, opts GitChoreographyOptions) []ChoreographyEvent {
	t.Helper()
	cold, err := NewGitChoreographyPersist(opts)
	require.NoError(t, err)
	page, err := cold.ReadEvents(t.Context(), ChoreographyEventCursor{}, ledgerChainEventLimit)
	require.NoError(t, err)
	require.False(t, page.More)
	return page.Events
}

type ledgerChainCountingTransport struct {
	transportx
	pushes   [][]gitx.BranchAdvance
	listings int
}

func (c *ledgerChainCountingTransport) PushAtomicAdvances(ctx context.Context, endpoint string,
	refs []gitx.BranchAdvance) error {
	c.pushes = append(c.pushes, slices.Clone(refs))
	return c.transportx.PushAtomicAdvances(ctx, endpoint, refs)
}

func (c *ledgerChainCountingTransport) ListRemoteHeadsExact(ctx context.Context, endpoint string,
	branches []string) ([]gitx.RemoteHead, error) {
	c.listings++
	return c.transportx.ListRemoteHeadsExact(ctx, endpoint, branches)
}

// TestLedgerChainLandsEveryRefWithOnePushAndNoListing: the events of one
// transaction are consecutive signed commits, each the ledger parent of the
// next; one leased push moves both task refs and the ledger from their exact
// prior OIDs to the OIDs the last events leave, and a push that reports every
// ref applied needs no listing. A cold reader indexes exactly what the writer
// indexed.
func TestLedgerChainLandsEveryRefWithOnePushAndNoListing(t *testing.T) {
	f := newLedgerChainFixture(t)
	chain := f.chain(t)
	prior := f.tips(t)
	head, err := f.persist.LedgerHead(t.Context())
	require.NoError(t, err)
	counter := &ledgerChainCountingTransport{transportx: f.fixture.mailbox.remote}
	f.fixture.mailbox.remote = counter
	require.NoError(t, f.persist.persistChain(t.Context(), chain))
	require.Len(t, counter.pushes, 1)
	require.Zero(t, counter.listings)
	pushed := counter.pushes[0]
	require.Len(t, pushed, 3)
	require.Equal(t, []string{prior[0], prior[1], prior[2]},
		[]string{pushed[0].ExpectedOld, pushed[1].ExpectedOld, pushed[2].ExpectedOld})
	require.Equal(t, []string{chain[0].NewTaskOID, chain[1].NewTaskOID}, []string{pushed[0].OID, pushed[1].OID})
	require.Equal(t, []string{pushed[0].OID, pushed[1].OID, pushed[2].OID}, f.tips(t))
	require.Nil(t, f.persist.pending)

	events := f.persist.events[len(f.persist.events)-len(chain):]
	parent := head.OID
	for i, event := range events {
		require.Equal(t, head.Sequence+uint64(i)+1, event.Sequence)
		require.Equal(t, chain[i].Event.Kind, event.Kind)
		parents, err := f.fixture.mailbox.plumbing.CommitParents(t.Context(), event.LedgerOID)
		require.NoError(t, err)
		require.Equal(t, parent, parents[0], "event %d's ledger parent is the previous event", i)
		parent = event.LedgerOID
	}
	require.Equal(t, parent, pushed[2].OID)
	require.Equal(t, f.persist.events, f.coldEvents(t, f.persist.opts))
}

// TestLedgerChainReplaysAsTheSameEventsWrittenSingly is the golden test of
// §28.4: the same events written as one transaction on one remote and one by
// one on a copy of it replay to the same ledger, event for event, with the
// same task tips; only the commits no head named differ.
func TestLedgerChainReplaysAsTheSameEventsWrittenSingly(t *testing.T) {
	f := newLedgerChainFixture(t)
	copyEndpoint := filepath.Join(t.TempDir(), "single.git")
	out, err := exec.Command("cp", "-a", f.fixture.endpoint, copyEndpoint).CombinedOutput()
	require.NoError(t, err, "%s", out)
	singleOpts := f.persist.opts
	singleOpts.Mailbox = NewGitMailbox(copyEndpoint, f.fixture.git, f.fixture.signer, zerolog.Nop())
	single, err := NewGitChoreographyPersist(singleOpts)
	require.NoError(t, err)
	_, err = single.LedgerHead(t.Context())
	require.NoError(t, err)
	chain := f.chain(t)
	require.NoError(t, f.persist.persistChain(t.Context(), chain))
	for _, mutation := range chain {
		require.NoError(t, single.persistAtomic(t.Context(), mutation))
	}
	chained := f.coldEvents(t, f.persist.opts)
	written := f.coldEvents(t, singleOpts)
	require.Len(t, chained, len(written))
	require.Equal(t, ledgerChainAcceptedSequences(t, single.accepted, written),
		ledgerChainAcceptedSequences(t, f.persist.accepted, chained))
	for i := range chained {
		chained[i].LedgerOID, written[i].LedgerOID = "", ""
	}
	require.Equal(t, written, chained)
	for _, task := range []string{ledgerChainTaskA, ledgerChainTaskB} {
		singleTip, err := singleOpts.Mailbox.readRemoteTip(t.Context(), f.specs[task].Branch)
		require.NoError(t, err)
		require.Equal(t, singleTip, remoteChoreographyOID(t, f.fixture, f.specs[task].Branch))
	}
	require.Equal(t, single.packageState, f.persist.packageState)
}

// ledgerChainAcceptedSequences checks that every accepted cursor names the
// ledger commit of the event at its sequence, and answers the sequences. The
// two ledgers' commits themselves may differ: a transport commit carries the
// second it was written in, and the two writes need not share one.
func ledgerChainAcceptedSequences(t *testing.T, accepted map[string]ChoreographyEventCursor,
	events []ChoreographyEvent) map[string]uint64 {
	t.Helper()
	ledgerOIDs := make(map[uint64]string, len(events))
	for _, event := range events {
		ledgerOIDs[event.Sequence] = event.LedgerOID
	}
	sequences := make(map[string]uint64, len(accepted))
	for digest, cursor := range accepted {
		require.Equal(t, ledgerOIDs[cursor.Sequence], cursor.OID,
			"accepted proposal %s names the ledger commit of its event", digest)
		sequences[digest] = cursor.Sequence
	}
	return sequences
}

func writeLedgerChainRefusalHook(t *testing.T, endpoint, branch string) {
	t.Helper()
	hook := "#!/bin/sh\n" +
		"while read old new ref; do\n" +
		"  if [ \"$ref\" = \"refs/heads/" + branch + "\" ]; then\n" +
		"    printf '%s\\n' 'pre-receive hook declined one ref of the transaction' >&2\n" +
		"    exit 1\n" +
		"  fi\n" +
		"done\n"
	hookPath := filepath.Join(endpoint, "hooks", "pre-receive")
	require.NoError(t, os.WriteFile(hookPath, []byte(hook), choreographyRefusalHookFileMode))
	t.Cleanup(func() { _ = os.Remove(hookPath) })
}

// TestLedgerChainRefusedLeaseMovesNothing: a refusal of the second or third
// ref of the transaction refuses all of it. No ref moves, nothing is indexed,
// and the transaction is no longer pending, so the caller may rebuild it or
// fall back to single events.
func TestLedgerChainRefusedLeaseMovesNothing(t *testing.T) {
	for _, refused := range []int{1, 2} {
		t.Run([]string{"", "second ref", "third ref"}[refused], func(t *testing.T) {
			f := newLedgerChainFixture(t)
			chain := f.chain(t)
			prior := f.tips(t)
			sequence := f.persist.sequence
			branches := []string{f.specs[ledgerChainTaskA].Branch, f.specs[ledgerChainTaskB].Branch,
				f.persist.opts.Ledger.Branch}
			writeLedgerChainRefusalHook(t, f.fixture.endpoint, branches[refused])
			err := f.persist.persistChain(t.Context(), chain)
			require.ErrorIs(t, err, errChoreographyAtomicRefused)
			require.Equal(t, prior, f.tips(t))
			require.Nil(t, f.persist.pending)
			require.Equal(t, sequence, f.persist.sequence)
			require.Equal(t, prior[2], f.persist.ledgerTip)
		})
	}
}

// TestLedgerChainLeasesEveryRef: a foreign writer moved the second task ref
// after the first node decided the transaction. The lease on that ref fails
// the whole push: the other refs stay, the foreign tip stays, and the
// outcome is unresolved, because the refs are not all at their prior OIDs.
func TestLedgerChainLeasesEveryRef(t *testing.T) {
	f := newLedgerChainFixture(t)
	chain := f.chain(t)
	prior := f.tips(t)
	foreign, err := f.fixture.mailbox.commitMessage(t.Context(), choreographyClaimKind,
		[]byte(`{"foreign":true}`), []string{prior[1]}, nil)
	require.NoError(t, err)
	require.NoError(t, f.fixture.git.PushAtomicAdvances(t.Context(), f.fixture.endpoint,
		[]gitx.BranchAdvance{{Branch: f.specs[ledgerChainTaskB].Branch, ExpectedOld: prior[1], OID: foreign}}))
	err = f.persist.persistChain(t.Context(), chain)
	require.ErrorIs(t, err, errChoreographyAtomicUnresolved)
	require.Equal(t, []string{prior[0], foreign, prior[2]}, f.tips(t))
	require.NotNil(t, f.persist.pending)
}

// ledgerChainLostReplyTransport loses the reply of its first push after
// applying none, all or only the first ref of it.
type ledgerChainLostReplyTransport struct {
	transportx
	applied int
	calls   int
}

func (l *ledgerChainLostReplyTransport) PushAtomicAdvances(ctx context.Context, endpoint string,
	refs []gitx.BranchAdvance) error {
	l.calls++
	if l.calls > 1 {
		return l.transportx.PushAtomicAdvances(ctx, endpoint, refs)
	}
	if l.applied > len(refs) {
		l.applied = len(refs)
	}
	for _, ref := range refs[:l.applied] {
		if err := l.transportx.PushAtomicAdvances(ctx, endpoint, []gitx.BranchAdvance{ref}); err != nil {
			return err
		}
	}
	return gitx.ErrPushUnknown
}

// TestLedgerChainLostReplyIsDecidedByOneListing: after a lost reply one
// exact listing of the transaction's refs decides. All at their new OIDs:
// landed and indexed. All at their prior OIDs: the push may still land, so
// the same transaction stays pending, blocks any other one, and its retry
// pushes the same commits. Mixed: unresolved, exactly as an unresolved single
// write, and no other transaction may start.
func TestLedgerChainLostReplyIsDecidedByOneListing(t *testing.T) {
	t.Run("all new", func(t *testing.T) {
		f := newLedgerChainFixture(t)
		chain := f.chain(t)
		f.fixture.mailbox.remote = &ledgerChainLostReplyTransport{transportx: f.fixture.mailbox.remote, applied: 3}
		require.NoError(t, f.persist.persistChain(t.Context(), chain))
		require.Nil(t, f.persist.pending)
		require.Equal(t, f.persist.ledgerTip, f.tips(t)[2])
		require.Equal(t, f.persist.events, f.coldEvents(t, f.persist.opts))
	})
	t.Run("all prior", func(t *testing.T) {
		f := newLedgerChainFixture(t)
		chain := f.chain(t)
		prior := f.tips(t)
		f.fixture.mailbox.remote = &ledgerChainLostReplyTransport{transportx: f.fixture.mailbox.remote}
		err := f.persist.persistChain(t.Context(), chain)
		require.ErrorIs(t, err, errChoreographyAtomicUnresolved)
		require.ErrorIs(t, err, gitx.ErrPushUnknown)
		require.Equal(t, prior, f.tips(t))
		require.NotNil(t, f.persist.pending)
		pendingLedgers := slices.Clone(f.persist.pending.newLedgers)
		require.Equal(t, chain[0].NewTaskOID, f.persist.pendingTaskOID(chain[0].Identity))
		require.Equal(t, chain[1].Event.AssignmentOID, f.persist.pendingClaimAssignmentOID(chain[1].Identity))
		require.ErrorContains(t, f.persist.persistChain(t.Context(), chain[:1]), choreographyLedgerPendingCASErr)
		require.NoError(t, f.persist.persistChain(t.Context(), chain))
		require.Equal(t, pendingLedgers[len(pendingLedgers)-1], f.tips(t)[2])
		require.Equal(t, f.persist.events, f.coldEvents(t, f.persist.opts))
	})
	t.Run("mixed", func(t *testing.T) {
		f := newLedgerChainFixture(t)
		chain := f.chain(t)
		prior := f.tips(t)
		f.fixture.mailbox.remote = &ledgerChainLostReplyTransport{transportx: f.fixture.mailbox.remote, applied: 1}
		err := f.persist.persistChain(t.Context(), chain)
		require.ErrorIs(t, err, errChoreographyAtomicUnresolved)
		tips := f.tips(t)
		require.NotEqual(t, prior[0], tips[0])
		require.Equal(t, prior[1:], tips[1:])
		require.NotNil(t, f.persist.pending)
		require.Equal(t, prior[2], f.persist.ledgerTip)
		require.ErrorContains(t, f.persist.persistChain(t.Context(), chain[1:]), choreographyLedgerPendingCASErr)
	})
}

// ledgerChainUnreadTransport applies its first push but reports its outcome
// unknown, as a lost reply does, and answers its first listing with an error,
// so the push's outcome stays unknown although the push landed.
type ledgerChainUnreadTransport struct {
	transportx
	pushes   int
	listings int
}

func (u *ledgerChainUnreadTransport) PushAtomicAdvances(ctx context.Context, endpoint string,
	refs []gitx.BranchAdvance) error {
	u.pushes++
	if err := u.transportx.PushAtomicAdvances(ctx, endpoint, refs); err != nil || u.pushes > 1 {
		return err
	}
	return gitx.ErrPushUnknown
}

var errLedgerChainListingLost = errors.New("listing lost")

func (u *ledgerChainUnreadTransport) ListRemoteHeadsExact(ctx context.Context, endpoint string,
	branches []string) ([]gitx.RemoteHead, error) {
	u.listings++
	if u.listings == 1 {
		return nil, errLedgerChainListingLost
	}
	return u.transportx.ListRemoteHeadsExact(ctx, endpoint, branches)
}

// TestLedgerChainIsIndexedOnlyWhenItsLastCommitIs: a reader that replayed
// the landed transaction only as far as its first event (the second does not
// replay) has not indexed the transaction. The retry of the pending
// transaction must not report it written.
func TestLedgerChainIsIndexedOnlyWhenItsLastCommitIs(t *testing.T) {
	f := newLedgerChainFixture(t)
	chain := f.chain(t)
	spec := f.specs[ledgerChainTaskB]
	// A correctly signed event the reader refuses on replay: a terminal whose
	// decision commit is not a decision.
	forged, err := f.fixture.mailbox.commitMessage(t.Context(), choreographyClaimKind,
		[]byte(`{"forged":true}`), []string{spec.ReservationOID}, nil)
	require.NoError(t, err)
	chain[1] = choreographyLedgerMutation{Identity: "forged-terminal", TaskBranch: spec.Branch,
		OldTaskOID: spec.ReservationOID, NewTaskOID: forged,
		Event: ChoreographyEvent{Kind: ChoreographyTerminal, Task: spec.Task, Attempt: 1,
			Node: "node-a", TaskOID: forged, PriorTaskOID: spec.ReservationOID}}
	f.fixture.mailbox.remote = &ledgerChainUnreadTransport{transportx: f.fixture.mailbox.remote}
	err = f.persist.persistChain(t.Context(), chain)
	require.ErrorIs(t, err, errChoreographyAtomicUnresolved)
	require.Equal(t, f.persist.pending.newLedger(), f.tips(t)[2], "the push landed")
	_, err = f.persist.ReadEvents(t.Context(), ChoreographyEventCursor{}, ledgerChainEventLimit)
	require.Error(t, err, "the reader replays the first event and refuses the second")
	_, firstIndexed := f.persist.eventIndex[f.persist.pending.newLedgers[0]]
	require.True(t, firstIndexed)
	err = f.persist.persistChain(t.Context(), chain)
	require.ErrorContains(t, err, choreographyLedgerPendingCASErr)
	require.NotNil(t, f.persist.pending)
}

// TestLedgerChainRejectsAGapInOneRef: an event that leases a ref on another
// OID than the one an earlier event of the same transaction leaves is not a
// transaction; nothing is written.
func TestLedgerChainRejectsAGapInOneRef(t *testing.T) {
	f := newLedgerChainFixture(t)
	chain := f.chain(t)
	prior := f.tips(t)
	second := f.claimMutation(t, ledgerChainTaskA)
	err := f.persist.persistChain(t.Context(), []choreographyLedgerMutation{chain[0], second})
	require.ErrorContains(t, err, choreographyLedgerTaskTipDiffersFromSignedHistoryErr)
	require.Nil(t, f.persist.pending)
	require.Equal(t, prior, f.tips(t))
}
