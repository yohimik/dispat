// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRefusedClaimDecisionSpanOverrideOnlyShortensTheSpan(t *testing.T) {
	original := refusedClaimDecisionSpanOverride
	t.Cleanup(func() { refusedClaimDecisionSpanOverride = original })

	shorter := refusedClaimDecisionSpan - unstoredDecisionPoll
	refusedClaimDecisionSpanOverride = shorter.String()
	require.Equal(t, shorter, refusedClaimDecisionSpanOf(refusedClaimDecisionSpan))

	longer := refusedClaimDecisionSpan + unstoredDecisionPoll
	refusedClaimDecisionSpanOverride = longer.String()
	require.Equal(t, refusedClaimDecisionSpan, refusedClaimDecisionSpanOf(refusedClaimDecisionSpan),
		"an override cannot extend the definitive stop span")
}
