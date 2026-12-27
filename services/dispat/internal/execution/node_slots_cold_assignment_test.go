//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func TestColdNodeSlotDoesNotReleaseWithUnverifiedAssignmentLocator(t *testing.T) {
	ctx := t.Context()
	fixture := newCompiledStageRecoveryFixture(t, KindBuild)
	head, err := fixture.persist.LedgerHead(ctx)
	require.NoError(t, err)
	proposal, claim := fixture.acceptClaim(t)
	query, err := FormatClaimReceiptQuery(proposal)
	require.NoError(t, err)
	peer := fixture.mailbox.second(t)
	storeFailure := errors.New("retained checkout cannot open its store")
	for _, tc := range []struct {
		name, reason string
		alter        func(*NodeSlotIntent)
	}{
		{"missing retained assignment", "held node slot assignment is unavailable", func(i *NodeSlotIntent) { i.Recovery.AssignmentOID = strings.Repeat("d", 40) }},
		{"assignment for another weight", nodeSlotAssignmentLocatorMismatchErrorText, func(i *NodeSlotIntent) { i.Weight++ }},
		{"assignment for another node", nodeSlotRunEndpointMismatchErrorText, func(i *NodeSlotIntent) { i.Recovery.Node = "other-node" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			require.NoError(t, os.Chmod(root, 0o700))
			intent := NodeSlotIntent{Run: proposal.Run, Task: proposal.Task, Attempt: proposal.Attempt,
				Weight: fixture.provider.Weight, PickupID: proposal.PickupID, Recovery: &NodeSlotRecoveryLocator{
					Binding: fixture.binding, CanonicalEndpoint: fixture.mailbox.endpoint, BootstrapOID: fixture.persist.opts.BootstrapOID,
					TaskBranch: proposal.Branch, Kind: KindBuild, AssignmentOID: claim.AssignmentOID,
					ExpectedLedgerOID: head.OID, ProposalDigest: query.ProposalDigest, Node: proposal.Node}}
			tc.alter(&intent)
			authority, err := OpenNodeSlotAuthority(ctx, root, proposal.Node, intent.Weight)
			require.NoError(t, err)
			lease, acquired, err := authority.TryReserve(ctx, intent)
			require.NoError(t, err)
			require.True(t, acquired)
			cold, err := OpenNodeSlotAuthority(ctx, root, proposal.Node, intent.Weight)
			require.NoError(t, err)
			worker := &Worker{Node: proposal.Node, NodeSlots: cold, Mailbox: peer.mailbox,
				Report: NodeReport{Limits: TransferLimits{MaxManifestBytes: 1 << 20, MaxPackBytes: 1 << 20}},
				Log:    zerolog.Nop()}
			require.ErrorContains(t, worker.RecoverHeldNodeSlotsForRun(ctx, ""), nodeSlotRecoveryRunMissingErrorText)
			worker.PrepareStore = func(context.Context) error { return storeFailure }
			require.NoError(t, worker.RecoverHeldNodeSlotsForRun(ctx, "unrelated-run"))
			if intent.Recovery.Node == proposal.Node {
				require.ErrorIs(t, worker.RecoverHeldNodeSlots(ctx), storeFailure)
			}
			worker.PrepareStore = nil
			require.ErrorContains(t, worker.RecoverHeldNodeSlots(ctx), tc.reason)
			held, err := cold.Held(ctx)
			require.NoError(t, err)
			require.Equal(t, []NodeSlotLease{lease}, held)
			_, acquired, err = cold.TryReserve(ctx, NodeSlotIntent{Run: "rival-run", Task: "other:build", Attempt: 1, Weight: 1})
			require.NoError(t, err)
			require.False(t, acquired)
		})
	}
}
