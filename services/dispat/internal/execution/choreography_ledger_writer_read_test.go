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

// countFeedReadGitInvocations reads the feed reads times and answers how many
// git processes the reads started.
func countFeedReadGitInvocations(t *testing.T, persist *GitChoreographyPersist, reads int) uint64 {
	t.Helper()
	before := gitx.GitInvocations()
	for range reads {
		page, err := persist.ReadEvents(t.Context(), ChoreographyEventCursor{}, choreographyLedgerPageMaxEvents)
		require.NoError(t, err)
		require.Len(t, page.Events, 2)
		_, err = persist.TaskEventsThrough(t.Context(), choreographyRunTaskID,
			ChoreographyEventCursor{OID: persist.opts.Ledger.OID}, page.Head)
		require.NoError(t, err)
	}
	return gitx.GitInvocations() - before
}

// TestChoreographyLedgerWriterAnswersFeedReadsFromItsReadBackEvents: the
// first node's own persistence answers feed reads from the events it read
// back after its pushes, so the Git processes of a feed read do not grow with
// the number of reads (or of tasks and events behind them). Any other reader
// still lists the remote ledger on every read.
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
	// A path remote is listed from its ref files, without a process; with
	// the protocol policy git decides, so a listing is a git process again.
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")

	for _, reads := range []int{4, 32} {
		require.Zero(t, countFeedReadGitInvocations(t, writer, reads), "%d reads by the writer", reads)
		require.GreaterOrEqual(t, countFeedReadGitInvocations(t, reader, reads), uint64(2*reads),
			"%d reads by another reader", reads)
	}

	// A fresh writer has not replayed the remote yet: its first read lists it.
	restarted, err := NewGitChoreographyPersist(writerOptions)
	require.NoError(t, err)
	require.Positive(t, countFeedReadGitInvocations(t, restarted, 1))
	require.Zero(t, countFeedReadGitInvocations(t, restarted, 1))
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
