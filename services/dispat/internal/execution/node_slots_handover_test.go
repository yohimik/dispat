//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const handoverTestEvidence = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"

// handoverTestIntent is a peer claim's lease intent for one task of one run.
func handoverTestIntent(task string, weight int) NodeSlotIntent {
	return handoverTestIntentFor(ChoreographyRunBinding{Run: "run", Generation: "generation",
		PlanDigest: "plan", GraphDigest: "graph"}, "node", task, weight)
}

func handoverTestIntentFor(binding ChoreographyRunBinding, node, task string, weight int) NodeSlotIntent {
	return NodeSlotIntent{Run: binding.Run, Task: task, Attempt: 1, Weight: weight,
		Recovery: &NodeSlotRecoveryLocator{Binding: binding, CanonicalEndpoint: "file:///canonical",
			BootstrapOID: strings.Repeat("a", 40), TaskBranch: FormatChoreographyTaskBranch(binding.Run, task),
			Kind: KindBuild, AssignmentOID: strings.Repeat("b", 40), ExpectedLedgerOID: strings.Repeat("c", 40),
			ProposalDigest: strings.Repeat("d", 64), Node: node}}
}

type handoverJournal struct {
	t    *testing.T
	root string
	cap  int
	a    *NodeSlotAuthority
}

func newHandoverJournal(t *testing.T, capacity int) *handoverJournal {
	root := t.TempDir()
	require.NoError(t, os.Chmod(root, 0o700))
	j := &handoverJournal{t: t, root: root, cap: capacity}
	j.reopen()
	return j
}

func (j *handoverJournal) reopen() {
	a, err := OpenNodeSlotAuthority(j.t.Context(), j.root, "node", j.cap)
	require.NoError(j.t, err)
	j.a = a
}

func (j *handoverJournal) reserve(task string, weight int) NodeSlotLease {
	lease, ok, err := j.a.TryReserve(j.t.Context(), handoverTestIntent(task, weight))
	require.NoError(j.t, err)
	require.True(j.t, ok)
	return lease
}

func (j *handoverJournal) handOver(from NodeSlotLease, task string, weight int) (NodeSlotLease, bool) {
	lease, ok, err := j.a.TryReserveHandover(j.t.Context(), from, handoverTestIntent(task, weight))
	require.NoError(j.t, err)
	return lease, ok
}

func (j *handoverJournal) release(lease NodeSlotLease) {
	require.NoError(j.t, j.a.ReleaseSettled(j.t.Context(), lease.ID, handoverTestEvidence))
}

func (j *handoverJournal) summary() nodeSlotSummary {
	var summary nodeSlotSummary
	document, err := os.ReadFile(filepath.Join(j.a.dir, nodeSlotSummaryFileName))
	require.NoError(j.t, err)
	require.NoError(j.t, json.Unmarshal(document, &summary))
	return summary
}

// requireUsed asserts the used capacity from the summary and from a fresh
// audit of the held leases, the reopening included.
func (j *handoverJournal) requireUsed(used, version int, held ...NodeSlotLease) {
	j.t.Helper()
	summary := j.summary()
	require.Equal(j.t, used, summary.Used)
	require.Equal(j.t, version, summary.Version)
	leases, err := j.a.Held(j.t.Context())
	require.NoError(j.t, err)
	require.ElementsMatch(j.t, held, leases)
	j.reopen()
	leases, err = j.a.Held(j.t.Context())
	require.NoError(j.t, err)
	require.ElementsMatch(j.t, held, leases)
}

// TestNodeSlotHandoverCountsSharedWeightOnceInEveryOrder: a one-slot node's
// continuation takes over the finishing lease's weight; the node's used
// capacity is 1 throughout, whichever of the two is released first, and
// the summary carries the hand-over version exactly while the pair exists.
func TestNodeSlotHandoverCountsSharedWeightOnceInEveryOrder(t *testing.T) {
	for _, successorFirst := range []bool{false, true} {
		j := newHandoverJournal(t, 1)
		finishing := j.reserve("build", 1)
		_, ok, err := j.a.TryReserve(t.Context(), handoverTestIntent("next", 1))
		require.NoError(t, err)
		require.False(t, ok, "an ordinary reservation finds the slot full")
		next, ok := j.handOver(finishing, "next", 1)
		require.True(t, ok)
		j.requireUsed(1, nodeSlotHandoverVersion, finishing, next)
		_, ok, err = j.a.TryReserve(t.Context(), handoverTestIntent("other", 1))
		require.NoError(t, err)
		require.False(t, ok, "shared weight leaves no slot free")
		first, second := finishing, next
		if successorFirst {
			first, second = next, finishing
		}
		j.release(first)
		j.requireUsed(1, nodeSlotVersion, second)
		j.release(second)
		j.requireUsed(0, nodeSlotVersion)
	}
}

