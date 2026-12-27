//go:build linux

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

func TestRetainedSweepPreservesItsSealUntilThePhysicalAuthorityCanReopen(t *testing.T) {
	f := newRetainedSweepReplayFixture(t, nil)
	ctx := t.Context()
	identity := f.armedIdentity(f.options.BootstrapOID, f.options.Ledger.OID)
	f.save(t, identity)
	before, err := f.persist.LedgerHead(ctx)
	require.NoError(t, err)

	goodConfig := os.Getenv("XDG_CONFIG_HOME")
	require.NotEmpty(t, goodConfig)
	badConfig := filepath.Join(t.TempDir(), "not-a-directory")
	require.NoError(t, os.WriteFile(badConfig, []byte("unavailable slot directory"), 0o600))
	t.Setenv("XDG_CONFIG_HOME", badConfig)
	cold := f.cold()
	t.Cleanup(cold.git.CloseLocalRemotes)
	require.ErrorContains(t, cold.reconcilePriorFirstRun(ctx), "opening retained first-node capacity")
	f.requireRetained(t, identity)
	sealed, err := f.persist.ReadEvents(ctx, before, 4)
	require.NoError(t, err)
	require.Len(t, sealed.Events, 2)
	require.Equal(t, execution.ChoreographyRunSealed, sealed.Events[1].Kind)

	t.Setenv("XDG_CONFIG_HOME", goodConfig)
	require.NoError(t, cold.reconcilePriorFirstRun(ctx))
	require.Equal(t, sealed.Head.OID, recordGit(t, f.remote, "rev-parse", f.options.Ledger.Branch))
	require.NoFileExists(t, filepath.Join(filepath.Dir(f.journal.dir), firstRunJournalActiveLocatorFileName))
}
