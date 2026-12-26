// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	blockedVerifyErrorsMissingOID = "0123456789012345678901234567890123456789"
	blockedVerifyErrorsPackage    = "core"
	blockedVerifyErrorsFailed     = "failed"
	blockedVerifyErrorsAttempt    = 1
	blockedVerifyErrorsLaterTry   = 2
)

// blockedVerifyErrorsCommit signs one message in the persist's own store and
// returns its commit, standing in for a canonical object a peer reads.
func blockedVerifyErrorsCommit(t *testing.T, persist *GitChoreographyPersist, kind MessageKind,
	document any, parents ...string) string {
	t.Helper()
	data, ok := document.([]byte)
	if !ok {
		var err error
		data, err = json.Marshal(document)
		require.NoError(t, err)
	}
	oid, err := persist.opts.Mailbox.commitMessage(t.Context(), kind, data, parents, nil)
	require.NoError(t, err)
	return oid
}

// TestBlockedVerifyErrorsRefusesEveryUnprovenBlock replays one Blocked
// ledger event per row whose signed task terminal fails one rule.
func TestBlockedVerifyErrorsRefusesEveryUnprovenBlock(t *testing.T) {
	_, persist, binding, spec := newChoreographyLedgerFixture(t)
	evidence := func(reservation string) *ChoreographyLocalFailureEvidence {
		return &ChoreographyLocalFailureEvidence{Part: choreographyFailurePartPrelude,
			ErrorSHA256: strings.Repeat("a", choreographyFailureDigestHexSize), ReservationOID: reservation}
	}
	outcome := func(prior string, attempt int, local *ChoreographyLocalFailureEvidence) ChoreographyBlockedOutcome {
		return ChoreographyBlockedOutcome{ChoreographyRunBinding: binding, Task: spec.Task, Attempt: attempt,
			ExpectedOID: prior, Package: blockedVerifyErrorsPackage, BlockedBy: blockedVerifyErrorsPackage,
			PackageOutcome: blockedVerifyErrorsFailed, LocalFailure: local}
	}
	event := func(oid, prior string, attempt int) ChoreographyEvent {
		return ChoreographyEvent{Kind: ChoreographyBlocked, Task: spec.Task, Attempt: attempt, TaskOID: oid,
			PriorTaskOID: prior, Package: blockedVerifyErrorsPackage, BlockedBy: blockedVerifyErrorsPackage,
			PackageOutcome: blockedVerifyErrorsFailed}
	}
	claimKind := blockedVerifyErrorsCommit(t, persist, choreographyClaimKind, []byte(`{}`))
	rows := []struct {
		name  string
		event func() ChoreographyEvent
		want  string
	}{
		{name: "terminal object missing", want: "",
			event: func() ChoreographyEvent {
				return event(blockedVerifyErrorsMissingOID, spec.ReservationOID, blockedVerifyErrorsAttempt)
			}},
		{name: "terminal of another kind", want: choreographyBlockedVerifyWrongKindError,
			event: func() ChoreographyEvent { return event(claimKind, spec.ReservationOID, blockedVerifyErrorsAttempt) }},
		{name: "failed own package without evidence", want: choreographyBlockedVerifyMissingEvidenceError,
			event: func() ChoreographyEvent {
				oid := blockedVerifyErrorsCommit(t, persist, choreographyBlockedKind,
					outcome(spec.ReservationOID, blockedVerifyErrorsAttempt, nil), spec.ReservationOID)
				return event(oid, spec.ReservationOID, blockedVerifyErrorsAttempt)
			}},
		{name: "evidence of another reservation", want: choreographyBlockedVerifyInvalidEvidenceError,
			event: func() ChoreographyEvent {
				oid := blockedVerifyErrorsCommit(t, persist, choreographyBlockedKind,
					outcome(spec.ReservationOID, blockedVerifyErrorsAttempt, evidence(claimKind)), spec.ReservationOID)
				return event(oid, spec.ReservationOID, blockedVerifyErrorsAttempt)
			}},
		{name: "evidence over a missing reservation", want: "",
			event: func() ChoreographyEvent {
				oid := blockedVerifyErrorsCommit(t, persist, choreographyBlockedKind,
					outcome(blockedVerifyErrorsMissingOID, blockedVerifyErrorsAttempt, evidence(blockedVerifyErrorsMissingOID)))
				return event(oid, blockedVerifyErrorsMissingOID, blockedVerifyErrorsAttempt)
			}},
		{name: "evidence over a claimed task", want: choreographyBlockedVerifyNonInertError,
			event: func() ChoreographyEvent {
				oid := blockedVerifyErrorsCommit(t, persist, choreographyBlockedKind,
					outcome(claimKind, blockedVerifyErrorsAttempt, evidence(claimKind)), claimKind)
				return event(oid, claimKind, blockedVerifyErrorsAttempt)
			}},
		{name: "evidence over another attempt's reservation", want: choreographyBlockedVerifyWrongReservationError,
			event: func() ChoreographyEvent {
				oid := blockedVerifyErrorsCommit(t, persist, choreographyBlockedKind,
					outcome(spec.ReservationOID, blockedVerifyErrorsLaterTry, evidence(spec.ReservationOID)), spec.ReservationOID)
				return event(oid, spec.ReservationOID, blockedVerifyErrorsLaterTry)
			}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			err := persist.verifyBlockedEvent(t.Context(), row.event())
			if row.want == "" {
				require.Error(t, err, "an object the store cannot read proves nothing")
				return
			}
			require.EqualError(t, err, row.want)
		})
	}
}
