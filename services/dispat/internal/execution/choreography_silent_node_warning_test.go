// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func TestChoreographyWarnsOnceForEachEligibleNodeHoldingExpiry(t *testing.T) {
	s, broker, start := newChoreographyElapsedAdmissionFixture(t)
	var logs bytes.Buffer
	broker.log = zerolog.New(&logs)
	join := s.join(t, choreographyMembershipErrorsLate, choreographyMembershipErrorsLateAuthority,
		"join-for-expiry-warning", start.OID, s.late)
	receipt, err := broker.AdmitNode(t.Context(), join)
	require.NoError(t, err)
	require.True(t, receipt.Accepted)
	logs.Reset()
	for range 2 {
		requireNoClaimDisposition(t, broker.ExpireUnclaimed(t.Context(), s.graph.spec.Task),
			choreographyNoClaimDispositionEligible)
	}
	var warning map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(logs.String()), "\n") {
		if line == "" {
			continue
		}
		var entry map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &entry))
		if entry["level"] == "warn" {
			require.Nil(t, warning, "the warning must occur once per task")
			warning = entry
		}
	}
	requireWarningShape(t, warning, s.graph.spec.Task)
	require.Equal(t, receipt.Cursor.OID, s.ledgerTip(t), "checking expiry must not append a ledger event")
}

func requireWarningShape(t *testing.T, warning map[string]any, taskID string) {
	t.Helper()
	require.NotNil(t, warning, "expiry should warn when eligible nodes keep the task waiting")
	require.Equal(t, taskID, warning["task"])
	members, ok := warning["eligibleNodes"].([]any)
	require.True(t, ok, "warn entry: %v", warning)
	require.Len(t, members, 2)
	for index, node := range []string{choreographyMembershipErrorsLate, choreographyMembershipErrorsPeer} {
		member, ok := members[index].(map[string]any)
		require.True(t, ok)
		require.Equal(t, node, member["node"])
		require.Contains(t, member, "sinceLastActivity")
	}
}
