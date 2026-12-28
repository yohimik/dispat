//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

func TestCheckoutRetirementBoundaryRechecksTheOriginalAuthorityAndItsDurableDispositions(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	require.NoError(t, os.Chmod(root, 0o700))
	original, err := execution.OpenNodeSlotAuthority(ctx, root, "original-node", 2)
	require.NoError(t, err)
	replacement, err := execution.OpenNodeSlotAuthority(ctx, root, "replacement-node", 2)
	require.NoError(t, err)
	proof := retirementSlotProof{run: "old-run", Authority: original.AuthorityID(), original: original}
	foreignProof := proof
	foreignProof.original = replacement
	require.ErrorContains(t, verifyRetirementSlots(ctx, foreignProof), retainedFirstAuthorityMismatchError)

	other, acquired, err := original.TryReserve(ctx, execution.NodeSlotIntent{
		Run: "current-run", Task: "independent-task", Attempt: 1, Weight: 1,
	})
	require.NoError(t, err)
	require.True(t, acquired)
	require.NoError(t, verifyRetirementSlots(ctx, proof), "another run's lease does not belong to this retirement")
	lease, acquired, err := original.TryReserve(ctx, execution.NodeSlotIntent{
		Run: proof.run, Task: "old-record", Attempt: 1, Weight: 1,
	})
	require.NoError(t, err)
	require.True(t, acquired)
	require.ErrorContains(t, verifyRetirementSlots(ctx, proof), lease.Intent.Task)

	disposition := execution.NodeSlotRetirementDisposition{Lease: lease, Evidence: strings.Repeat("a", 40)}
	require.NoError(t, original.DisposeRetirementLease(ctx, disposition))
	require.ErrorContains(t, verifyRetirementSlots(ctx, proof), retirementEvidenceChanged,
		"a checkout proof made before the disposition cannot be reused")
	proof.Dispositions, err = original.RetirementDispositions(ctx, proof.run)
	require.NoError(t, err)
	require.Equal(t, []execution.NodeSlotRetirementDisposition{disposition}, proof.Dispositions)
	require.NoError(t, verifyRetirementSlots(ctx, proof))
	held, err := original.Held(ctx)
	require.NoError(t, err)
	require.Equal(t, []execution.NodeSlotLease{other}, held)
}

func TestCheckoutRetirementBoundaryRequiresTheExactFenceForAProvisionalPeerSlot(t *testing.T) {
	binding := execution.ChoreographyRunBinding{Run: "old-run", Generation: "old-generation"}
	bootstrap := execution.RunBootstrap{ChoreographyRunBinding: binding, CoordinationEndpoint: "file:///mailbox"}
	opened := openedRetainedRelease{bootstrap: bootstrap, retained: execution.RetainedChoreographyIdentity{GraphRootOID: "old-graph"}}
	first := execution.ChoreographyRuntimeNode{Name: "first", AuthorityID: "original-authority"}
	q := retirementSlotQuery{
		opened:   &opened,
		identity: firstRunIdentity{Run: binding.Run, BootstrapOID: "old-bootstrap"},
		stopped:  retirementLedger{head: execution.ChoreographyEventCursor{OID: "signed-stopped-head"}},
	}
	lease := execution.NodeSlotLease{ID: "old-lease", Intent: execution.NodeSlotIntent{
		Run: binding.Run, Task: "core:build", Attempt: 1, PickupID: "old-pickup",
		Recovery: &execution.NodeSlotRecoveryLocator{
			Binding: binding, CanonicalEndpoint: bootstrap.CoordinationEndpoint, GraphRootOID: "old-graph",
			BootstrapOID: q.identity.BootstrapOID, Node: first.Name,
		},
	}}
	_, err := retirementSlotClaim(q, first, lease, "different-fence")
	require.ErrorContains(t, err, lease.Intent.Task)
	claim, err := retirementSlotClaim(q, first, lease, q.stopped.head.OID)
	require.NoError(t, err)
	require.Empty(t, claim, "this exact replay found no accepted claim")
	lease.Intent.Recovery.GraphRootOID = "different-graph"
	_, err = retirementSlotClaim(q, first, lease, q.stopped.head.OID)
	require.ErrorContains(t, err, "another run, ledger, or node")
}
