// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMailboxOnlyAdvertisesACompleteSlotChainWithTheExpectedOldTip(t *testing.T) {
	first := newMailboxFixture(t)
	ctx := t.Context()
	run, node := FormatRunID(), "peer"
	branch := FormatSlotBranch(node, run, 0)
	notice := SlotNotice{Header: Header{Protocol: ChoreographyProtocolVersion, Kind: KindSlot,
		Run: run, Node: node, Branch: branch}}
	initial, err := first.mailbox.PrepareSlotNotice(ctx, &notice, "")
	require.NoError(t, err)
	require.NoError(t, first.git.PushCreate(ctx, first.endpoint, initial, branch))

	empty, err := first.mailbox.AdvanceChain(ctx, branch, initial, nil)
	require.ErrorContains(t, err, mailboxNoStepsError)
	require.Empty(t, empty)
	require.Equal(t, initial, remoteChoreographyOID(t, first, branch))
	noNotice, err := first.mailbox.PrepareSlotNotice(ctx, nil, initial)
	require.ErrorContains(t, err, "a slot notice is required")
	require.Empty(t, noNotice)

	notice.Sequence = 1
	firstStep, err := json.Marshal(notice)
	require.NoError(t, err)
	notice.Sequence = 2
	secondStep, err := json.Marshal(notice)
	require.NoError(t, err)
	valid := []MessageStep{{Kind: MessageSlot, Document: firstStep}, {Kind: MessageSlot, Document: secondStep}}

	// A local failure preparing the second value cannot expose the first
	// value, even though that value's object was already saved.
	bad := append([]MessageStep(nil), valid...)
	bad[1].Kind = MessageKind("invalid/folder")
	partial, err := first.mailbox.AdvanceChain(ctx, branch, initial, bad)
	require.Error(t, err)
	require.NotErrorAs(t, err, new(*messagePushError))
	require.Empty(t, partial)
	require.Equal(t, initial, remoteChoreographyOID(t, first, branch))

	// Another writer advances the ref while this writer has an older tip.
	// A complete chain based on that older tip may not replace the winner.
	otherNotice := notice
	otherNotice.Sequence = 7
	other, err := first.mailbox.PrepareSlotNotice(ctx, &otherNotice, initial)
	require.NoError(t, err)
	require.NoError(t, first.git.PushAdvance(ctx, first.endpoint, other, branch, initial))
	partial, err = first.mailbox.AdvanceChain(ctx, branch, initial, valid)
	var refused *messagePushError
	require.ErrorAs(t, err, &refused)
	require.Equal(t, pushNotLanded, refused.resolution)
	require.Empty(t, partial)
	require.Equal(t, other, remoteChoreographyOID(t, first, branch))

	// A retry using the actual tip publishes both successive parents.
	otherNotice.Sequence = 8
	firstStep, err = json.Marshal(otherNotice)
	require.NoError(t, err)
	otherNotice.Sequence = 9
	secondStep, err = json.Marshal(otherNotice)
	require.NoError(t, err)
	applied, err := first.mailbox.AdvanceChain(ctx, branch, other,
		[]MessageStep{{Kind: MessageSlot, Document: firstStep}, {Kind: MessageSlot, Document: secondStep}})
	require.NoError(t, err)
	require.Len(t, applied, 2)
	require.Equal(t, applied[1], remoteChoreographyOID(t, first, branch))
	for index, parent := range []string{other, applied[0]} {
		parents, err := first.git.CommitParents(ctx, applied[index])
		require.NoError(t, err)
		require.Equal(t, []string{parent}, parents)
	}
}
