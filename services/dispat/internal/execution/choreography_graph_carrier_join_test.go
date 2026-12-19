// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	joinTestCarrierBytes = 1 << 22
	// choreographyRejectedMessageFragment is what a reservation that is not
	// the expected task's says when it is verified.
	choreographyRejectedMessageFragment = "rejected"
)

// joinRoundTripCounter counts the remote round trips of one store: every
// listing and every fetch, and how many of the fetches carried task refs.
type joinRoundTripCounter struct {
	transportx
	listings, fetches, taskRefFetches atomic.Int64
}

func (c *joinRoundTripCounter) ListRemoteHeads(ctx context.Context, remote, pattern string) ([]gitx.RemoteHead, error) {
	c.listings.Add(1)
	return c.transportx.ListRemoteHeads(ctx, remote, pattern)
}

func (c *joinRoundTripCounter) ListRemoteHeadsExact(ctx context.Context, remote string,
	branches []string) ([]gitx.RemoteHead, error) {
	c.listings.Add(1)
	return c.transportx.ListRemoteHeadsExact(ctx, remote, branches)
}

func (c *joinRoundTripCounter) FetchRefs(ctx context.Context, remote string, branches []string) error {
	c.fetches.Add(1)
	if slices.ContainsFunc(branches, func(branch string) bool { return strings.HasPrefix(branch, reservationBranchPrefix) }) {
		c.taskRefFetches.Add(1)
	}
	return c.transportx.FetchRefs(ctx, remote, branches)
}

// newJoinGraphFixture initializes a complete signed graph of count
// independent tasks on a shared remote, as the first node leaves it.
func newJoinGraphFixture(t testing.TB, count int) graphCarrierFixture {
	t.Helper()
	return newJoinGraphFixtureWithRefs(t, count, func([]gitx.CreateRef) {})
}

// newJoinGraphFixtureWithRefs lets a test change the task refs it pushes.
func newJoinGraphFixtureWithRefs(t testing.TB, count int, shape func([]gitx.CreateRef)) graphCarrierFixture {
	t.Helper()
	f := newMailboxFixture(t)
	binding := ChoreographyRunBinding{Run: "run", Generation: "generation", PlanDigest: "plan"}
	bootstrap, err := f.mailbox.commitMessage(t.Context(), choreographyBootstrapKind, []byte(`{"run":"run"}`), nil, nil)
	require.NoError(t, err)
	templates := make([]ChoreographyCompiledTemplate, 0, count)
	specs := make([]ChoreographyTaskSpec, 0, count)
	refs := make([]gitx.CreateRef, 0, count+1)
	for index := range count {
		template := ChoreographyCompiledTemplate{Task: fmt.Sprintf("p%03d:build", index), Kind: KindBuild, Weight: 1,
			Frame: &AssignmentFrame{Commands: []string{"build"}}}
		templateDigest, err := DigestChoreographyCompiledTemplate(template)
		require.NoError(t, err)
		spec := ChoreographyTaskSpec{Task: template.Task, Kind: template.Kind, Weight: 1,
			Budget: ChoreographyBudgetBuild, Placement: PlacementWorker,
			Branch: FormatChoreographyTaskBranch(binding.Run, template.Task), TemplateDigest: templateDigest}
		reservation := &Reservation{Header: Header{Protocol: ChoreographyProtocolVersion,
			Kind: spec.Kind, Run: binding.Run, Generation: binding.Generation, PlanDigest: binding.PlanDigest,
			Task: spec.Task, Attempt: 1, Branch: spec.Branch, IssuedAt: time.Now().UTC().Format(time.RFC3339)},
			BootstrapOID: bootstrap, MaxAttempts: maxPlacementAttempts}
		spec.ReservationOID, err = f.mailbox.PrepareChoreographyReservation(t.Context(), reservation)
		require.NoError(t, err)
		templates, specs = append(templates, template), append(specs, spec)
		refs = append(refs, gitx.CreateRef{Branch: spec.Branch, OID: spec.ReservationOID})
	}
	binding.GraphDigest, err = DigestChoreographyLogicalGraph(ChoreographyLogicalGraphInventory{
		Binding: binding, AlgorithmVersion: ChoreographyGraphAlgorithmVersion,
		SemanticGraphDigest: "semantic-typed-graph", Tasks: specs, Templates: templates})
	require.NoError(t, err)
	ledger, err := PrepareChoreographyLedgerRoot(t.Context(), ChoreographyLedgerRootOptions{
		Mailbox: f.mailbox, Binding: binding, BootstrapOID: bootstrap,
		Roster: ChoreographyRuntimeRoster{Nodes: []ChoreographyRuntimeNode{{Name: "first", Platform: "linux/amd64",
			Capacity: 1, First: true, AuthorityID: "0123456789abcdef0123456789abcdef"},
			{Name: "peer", Platform: "linux/amd64", Capacity: 1, AuthorityID: "11111111111111111111111111111111"}},
			Budgets: []ChoreographyRuntimeBudget{{Name: ChoreographyBudgetBuild, Capacity: 1}}}})
	require.NoError(t, err)
	shape(refs)
	refs = append(refs, gitx.CreateRef{Branch: ledger.Branch, OID: ledger.OID})
	for batch := range slices.Chunk(refs, gitx.MaxTransportBatch) {
		require.NoError(t, f.git.PushCreateAtomic(t.Context(), f.endpoint, batch))
	}
	carrier := ChoreographyGraphCarrier{ChoreographyRunBinding: binding, BootstrapOID: bootstrap,
		AlgorithmVersion: ChoreographyGraphAlgorithmVersion, SemanticGraphDigest: "semantic-typed-graph",
		Tasks: specs, Templates: templates}
	carrier.LogicalDescriptorDigest, carrier.ManifestDigest, err = digestChoreographyGraphCarrier(carrier)
	require.NoError(t, err)
	require.NoError(t, validateChoreographyGraphCarrier(carrier))
	document, err := json.Marshal(carrier)
	require.NoError(t, err)
	root, err := f.mailbox.commitMessage(t.Context(), choreographyGraphRootKind, document, []string{bootstrap}, nil)
	require.NoError(t, err)
	require.NoError(t, f.git.PushCreateAtomic(t.Context(), f.endpoint, []gitx.CreateRef{
		{Branch: FormatChoreographyGraphRootBranch(binding.Run), OID: root}}))
	event := ChoreographyEvent{Sequence: 1, Kind: ChoreographyInitializationComplete,
		Task: choreographyRunTaskID, TaskOID: root, GraphRootOID: root}
	document, err = json.Marshal(choreographyLedgerRecord{ChoreographyRunBinding: binding, Sequence: 1, Event: &event})
	require.NoError(t, err)
	complete, err := f.mailbox.commitMessage(t.Context(), choreographyLedgerKind, document, []string{ledger.OID, root}, nil)
	require.NoError(t, err)
	require.NoError(t, f.git.PushAtomicAdvances(t.Context(), f.endpoint, []gitx.BranchAdvance{
		{Branch: ledger.Branch, ExpectedOld: ledger.OID, OID: complete}}))
	return graphCarrierFixture{endpoint: f, binding: binding, bootstrap: bootstrap, root: root,
		ledgerRoot: ledger.OID, complete: complete, carrier: carrier}
}

