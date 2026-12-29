// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

func TestSignedNoClaimVerificationRejectsTheWrongTaskEvidence(t *testing.T) {
	fixture, persist, _, spec := newChoreographyLedgerFixture(t,
		ChoreographyTaskSpec{Task: "build", Package: "core"})
	ctx := t.Context()
	start := choreographyFixtureStartCursor(t, persist)
	document := choreographyNoClaimErrorsOutcome(t, persist, spec)
	expired, err := persist.PersistNoClaim(ctx, document)
	require.NoError(t, err)
	page, err := persist.ReadEvents(ctx, start, 4)
	require.NoError(t, err)
	require.Len(t, page.Events, 1)
	signed := page.Events[0]
	require.Equal(t, ChoreographyNoClaimExpired, signed.Kind)
	require.Equal(t, expired, signed.TaskOID)
	require.NoError(t, persist.verifyNoClaimEvent(ctx, signed))

	for _, tc := range []struct {
		name   string
		change func(*ChoreographyEvent)
		want   string
	}{
		{"foreign initial tip", func(event *ChoreographyEvent) { event.PriorTaskOID = expired }, choreographyNoClaimPriorReason},
		{"unrecorded retry", func(event *ChoreographyEvent) { event.Attempt++ }, choreographyNoClaimRetryBaseError},
		{"missing object", func(event *ChoreographyEvent) { event.TaskOID = strings.Repeat("a", len(expired)) }, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := signed
			tc.change(&bad)
			err := persist.verifyNoClaimEvent(ctx, bad)
			require.Error(t, err)
			if tc.want != "" {
				require.ErrorContains(t, err, tc.want)
			}
		})
	}

	// A well-formed first-node message of another kind cannot stand in for
	// the expiry even when it carries the right parent and content.
	bytes, err := json.Marshal(document)
	require.NoError(t, err)
	other, err := fixture.mailbox.commitMessage(ctx, choreographyDecisionKind, bytes,
		[]string{spec.ReservationOID}, nil)
	require.NoError(t, err)
	bad := signed
	bad.TaskOID = other
	require.ErrorContains(t, persist.verifyNoClaimEvent(ctx, bad), choreographyNoClaimKindReason)

	for _, tc := range []struct {
		task      string
		placement Placement
		local     bool
		want      string
	}{
		{"local", PlacementOrchestrator, true, choreographyNoClaimAuthorityReason},
		{"not-placed", Placement("not-placed"), false, choreographyNoClaimPlacementReason},
	} {
		badSpec := spec
		badSpec.Task, badSpec.Placement, badSpec.LocalAuthority = tc.task, tc.placement, tc.local
		persist.tasks[tc.task] = badSpec
		bad = signed
		bad.Task = tc.task
		require.ErrorContains(t, persist.verifyNoClaimEvent(ctx, bad), tc.want)
	}

	require.NoError(t, persist.verifyNoClaimEvent(ctx, signed))
	require.Equal(t, expired, remoteChoreographyOID(t, fixture, spec.Branch))
	require.Equal(t, page.Head.OID, remoteChoreographyOID(t, fixture, persist.opts.Ledger.Branch))
}

type noClaimVerificationFaultTransport struct {
	transportx
	branch string
	err    error
}

func (f noClaimVerificationFaultTransport) ListRemoteHeads(ctx context.Context, remote, pattern string) ([]gitx.RemoteHead, error) {
	if pattern == "refs/heads/"+f.branch {
		return nil, f.err
	}
	return f.transportx.ListRemoteHeads(ctx, remote, pattern)
}

func TestSignedNoClaimSettlementRequiresTheCurrentReadableTaskTip(t *testing.T) {
	fixture, persist, _, spec := newChoreographyLedgerFixture(t,
		ChoreographyTaskSpec{Task: "build", Package: "core"})
	ctx := t.Context()
	expired, err := persist.PersistNoClaim(ctx, choreographyNoClaimErrorsOutcome(t, persist, spec))
	require.NoError(t, err)
	head, err := persist.LedgerHead(ctx)
	require.NoError(t, err)

	// These are the fields a valid prospective ledger event would carry.
	event := ChoreographyEvent{Kind: ChoreographyNoClaimPackageSettled, Task: spec.Task,
		TaskOID: expired, PriorTaskOID: expired, GraphRootOID: persist.opts.GraphRootOID,
		Attempt: 1, Package: spec.Package, PackageOutcome: choreographyNoClaimPackageFailed,
		BlockedBy: choreographyNoClaimCause(spec.Placement)}
	require.NoError(t, persist.verifyNoClaimPackageSettlementEvent(ctx, event))

	impossible := event
	impossible.PackageOutcome = ""
	require.ErrorContains(t, persist.verifyNoClaimPackageSettlementEvent(ctx, impossible), choreographyNoClaimStateError)
	missing := event
	missing.Attempt++
	require.ErrorContains(t, persist.verifyNoClaimPackageSettlementEvent(ctx, missing), choreographyNoClaimStateError)

	remote := fixture.mailbox.remote
	failure := errors.New("task branch cannot be listed")
	fixture.mailbox.remote = noClaimVerificationFaultTransport{transportx: remote, branch: spec.Branch, err: failure}
	require.ErrorIs(t, persist.verifyNoClaimPackageSettlementEvent(ctx, event), failure)
	fixture.mailbox.remote = remote

	// A fetched and properly signed expiry can be historical. A later exact
	// tip is grounds to refuse this settlement.
	later, err := fixture.mailbox.commitMessage(ctx, choreographyDecisionKind, []byte("{}"), []string{expired}, nil)
	require.NoError(t, err)
	require.NoError(t, remote.PushAdvance(ctx, fixture.mailbox.endpoint, later, spec.Branch, expired))
	require.ErrorContains(t, persist.verifyNoClaimPackageSettlementEvent(ctx, event), choreographyNoClaimStateError)
	require.Equal(t, later, remoteChoreographyOID(t, fixture, spec.Branch))
	require.Equal(t, head.OID, remoteChoreographyOID(t, fixture, persist.opts.Ledger.Branch))
}
