// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// listingCountingTransport counts the listings of the remote a mailbox makes,
// whether a git process or the remote's ref files answered them.
type listingCountingTransport struct {
	transportx
	listings int
}

func (c *listingCountingTransport) ListRemoteHeads(ctx context.Context, remote, pattern string) ([]gitx.RemoteHead, error) {
	c.listings++
	return c.transportx.ListRemoteHeads(ctx, remote, pattern)
}

func (c *listingCountingTransport) ListRemoteHeadsExact(ctx context.Context, remote string,
	branches []string) ([]gitx.RemoteHead, error) {
	c.listings++
	return c.transportx.ListRemoteHeadsExact(ctx, remote, branches)
}

// countFeedReads reads the feed reads times and answers how many git
// processes the reads started and how many listings of the remote they made.
func countFeedReads(t *testing.T, persist *GitChoreographyPersist, reads int) (uint64, int) {
	t.Helper()
	mailbox := persist.opts.Mailbox
	counting := &listingCountingTransport{transportx: mailbox.remote}
	mailbox.remote = counting
	defer func() { mailbox.remote = counting.transportx }()
	before := gitx.GitInvocations()
	for range reads {
		page, err := persist.ReadEvents(t.Context(), ChoreographyEventCursor{}, choreographyLedgerPageMaxEvents)
		require.NoError(t, err)
		require.Len(t, page.Events, 2)
		_, err = persist.TaskEventsThrough(t.Context(), choreographyRunTaskID,
			ChoreographyEventCursor{OID: persist.opts.Ledger.OID}, page.Head)
		require.NoError(t, err)
	}
	return gitx.GitInvocations() - before, counting.listings
}

// TestChoreographyLedgerWriterAnswersFeedReadsFromItsReadBackEvents: the
// first node's own persistence answers feed reads from the events it read
// back after its pushes, so a feed read starts no Git process and lists
// nothing, however many reads (or tasks and events behind them) there are.
// Any other reader still lists the remote ledger on every read. Listings are
// counted at the mailbox's transport, whether git or the ref files answer
// them.
func TestChoreographyLedgerWriterAnswersFeedReadsFromItsReadBackEvents(t *testing.T) {
	_, reader, opts := newExecutionStartFixture(t)
	writerOptions := reader.opts
	writerOptions.IsLedgerWriter = true
	writer, err := NewGitChoreographyPersist(writerOptions)
	require.NoError(t, err)
	opts.Persist = writer
	broker, err := NewFirstNodeBroker(opts)
	require.NoError(t, err)
	_, err = broker.StartExecution(t.Context())
	require.NoError(t, err)

	for _, reads := range []int{4, 32} {
		processes, listings := countFeedReads(t, writer, reads)
		require.Zero(t, processes, "%d reads by the writer", reads)
		require.Zero(t, listings, "%d reads by the writer", reads)
		_, listings = countFeedReads(t, reader, reads)
		require.GreaterOrEqual(t, listings, 2*reads, "%d reads by another reader", reads)
	}

	// A fresh writer has not replayed the remote yet: its first read lists it.
	restarted, err := NewGitChoreographyPersist(writerOptions)
	require.NoError(t, err)
	_, listings := countFeedReads(t, restarted, 1)
	require.Positive(t, listings)
	processes, listings := countFeedReads(t, restarted, 1)
	require.Zero(t, processes)
	require.Zero(t, listings)
}

// choreographyUnreadPushTransport applies an atomic push but reports its
// outcome unknown, and fails the remote listings right after it, so the
// writer cannot read its own push back: the push stays pending.
type choreographyUnreadPushTransport struct {
	transportx
	failedListings int
}

func (t *choreographyUnreadPushTransport) PushAtomicAdvances(ctx context.Context, endpoint string,
	refs []gitx.BranchAdvance) error {
	if err := t.transportx.PushAtomicAdvances(ctx, endpoint, refs); err != nil {
		return err
	}
	t.failedListings = choreographyUnreadPushFailedListings
	return gitx.ErrPushUnknown
}

func (t *choreographyUnreadPushTransport) ListRemoteHeads(ctx context.Context, remote,
	pattern string) ([]gitx.RemoteHead, error) {
	if t.failedListings > 0 {
		t.failedListings--
		return nil, errChoreographyUnreadPushListing
	}
	return t.transportx.ListRemoteHeads(ctx, remote, pattern)
}

func (t *choreographyUnreadPushTransport) ListRemoteHeadsExact(ctx context.Context, endpoint string,
	branches []string) ([]gitx.RemoteHead, error) {
	return listExactThroughPatterns(ctx, t, endpoint, branches)
}

const choreographyUnreadPushFailedListings = 3

var errChoreographyUnreadPushListing = errors.New("listing unavailable")

// TestChoreographyLedgerWriterListsTheRemoteWhileAPushIsPending: the writer
// answers feed reads from its index only between pushes it has read back. A
// push that landed on the remote but whose outcome the writer could not read
// stays pending, and the next feed read lists the remote and returns the
// event the push wrote, which the index alone does not hold.
func TestChoreographyLedgerWriterListsTheRemoteWhileAPushIsPending(t *testing.T) {
	_, reader, opts := newExecutionStartFixture(t)
	writerOptions := reader.opts
	writerOptions.IsLedgerWriter = true
	writer, err := NewGitChoreographyPersist(writerOptions)
	require.NoError(t, err)
	opts.Persist = writer
	broker, err := NewFirstNodeBroker(opts)
	require.NoError(t, err)
	_, err = broker.StartExecution(t.Context())
	require.NoError(t, err)
	before, err := writer.ReadEvents(t.Context(), ChoreographyEventCursor{}, choreographyLedgerPageMaxEvents)
	require.NoError(t, err)

	mailbox := writer.opts.Mailbox
	durable := mailbox.remote
	mailbox.remote = &choreographyUnreadPushTransport{transportx: durable}
	err = writer.persistAtomic(t.Context(), choreographyLedgerMutation{
		Identity: "pending-push", NewTaskOID: writer.opts.GraphRootOID,
		Event: ChoreographyEvent{Kind: ChoreographyMemberCapacityChanged, Task: choreographyMembershipTaskID,
			Node: "another-node", TaskOID: writer.opts.GraphRootOID}})
	require.Error(t, err, "the push's outcome could not be read back")
	require.NotNil(t, writer.pending)
	mailbox.remote = durable

	page, err := writer.ReadEvents(t.Context(), ChoreographyEventCursor{}, choreographyLedgerPageMaxEvents)
	require.NoError(t, err)
	require.Len(t, page.Events, len(before.Events)+1, "the read listed the remote and found the pushed event")
	require.Equal(t, ChoreographyMemberCapacityChanged, page.Events[len(before.Events)].Kind)
}
