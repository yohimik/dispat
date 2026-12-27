// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

func TestChoreographySettlementPreviewLeavesSignedHistoryIntact(t *testing.T) {
	const earlierTask = "earlier:build"
	const earlierPackage = "earlier"
	earlier := ChoreographyEvent{Kind: ChoreographyNoClaimExpired, Sequence: 1, LedgerOID: "event-one",
		Task: earlierTask, Package: earlierPackage, TaskOID: "earlier-tip", Attempt: 1}
	signedEarlier := earlier
	signedEarlier.Kind, signedEarlier.Sequence, signedEarlier.LedgerOID = ChoreographyNoClaimPackageSettled, 2, "event-two"
	signedEarlier.PackageOutcome = repeatedSettlementFailed
	terminal := ChoreographyEvent{Kind: ChoreographyTerminal, Sequence: 3, LedgerOID: "event-three",
		Task: repeatedSettlementTask, Package: repeatedSettlementPackage, TaskOID: "task-terminal",
		Attempt: 1, ResultReceiptOID: "result-receipt", Succeeded: true}
	reader := &bindingCacheEventReader{events: []ChoreographyEvent{earlier, signedEarlier, terminal}}
	cache, err := NewChoreographyBindingCache(ChoreographyBindingCacheOptions{
		Binding: brokerErrorsBinding(), LedgerRootOID: "ledger-root", Reader: reader, Mailbox: &GitMailbox{},
		MaxDocumentBytes: choreographyBindingSettlementDocumentLimit,
		Tasks: []ChoreographyTaskSpec{
			{Task: earlierTask, Package: earlierPackage}, {Task: repeatedSettlementTask, Package: repeatedSettlementPackage},
		},
		Accumulate: func(_ string, _ map[string][]plan.Output, own []plan.Output) ([]plan.Output, error) { return own, nil },
	})
	require.NoError(t, err)
	require.NoError(t, cache.sync(t.Context()))
	require.Len(t, cache.settlements, 1, "an earlier task already populated signed history")
	require.True(t, cache.pendingTask[terminal.Task])

	draft := ChoreographyEvent{Kind: ChoreographyTaskPackageSettled, Task: terminal.Task, Package: terminal.Package,
		TaskOID: terminal.TaskOID, PriorTaskOID: terminal.TaskOID, Attempt: terminal.Attempt}
	for range 2 {
		restore, err := cache.applyPendingSettlement(t.Context(), draft)
		require.NoError(t, err)
		assert.False(t, cache.pendingTask[terminal.Task], "the draft makes the predecessor available to this capture")
		restore()
		assert.True(t, cache.pendingTask[terminal.Task])
		assert.Len(t, cache.settlements, 1, "the draft never enters signed history")
	}

	signed := draft
	signed.Sequence, signed.LedgerOID, signed.GraphRootOID = 4, "event-four", "signed-root"
	reader.events = append(reader.events, signed)
	require.NoError(t, cache.sync(t.Context()))
	require.False(t, cache.pendingTask[terminal.Task])
	require.Len(t, cache.settlements, 2)
}