// TestNodeSlotHandoverGrowsUsedCapacityOnlyByTheExcessWeight: weights that
// differ share the smaller one; a release frees only what the other lease
// does not hold, and a hand-over whose excess does not fit is refused.
func TestNodeSlotHandoverGrowsUsedCapacityOnlyByTheExcessWeight(t *testing.T) {
	type step struct {
		finishing, next, usedAfterHandOver, usedAfterFinishing, usedAfterNext int
	}
	for _, c := range []step{
		{finishing: 2, next: 3, usedAfterHandOver: 3, usedAfterFinishing: 3, usedAfterNext: 2},
		{finishing: 3, next: 1, usedAfterHandOver: 3, usedAfterFinishing: 1, usedAfterNext: 3},
		{finishing: 2, next: 2, usedAfterHandOver: 2, usedAfterFinishing: 2, usedAfterNext: 2},
	} {
		for _, successorFirst := range []bool{false, true} {
			j := newHandoverJournal(t, 3)
			finishing := j.reserve("build", c.finishing)
			next, ok := j.handOver(finishing, "next", c.next)
			require.True(t, ok, "%+v", c)
			j.requireUsed(c.usedAfterHandOver, nodeSlotHandoverVersion, finishing, next)
			if successorFirst {
				j.release(next)
				j.requireUsed(c.usedAfterNext, nodeSlotVersion, finishing)
				continue
			}
			j.release(finishing)
			j.requireUsed(c.usedAfterFinishing, nodeSlotVersion, next)
		}
	}
	j := newHandoverJournal(t, 2)
	finishing := j.reserve("build", 1)
	other := j.reserve("other", 1)
	_, ok := j.handOver(finishing, "next", 2)
	require.False(t, ok, "an excess of 1 does not fit a full node")
	j.requireUsed(2, nodeSlotVersion, finishing, other)
	next, ok := j.handOver(finishing, "next", 1)
	require.True(t, ok)
	j.requireUsed(2, nodeSlotHandoverVersion, finishing, other, next)
}

// TestNodeSlotHandoverIsOneHopAtATime: a lease takes part in one hand-over
// at a time; a successor hands over in its turn once its predecessor's
// release removed the first record, so a chain hands over at every step.
func TestNodeSlotHandoverIsOneHopAtATime(t *testing.T) {
	j := newHandoverJournal(t, 1)
	first := j.reserve("one", 1)
	second, ok := j.handOver(first, "two", 1)
	require.True(t, ok)
	_, ok = j.handOver(first, "other", 1)
	require.False(t, ok, "a predecessor hands over once")
	_, ok = j.handOver(second, "three", 1)
	require.False(t, ok, "a successor whose predecessor is held does not hand over")
	j.release(first)
	third, ok := j.handOver(second, "three", 1)
	require.True(t, ok)
	j.requireUsed(1, nodeSlotHandoverVersion, second, third)
	j.release(second)
	j.requireUsed(1, nodeSlotVersion, third)
	_, ok = j.handOver(first, "four", 1)
	require.False(t, ok, "a released lease hands nothing over")
	_, _, err := j.a.TryReserveHandover(t.Context(), third, handoverTestIntent("three", 1))
	require.Error(t, err, "a lease cannot succeed itself")
	changed := third
	changed.Intent.Weight = 2
	_, _, err = j.a.TryReserveHandover(t.Context(), changed, handoverTestIntent("four", 1))
	require.ErrorContains(t, err, "differs from the held one")
}

// TestNodeSlotHandoverRecoversEveryCrashPoint: a crash between any two
// durable writes of a hand-over or of the release that ends it leaves a
// journal the next open completes to the state the transaction names.
func TestNodeSlotHandoverRecoversEveryCrashPoint(t *testing.T) {
	type crash struct {
		name  string
		steps int
	}
	handOverSteps := []crash{{"write-ahead only", 0}, {"successor lease", 1}, {"record", 2}, {"summary", 3}}
	for _, point := range handOverSteps {
		for _, release := range []string{"", "finishing", "next"} {
			j := newHandoverJournal(t, 1)
			finishing := j.reserve("build", 1)
			next := NodeSlotLease{ID: nodeSlotLeaseID(handoverTestIntent("next", 1)), Intent: handoverTestIntent("next", 1)}
			handover := nodeSlotHandover{Predecessor: finishing, Successor: next}
			txn := nodeSlotTransaction{Kind: nodeSlotHandoverTransactionKind, Lease: next, Handover: &handover,
				Before: 1, After: 1}
			if release == "" {
				j.crashAfter(txn, point.steps)
				j.reopen()
				j.requireUsed(1, nodeSlotHandoverVersion, finishing, next)
				continue
			}
			j.crashAfter(txn, len(handOverSteps))
			released, kept := finishing, next
			if release == "next" {
				released, kept = next, finishing
			}
			summary := j.summary()
			txn, err := j.a.releaseTransaction(summary, released, handoverTestEvidence)
			require.NoError(t, err)
			require.Equal(t, nodeSlotHandoverReleaseTransactionKind, txn.Kind)
			j.crashAfter(txn, point.steps)
			j.reopen()
			j.requireUsed(1, nodeSlotVersion, kept)
		}
	}
}

