// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRefusedClaimDecisionsRefreshesAnActiveClaimBeforeEviction(t *testing.T) {
	refused, mock := newRefusedClaimDecisions()
	active := unstoredDecisionNode(0)
	refused.noteRefusal(active, unstoredDecisionOtherProposal)
	mock.Advance(unstoredDecisionPoll)
	for index := 1; index < refusedClaimDecisionMemory; index++ {
		refused.noteRefusal(unstoredDecisionNode(index), unstoredDecisionOtherProposal)
	}
	refused.noteRefusal(active, unstoredDecisionOtherProposal)
	mock.Advance(refusedClaimDecisionSpan - unstoredDecisionPoll)
	newcomer := unstoredDecisionNode(refusedClaimDecisionMemory)
	refused.noteRefusal(newcomer, unstoredDecisionOtherProposal)

	_, hasActive := refused.byNode[active]
	require.True(t, hasActive, "the renewed refusal keeps the active claim in a full tracker")
	_, hasNewcomer := refused.byNode[newcomer]
	require.False(t, hasNewcomer, "all tracked refusals are recent enough to retain")
}

func TestRefusedClaimDecisionsEvictsTheLeastRecentlyRefusedClaim(t *testing.T) {
	refused, mock := newRefusedClaimDecisions()
	active := unstoredDecisionNode(0)
	inactive := unstoredDecisionNode(1)
	refused.noteRefusal(active, unstoredDecisionOtherProposal)
	mock.Advance(unstoredDecisionPoll)
	refused.noteRefusal(inactive, unstoredDecisionOtherProposal)
	mock.Advance(unstoredDecisionPoll)
	refused.noteRefusal(active, unstoredDecisionOtherProposal)
	for index := 2; index < refusedClaimDecisionMemory; index++ {
		refused.noteRefusal(unstoredDecisionNode(index), unstoredDecisionOtherProposal)
	}
	mock.Advance(refusedClaimDecisionSpan - unstoredDecisionPoll)
	newcomer := unstoredDecisionNode(refusedClaimDecisionMemory)
	refused.noteRefusal(newcomer, unstoredDecisionOtherProposal)

	_, hasNewcomer := refused.byNode[newcomer]
	require.True(t, hasNewcomer, "the inactive claim makes room for the new node")
	_, hasInactive := refused.byNode[inactive]
	require.False(t, hasInactive, "the claim last refused longest ago leaves the tracker")
	_, hasActive := refused.byNode[active]
	require.True(t, hasActive, "the first refusal was older but the node resubmitted")
}
