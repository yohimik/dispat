// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// claimAheadFixture is a node of capacity 2 in a run of independent tasks a
// and b of weight 1, c of weight 2 and d and e of weight 1, under a budget
// that never binds.
type claimAheadFixture struct {
	persist *GitChoreographyPersist
	opts    FirstNodeBrokerOptions
	broker  *FirstNodeBroker
	specs   map[string]ChoreographyTaskSpec
}

func newClaimAheadFixture(t *testing.T, isSigned bool) claimAheadFixture {
	t.Helper()
	_, persist, _, _ := newChoreographyLedgerFixtureWithSettings(t, choreographyLedgerFixtureSettings{
		AuthorityID: "0123456789abcdef0123456789abcdef", AdmissionSeconds: choreographyTestAdmissionSeconds, Capacity: 2,
		Protocol: ChoreographyDependencyScopedProtocolVersion,
		Tasks:    []ChoreographyTaskSpec{{Task: "a"}, {Task: "b"}, {Task: "c", Weight: 2}, {Task: "d"}, {Task: "e"}}})
	opts := choreographyFixtureBrokerOptions(persist)
	opts.Members[0].Capacity = 2
	opts.NodeCapacity = map[string]int{"node-a": 2}
	opts.Budgets = map[string]int{"build": 10}
	opts.ClaimsAhead = isSigned
	broker, err := RecoverFirstNodeBroker(t.Context(), opts)
	require.NoError(t, err)
	specs := make(map[string]ChoreographyTaskSpec, len(persist.opts.Tasks))
	for _, spec := range persist.opts.Tasks {
		specs[spec.Task] = spec
	}
	return claimAheadFixture{persist: persist, opts: opts, broker: broker, specs: specs}
}

func (f claimAheadFixture) claim(t *testing.T, task string) ChoreographyReceipt {
	t.Helper()
	spec := f.specs[task]
	proposal := ChoreographyClaimProposal{ChoreographyRunBinding: f.persist.opts.Binding, Task: task,
		Attempt: 1, Node: "node-a", Branch: spec.Branch, ExpectedOID: spec.ReservationOID,
		InputsDigest: spec.InputsDigest, PickupID: NewChoreographyPickupID(), ProposalID: "ahead-" + task}
	completeChoreographyFixtureClaim(t, f.persist, &proposal)
	receipt, err := f.broker.AcceptClaim(t.Context(), proposal)
	require.NoError(t, err)
	return receipt
}

func (f claimAheadFixture) charges() (int, choreographyClaimAhead, bool) {
	f.broker.mu.Lock()
	defer f.broker.mu.Unlock()
	ahead, held := f.broker.claimsHeldAhead["node-a"]
	return f.broker.nodeUsed["node-a"], ahead, held
}

// TestClaimHeldAheadIsAdmittedOnlyWhereAChargedClaimCanCarryIt: with the
// node's capacity full, a claim beyond it is admitted as held ahead only in a
// run that signs claims held ahead, only where a charged claim of the node
// is at least as heavy, and only one at a time; the node's charge never
// exceeds its capacity, while the run budget counts every claim.
func TestClaimHeldAheadIsAdmittedOnlyWhereAChargedClaimCanCarryIt(t *testing.T) {
	f := newClaimAheadFixture(t, true)
	require.True(t, f.claim(t, "a").Accepted)
	require.True(t, f.claim(t, "b").Accepted)
	used, _, held := f.charges()
	require.Equal(t, 2, used)
	require.False(t, held)

	heavy := f.claim(t, "c")
	require.True(t, heavy.Refused, "no charged claim of weight 2 carries c")
	assert.Equal(t, []string{ChoreographyRefusalCapacity, choreographyGitRefusalNodeScope},
		[]string{heavy.RefusalReason, heavy.CapacityScope})

	ahead := f.claim(t, "d")
	require.True(t, ahead.Accepted)
	used, heldAhead, held := f.charges()
	assert.Equal(t, 2, used, "the claim held ahead is counted apart")
	require.True(t, held)
	assert.Equal(t, choreographyClaimAhead{task: "d", claim: ahead.OID, weight: 1}, heldAhead)
	f.broker.mu.Lock()
	budget := f.broker.used["build"]
	f.broker.mu.Unlock()
	assert.Equal(t, 3, budget, "the run budget counts the claim held ahead as any claim")

	second := f.claim(t, "e")
	require.True(t, second.Refused, "a node holds one claim ahead at a time")
	assert.Equal(t, []string{ChoreographyRefusalCapacity, choreographyGitRefusalNodeScope},
		[]string{second.RefusalReason, second.CapacityScope})
}