// crashAfter writes the transaction's write-ahead document and applies its
// first steps by hand, as a process that dies there leaves them.
func (j *handoverJournal) crashAfter(txn nodeSlotTransaction, steps int) {
	j.t.Helper()
	a := j.a
	require.NoError(j.t, a.writeDocument(filepath.Join(a.dir, nodeSlotPendingTransactionFileName), txn))
	writes := []func() error{}
	switch txn.Kind {
	case nodeSlotHandoverTransactionKind:
		writes = append(writes,
			func() error { return a.writeDocument(a.leasePath(txn.Lease.ID), txn.Lease) },
			func() error {
				if err := os.MkdirAll(a.handoverDir(), 0o700); err != nil {
					return err
				}
				return a.writeDocument(a.handoverPath(txn.Lease.ID), *txn.Handover)
			})
	default:
		writes = append(writes,
			func() error { return a.removeDocument(a.leasePath(txn.Lease.ID)) },
			func() error { return a.removeDocument(a.handoverPath(txn.Handover.Successor.ID)) })
	}
	writes = append(writes, func() error {
		summary := j.summary()
		summary.Used = txn.After
		summary.Version, _ = a.resolveSummaryVersion(summary, txn.Kind)
		return a.writeSummary(summary)
	}, func() error { return a.removeDocument(filepath.Join(a.dir, nodeSlotPendingTransactionFileName)) })
	for _, write := range writes[:min(steps, len(writes))] {
		require.NoError(j.t, write())
	}
}

// TestNodeSlotHandoverAuditRefusesAnInconsistentJournal: an open refuses a
// record the summary's version does not announce, a hand-over version
// without a record, and a record that names a lease the journal lacks.
func TestNodeSlotHandoverAuditRefusesAnInconsistentJournal(t *testing.T) {
	setup := func() (*handoverJournal, NodeSlotLease, NodeSlotLease) {
		j := newHandoverJournal(t, 1)
		finishing := j.reserve("build", 1)
		next, ok := j.handOver(finishing, "next", 1)
		require.True(t, ok)
		return j, finishing, next
	}
	j, _, _ := setup()
	summary := j.summary()
	summary.Version = nodeSlotVersion
	require.NoError(t, j.a.writeSummary(summary))
	_, err := OpenNodeSlotAuthority(t.Context(), j.root, "node", 1)
	require.ErrorContains(t, err, "version disagrees")

	j, _, next := setup()
	require.NoError(t, os.Remove(j.a.handoverPath(next.ID)))
	_, err = OpenNodeSlotAuthority(t.Context(), j.root, "node", 1)
	require.ErrorContains(t, err, "version disagrees")

	j, finishing, _ := setup()
	require.NoError(t, os.Remove(j.a.leasePath(finishing.ID)))
	_, err = OpenNodeSlotAuthority(t.Context(), j.root, "node", 1)
	require.ErrorContains(t, err, "does not hold")
}

// TestNodeSlotJournalWithoutHandoverKeepsItsFormat: a journal whose last
// hand-over ended is byte for byte the summary an ordinary journal holds,
// and no transaction of an ordinary journal names a hand-over.
func TestNodeSlotJournalWithoutHandoverKeepsItsFormat(t *testing.T) {
	j := newHandoverJournal(t, 1)
	before, err := os.ReadFile(filepath.Join(j.a.dir, nodeSlotSummaryFileName))
	require.NoError(t, err)
	finishing := j.reserve("build", 1)
	next, ok := j.handOver(finishing, "next", 1)
	require.True(t, ok)
	j.release(finishing)
	j.release(next)
	after, err := os.ReadFile(filepath.Join(j.a.dir, nodeSlotSummaryFileName))
	require.NoError(t, err)
	require.Equal(t, string(before), string(after))
	document, err := json.Marshal(nodeSlotTransaction{Kind: nodeSlotReserveTransactionKind, Lease: finishing})
	require.NoError(t, err)
	require.NotContains(t, string(document), "handover")
}

// TestNodeSlotHandoverVersionStaysWhileAnotherRecordRemains: on a node of
// two slots with two hand-overs, ending one keeps the hand-over version
// for the other; ending the last writes the ordinary version again.
func TestNodeSlotHandoverVersionStaysWhileAnotherRecordRemains(t *testing.T) {
	j := newHandoverJournal(t, 2)
	first, second := j.reserve("one", 1), j.reserve("two", 1)
	third, ok := j.handOver(first, "three", 1)
	require.True(t, ok)
	fourth, ok := j.handOver(second, "four", 1)
	require.True(t, ok)
	j.requireUsed(2, nodeSlotHandoverVersion, first, second, third, fourth)
	j.release(first)
	j.requireUsed(2, nodeSlotHandoverVersion, second, third, fourth)
	j.release(fourth)
	j.requireUsed(2, nodeSlotVersion, second, third)
}
