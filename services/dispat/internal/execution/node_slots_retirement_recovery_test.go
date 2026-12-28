//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

const nodeSlotRetirementRecoveryBlockerText = "retirement journal path is occupied"

func TestColdNodeSlotRetirementKeepsWeightUntilDispositionIsDurable(t *testing.T) {
	fixture := newNodeSlotColdRecoveryFixture(t)
	lease := fixture.reserve(fixture.intent)
	fixture.stopClaimsAndReopen()
	ctx := t.Context()
	authority := fixture.worker.NodeSlots
	stop, err := fixture.persist.LedgerHead(ctx)
	require.NoError(t, err)
	disposition := NodeSlotRetirementDisposition{Lease: lease, Evidence: stop.OID}
	recover := func(ctx context.Context, recovered NodeSlotLease, evidence string) error {
		t.Helper()
		require.Equal(t, lease, recovered)
		require.Equal(t, stop.OID, evidence)
		return authority.DisposeRetirementLease(ctx, NodeSlotRetirementDisposition{Lease: recovered, Evidence: evidence})
	}

	stale := disposition
	stale.Lease.Intent.Weight += nodeSlotMinimumWeight
	require.EqualError(t, authority.DisposeRetirementLease(ctx, stale), nodeSlotRetirementProofInvalid)
	stored, err := authority.RetirementDispositions(ctx, lease.Intent.Run)
	require.NoError(t, err)
	require.Empty(t, stored)
	fixture.requireFull(lease)

	runDir := authority.retirementDirectory(lease.Intent.Run)
	require.NoError(t, os.Remove(runDir))
	require.NoError(t, os.WriteFile(runDir, []byte(nodeSlotRetirementRecoveryBlockerText), nodeSlotPrivateFileMode))
	err = fixture.worker.RecoverHeldNodeSlotsForRetirement(ctx, lease.Intent.Run, recover)
	require.EqualError(t, err, nodeSlotDirectoryNotPrivateErrorText)
	fixture.requireFull(lease)
	contents, err := os.ReadFile(runDir)
	require.NoError(t, err)
	require.Equal(t, nodeSlotRetirementRecoveryBlockerText, string(contents))

	require.NoError(t, os.Remove(runDir))
	require.NoError(t, fixture.worker.RecoverHeldNodeSlotsForRetirement(ctx, lease.Intent.Run, recover))
	reopened, err := OpenNodeSlotAuthority(ctx, fixture.root, fixture.worker.Node, nodeSlotDurableFullWeight)
	require.NoError(t, err)
	stored, err = reopened.RetirementDispositions(ctx, lease.Intent.Run)
	require.NoError(t, err)
	require.Equal(t, []NodeSlotRetirementDisposition{disposition}, stored)
	require.FileExists(t, filepath.Join(runDir, lease.ID+nodeSlotDocumentExtensionText))
	held, err := reopened.Held(ctx)
	require.NoError(t, err)
	require.Equal(t, []NodeSlotLease{fixture.control}, held)
}
