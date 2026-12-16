// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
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