// joinGraph verifies the graph from a cold peer store and counts what it cost.
func joinGraph(t testing.TB, f graphCarrierFixture) (*joinRoundTripCounter, error) {
	t.Helper()
	peer := f.endpoint.second(t)
	counter := &joinRoundTripCounter{transportx: peer.mailbox.remote}
	peer.mailbox.remote = counter
	// A node joins under one join read step, as handleCompiledNotice does.
	carrier, root, err := peer.mailbox.ReadChoreographyGraphCarrier(withJoinReadStep(t.Context()), f.binding, f.bootstrap, joinTestCarrierBytes)
	if err == nil {
		require.Equal(t, f.root, root)
		require.Len(t, carrier.Tasks, len(f.carrier.Tasks))
	}
	return counter, err
}

func TestGraphCarrierJoinFetchesEveryTaskRefInTransportBatches(t *testing.T) {
	listings := map[int]int64{}
	for _, count := range []int{3, gitx.MaxTransportBatch + 1} {
		f := newJoinGraphFixture(t, count)
		counter, err := joinGraph(t, f)
		require.NoError(t, err)
		batches := int64((count + gitx.MaxTransportBatch - 1) / gitx.MaxTransportBatch)
		require.Equal(t, batches, counter.taskRefFetches.Load(),
			"%d task refs are fetched per transport batch, not per ref", count)
		listings[count] = counter.listings.Load()
	}
	require.Equal(t, listings[3], listings[gitx.MaxTransportBatch+1], "the listings of a join do not grow with its tasks")
}

func TestGraphCarrierJoinStillVerifiesEveryTaskRoot(t *testing.T) {
	f := newJoinGraphFixtureWithRefs(t, 3, func(refs []gitx.CreateRef) {
		refs[2].OID = refs[0].OID
	})
	_, err := joinGraph(t, f)
	require.ErrorContains(t, err, choreographyRejectedMessageFragment,
		"a task ref whose root is another task's reservation fails the join")
}

// BenchmarkJoinVerification measures one cold join of a complete graph: the
// git processes it starts, and its remote round trips (listings and fetches).
func BenchmarkJoinVerification(b *testing.B) {
	for _, count := range []int{16, 64} {
		b.Run(fmt.Sprintf("tasks=%d", count), func(b *testing.B) {
			f := newJoinGraphFixture(b, count)
			var invocations, listings, fetches int64
			for range b.N {
				before := gitx.GitInvocations()
				counter, err := joinGraph(b, f)
				if err != nil {
					b.Fatal(err)
				}
				invocations += int64(gitx.GitInvocations() - before)
				listings += counter.listings.Load()
				fetches += counter.fetches.Load()
			}
			b.ReportMetric(float64(invocations)/float64(b.N), "git-processes/join")
			b.ReportMetric(float64(listings+fetches)/float64(b.N), "round-trips/join")
			b.ReportMetric(float64(fetches)/float64(b.N), "fetches/join")
		})
	}
}

// TestGraphCarrierJoinReadsGraphAndLedgerOnce: within a join's read step the
// graph and ledger branches are listed together and fetched together once,
// however many checks of the join read them, so a join costs two listings
// (those branches and the task refs) and two fetches.
func TestGraphCarrierJoinReadsGraphAndLedgerOnce(t *testing.T) {
	counter, err := joinGraph(t, newJoinGraphFixture(t, 16))
	require.NoError(t, err)
	require.Equal(t, int64(2), counter.listings.Load(), "one listing of graph and ledger, one of the task refs")
	require.Equal(t, int64(2), counter.fetches.Load(), "one fetch of graph and ledger, one of the task refs")
}
