// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestClaimReplayVerifyErrorsRefusesUnreadableClaims replays an accepted
// claim event whose signed claim cannot be read as a claim.
func TestClaimReplayVerifyErrorsRefusesUnreadableClaims(t *testing.T) {
	_, persist, _, spec := newChoreographyLedgerFixture(t)
	rows := []struct {
		name string
		oid  func() string
		want string
	}{
		{name: "claim missing", oid: func() string { return blockedVerifyErrorsMissingOID }},
		{name: "claim of another kind", want: choreographyClaimReplayIdentityError, oid: func() string {
			return blockedVerifyErrorsCommit(t, persist, choreographyBlockedKind, []byte(`{}`))
		}},
		{name: "claim with unknown fields", want: "unknown field", oid: func() string {
			return blockedVerifyErrorsCommit(t, persist, choreographyClaimKind, []byte(`{"unknown":true}`))
		}},
		{name: "claim of nobody", want: choreographyClaimReplayIdentityError, oid: func() string {
			return blockedVerifyErrorsCommit(t, persist, choreographyClaimKind, ChoreographyClaimProposal{Task: spec.Task})
		}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			event := ChoreographyEvent{Kind: ChoreographyClaimAccepted, Task: spec.Task, Attempt: 1, TaskOID: row.oid()}
			err := persist.verifyAcceptedClaimEvent(t.Context(), event, persist.opts.Ledger.OID)
			if row.want == "" {
				require.Error(t, err)
				return
			}
			require.ErrorContains(t, err, row.want)
		})
	}
}
