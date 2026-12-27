//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

func TestRetainedSweepPreservesLedgerWhenTheProtectedOwnerChanges(t *testing.T) {
	f := newRetainedSweepReplayFixture(t, nil)
	ctx := t.Context()
	identity := f.armedIdentity(f.options.BootstrapOID, f.options.Ledger.OID)
	changed := identity
	changed.Generation = "different-retained-generation"
	require.NoError(t, f.journal.write(changed))
	before, err := f.persist.LedgerHead(ctx)
	require.NoError(t, err)

	cold := f.cold()
	t.Cleanup(cold.git.CloseLocalRemotes)
	err = cold.reconcilePriorSweep(ctx, f.journal, identity)
	require.ErrorContains(t, err, retainedSweepOwnershipLostError)
	require.Equal(t, before.OID, recordGit(t, f.remote, "rev-parse", f.options.Ledger.Branch))
	loaded, err := f.journal.read()
	require.NoError(t, err)
	require.Equal(t, changed, loaded)

	require.NoError(t, f.journal.write(identity))
	require.NoError(t, cold.reconcilePriorSweep(ctx, f.journal, identity))
	page, err := f.persist.ReadEvents(ctx, before, 4)
	require.NoError(t, err)
	require.Len(t, page.Events, 2)
	require.Equal(t, execution.ChoreographyRunStopping, page.Events[0].Kind)
	require.Equal(t, execution.ChoreographyRunSealed, page.Events[1].Kind)
	require.NoFileExists(t, filepath.Join(filepath.Dir(f.journal.dir), firstRunJournalActiveLocatorFileName))
}