// TestClaimBeyondCapacityIsRefusedWhereTheRunDoesNotSignClaimsAhead: the
// rule before claims held ahead, kept where the bootstrap lacks the field.
func TestClaimBeyondCapacityIsRefusedWhereTheRunDoesNotSignClaimsAhead(t *testing.T) {
	f := newClaimAheadFixture(t, false)
	require.True(t, f.claim(t, "a").Accepted)
	require.True(t, f.claim(t, "b").Accepted)
	refused := f.claim(t, "d")
	require.True(t, refused.Refused)
	assert.Equal(t, []string{ChoreographyRefusalCapacity, choreographyGitRefusalNodeScope},
		[]string{refused.RefusalReason, refused.CapacityScope})
	used, _, held := f.charges()
	assert.Equal(t, 2, used)
	assert.False(t, held)
}

// TestClaimHeldAheadReplaysOnlyUnderItsBootstrapField: a first node that
// restarts rebuilds the same charges; one that does not count claims held
// ahead refuses the replay at that claim before deciding anything.
func TestClaimHeldAheadReplaysOnlyUnderItsBootstrapField(t *testing.T) {
	f := newClaimAheadFixture(t, true)
	require.True(t, f.claim(t, "a").Accepted)
	require.True(t, f.claim(t, "b").Accepted)
	ahead := f.claim(t, "d")
	require.True(t, ahead.Accepted)

	restarted, err := NewGitChoreographyPersist(f.persist.opts)
	require.NoError(t, err)
	opts := f.opts
	opts.Persist = restarted
	recovered, err := RecoverFirstNodeBroker(t.Context(), opts)
	require.NoError(t, err)
	assert.Equal(t, 2, recovered.nodeUsed["node-a"])
	assert.Equal(t, choreographyClaimAhead{task: "d", claim: ahead.OID, weight: 1}, recovered.claimsHeldAhead["node-a"])

	earlier, err := NewGitChoreographyPersist(f.persist.opts)
	require.NoError(t, err)
	opts.Persist, opts.ClaimsAhead = earlier, false
	_, err = RecoverFirstNodeBroker(t.Context(), opts)
	require.ErrorContains(t, err, choreographyReplayClaimError)
}

// TestClaimHeldAheadTakesOverTheNextReleasedWeight: the release of another
// claim of the node of at least its weight carries the claim held ahead, so
// the node's charge stays at its capacity; its own release before that frees
// nothing of the node's capacity.
func TestClaimHeldAheadTakesOverTheNextReleasedWeight(t *testing.T) {
	for _, test := range []struct {
		name     string
		released []string
		used     []int
	}{
		{name: "predecessor first", released: []string{"a", "d", "b"}, used: []int{2, 1, 0}},
		{name: "claim held ahead first", released: []string{"d", "a", "b"}, used: []int{2, 1, 0}},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newClaimAheadFixture(t, true)
			claims := map[string]string{}
			for _, task := range []string{"a", "b", "d"} {
				receipt := f.claim(t, task)
				require.True(t, receipt.Accepted)
				claims[task] = receipt.OID
			}
			for index, task := range test.released {
				f.broker.mu.Lock()
				f.broker.releaseNodeClaimLocked("node-a", f.broker.tasks[task], claims[task])
				f.broker.mu.Unlock()
				used, _, held := f.charges()
				assert.Equal(t, test.used[index], used, "after the release of %s", task)
				assert.False(t, held, "after the release of %s", task)
			}
		})
	}
}

// TestLighterReleaseLeavesTheClaimHeldAheadApart: a release lighter than
// the claim held ahead frees its own weight and leaves the claim apart.
func TestLighterReleaseLeavesTheClaimHeldAheadApart(t *testing.T) {
	broker := &FirstNodeBroker{nodeCaps: map[string]int{"node-a": 3}, nodeUsed: map[string]int{"node-a": 3},
		claimsHeldAhead: map[string]choreographyClaimAhead{"node-a": {task: "heavy", claim: "claim-heavy", weight: 2}}}
	light := &indexedChoreographyTask{spec: ChoreographyTaskSpec{Task: "light", Weight: 1}}
	broker.releaseNodeClaimLocked("node-a", light, "claim-light")
	assert.Equal(t, 2, broker.nodeUsed["node-a"])
	assert.Contains(t, broker.claimsHeldAhead, "node-a")
}
