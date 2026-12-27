// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

func TestCoordinatorCleanupFollowsOnlyReadableFirstParentHistory(t *testing.T) {
	ctx := t.Context()
	fixture := newCoordinatorFixture(t, TransferLimits{MaxManifestBytes: 1 << 20}, answeredPreflight)
	orchestrator := fixture.orchestrator
	coordinator := fixture.coordinator
	var logs bytes.Buffer
	coordinator.Log = zerolog.New(&logs).Level(zerolog.DebugLevel)
	plumbing := gitx.NewPlumbing(orchestrator.git)
	tree := plumbing.MakeTree(ctx, nil)
	root := plumbing.CommitTree(ctx, tree, nil, "coordination-root")
	middle := plumbing.CommitTree(ctx, tree, []string{root}, "coordination-middle")
	last := plumbing.CommitTree(ctx, tree, []string{middle}, "coordination-last")
	foreign := plumbing.CommitTree(ctx, tree, nil, "coordination-foreign-root")
	merged := plumbing.CommitTree(ctx, tree, []string{foreign, last}, "coordination-merge")
	require.NoError(t, plumbing.Err())
	require.NotEmpty(t, merged)
	const node, branch = "build-a", "dispat-cleanup-history"
	require.NoError(t, orchestrator.git.PushCreate(ctx, orchestrator.endpoint, root, branch))
	coordinator.recordOwnedRef(ctx, ownedRefStep{node: node, branch: branch, oid: root})
	require.NoError(t, orchestrator.git.PushAdvance(ctx, orchestrator.endpoint, last, branch, root))
	coordinator.recordOwnedRef(ctx, ownedRefStep{node: node, branch: branch, oid: last})
	require.Equal(t, []gitx.BranchLease{{Branch: branch, ExpectedOld: last}}, coordinator.owned[node])

	canceled, stop := context.WithCancel(ctx)
	stop()
	for _, tc := range []struct {
		name, oid, message string
		ctx                context.Context
	}{
		{"previous tip", middle, "an older coordination tip cannot replace the cleanup lease", ctx},
		{"foreign merge parent", merged, "an older coordination tip cannot replace the cleanup lease", ctx},
		{"unavailable object", strings.Repeat("d", 40), "the cleanup lease could not be advanced", ctx},
		{"interrupted ancestry read", merged, "context canceled", canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs.Reset()
			coordinator.recordOwnedRef(tc.ctx, ownedRefStep{node: node, branch: branch, oid: tc.oid})
			require.Equal(t, []gitx.BranchLease{{Branch: branch, ExpectedOld: last}}, coordinator.owned[node])
			require.Contains(t, logs.String(), tc.message)
		})
	}
	require.NoError(t, coordinator.Close(ctx))
	require.Empty(t, orchestrator.remoteBranches(t))
}
