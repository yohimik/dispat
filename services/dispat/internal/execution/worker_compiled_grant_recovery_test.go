//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCompiledGrantWithoutAnExactUsableFrameKeepsItsPhysicalLease(t *testing.T) {
	fixture := newCompiledRefreshFixture(t)
	ctx := t.Context()
	lost := errors.New("claim reply unavailable")
	fixture.client.claim = func(p ChoreographyClaimProposal) (ChoreographyReceipt, error) {
		fixture.proposals = append(fixture.proposals, p)
		return ChoreographyReceipt{}, lost
	}
	progress, err := fixture.worker.pickCompiledTasks(ctx, fixture.run)
	require.ErrorIs(t, err, lost)
	require.False(t, progress)
	require.Len(t, fixture.proposals, 1)
	proposal := fixture.proposals[0]
	pending := fixture.run.pending[proposal.Task]
	require.NotNil(t, pending)

	query, err := FormatClaimReceiptQuery(proposal)
	require.NoError(t, err)
	accepted := ChoreographyReceipt{ChoreographyRunBinding: proposal.ChoreographyRunBinding,
		Kind: choreographyClaimKind, Task: proposal.Task, Attempt: proposal.Attempt, Node: proposal.Node,
		Branch: proposal.Branch, GraphRootOID: proposal.GraphRootOID, ProposalID: proposal.ProposalID,
		ProposalDigest: query.ProposalDigest, OID: "durable-claim", Accepted: true}

	for _, tc := range []struct {
		name        string
		receipt     ChoreographyReceipt
		interpreted *InterpretedRun
		want        string
	}{
		{name: "missing assignment", receipt: accepted, want: compiledNoticeIdentityError},
		{name: "different graph", receipt: func() ChoreographyReceipt {
			bad := accepted
			bad.GraphRootOID = "other-graph"
			return bad
		}(), want: compiledNoticeIdentityError},
		{name: "cannot verify interpreted frame", receipt: func() ChoreographyReceipt {
			complete := accepted
			complete.AssignmentOID = "assignment"
			return complete
		}(), interpreted: &InterpretedRun{}, want: interpretedReadyFrameMissingError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture.run.interpreted = tc.interpreted
			fixture.client.claim = func(got ChoreographyClaimProposal) (ChoreographyReceipt, error) {
				require.Equal(t, proposal, got, "recovery must repeat the exact proposal")
				return tc.receipt, nil
			}
			state, err := fixture.worker.settleCompiledClaim(ctx, fixture.run, pending)
			require.ErrorContains(t, err, tc.want)
			require.Equal(t, compiledClaimUnsettled, state)
			require.Same(t, pending, fixture.run.pending[proposal.Task])
			require.Empty(t, fixture.worker.claimed)
			held, err := fixture.worker.NodeSlots.Held(ctx)
			require.NoError(t, err)
			require.Equal(t, []NodeSlotLease{pending.lease}, held)
		})
	}

	fixture.run.interpreted = nil
	fixture.client.claim = func(got ChoreographyClaimProposal) (ChoreographyReceipt, error) {
		require.Equal(t, proposal, got)
		refused := fixture.refusal(t, proposal, ChoreographyRefusalCapacity)
		refused.CapacityScope, refused.Budget = compiledCapacityScopeNode, ChoreographyBudgetBuild
		return refused, nil
	}
	state, err := fixture.worker.settleCompiledClaim(ctx, fixture.run, pending)
	require.NoError(t, err)
	require.Equal(t, compiledClaimSettled, state)
	require.Empty(t, fixture.run.pending)
	require.Equal(t, compiledParkedCapacity{scope: compiledCapacityScopeNode, resource: fixture.worker.Node},
		fixture.run.parked[proposal.Task])
	fixture.requireNoHeldSlots(t)
}
