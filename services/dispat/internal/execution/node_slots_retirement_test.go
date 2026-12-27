//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRetirementNodeSlotDispositionSurvivesItsInterruptedReturn(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	require.NoError(t, os.Chmod(root, 0o700))
	authority, err := OpenNodeSlotAuthority(ctx, root, "original-node", 2)
	require.NoError(t, err)
	lease, acquired, err := authority.TryReserve(ctx, NodeSlotIntent{Run: "old", Task: "publish", Attempt: 1, Weight: 1})
	require.NoError(t, err)
	require.True(t, acquired)
	other, acquired, err := authority.TryReserve(ctx, NodeSlotIntent{Run: "old", Task: "record", Attempt: 1, Weight: 1})
	require.NoError(t, err)
	require.True(t, acquired)

	dir := authority.retirementDirectory("old")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	orphan := filepath.Join(dir, other.ID+".json.tmp-123")
	require.NoError(t, os.WriteFile(orphan, []byte(`{"lease":`), 0o600))
	disposition := NodeSlotRetirementDisposition{Lease: lease, Claim: strings.Repeat("a", 40), Evidence: strings.Repeat("b", 40)}
	require.NoError(t, authority.writeDocument(filepath.Join(dir, lease.ID+".json"), disposition))

	reopened, err := OpenNodeSlotAuthority(ctx, root, "original-node", 2)
	require.NoError(t, err)
	held, err := reopened.Held(ctx)
	require.NoError(t, err)
	require.ElementsMatch(t, []NodeSlotLease{lease, other}, held)
	dispositions, err := reopened.RetirementDispositions(ctx, "old")
	require.NoError(t, err)
	require.Equal(t, []NodeSlotRetirementDisposition{disposition}, dispositions)

	changed := disposition
	changed.Evidence = strings.Repeat("c", 40)
	require.ErrorContains(t, reopened.DisposeRetirementLease(ctx, changed), "conflicting retirement lease disposition")
	require.NoError(t, reopened.DisposeRetirementLease(ctx, disposition))
	require.NoError(t, reopened.DisposeRetirementLease(ctx, disposition), "lost return reply is idempotent")
	held, err = reopened.Held(ctx)
	require.NoError(t, err)
	require.Equal(t, []NodeSlotLease{other}, held)
	dispositions, err = reopened.RetirementDispositions(ctx, "old")
	require.NoError(t, err)
	require.Equal(t, []NodeSlotRetirementDisposition{disposition}, dispositions)
	require.FileExists(t, orphan)

	require.NoError(t, os.Symlink(orphan, filepath.Join(dir, other.ID+".json.tmp-124")))
	_, err = reopened.RetirementDispositions(ctx, "old")
	require.ErrorContains(t, err, "unsafe")
}
