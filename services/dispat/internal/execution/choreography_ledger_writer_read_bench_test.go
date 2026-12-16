// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// BenchmarkFirstNodeFeedRead reads the signed feed and one task's events
// through the first node's own persistence, as /events and an observer do,
// and reports the Git processes and ledger listings each read starts.
func BenchmarkFirstNodeFeedRead(b *testing.B) {
	_, reader, opts := newExecutionStartFixture(b)
	writerOptions := reader.opts
	writerOptions.IsLedgerWriter = true
	writer, err := NewGitChoreographyPersist(writerOptions)
	require.NoError(b, err)
	opts.Persist = writer
	broker, err := NewFirstNodeBroker(opts)
	require.NoError(b, err)
	head, err := broker.StartExecution(b.Context())
	require.NoError(b, err)
	b.ResetTimer()
	before := gitx.GitInvocations()
	for range b.N {
		if _, err := writer.ReadEvents(b.Context(), ChoreographyEventCursor{}, choreographyLedgerPageMaxEvents); err != nil {
			b.Fatal(err)
		}
		if _, err := writer.TaskEventsThrough(b.Context(), choreographyRunTaskID,
			ChoreographyEventCursor{OID: writer.opts.Ledger.OID}, head); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(gitx.GitInvocations()-before)/float64(b.N), "git-invocations/read")
}
