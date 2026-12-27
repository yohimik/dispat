// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRefusedClaimDecisionsRecordsARefusalWithoutAnInjectedClock(t *testing.T) {
	var refused refusedClaimDecisions
	refused.init(nil)

	noted := refused.noteRefusal(unstoredDecisionPeer, unstoredDecisionOtherProposal)
	require.True(t, noted.isFirst)
	require.False(t, noted.isLasting)
	entry := refused.byNode[unstoredDecisionPeer]
	require.Equal(t, unstoredDecisionOtherProposal, entry.proposal)
	require.False(t, entry.firstRefuse.IsZero())
	require.Equal(t, entry.firstRefuse, entry.lastRefuse)
}
