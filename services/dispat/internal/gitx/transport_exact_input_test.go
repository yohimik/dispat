// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEmptyTransportBatchesDoNotDependOnTheRemote(t *testing.T) {
	fixture := newTransportFixture(t)
	ctx := t.Context()
	const branch = "dispat-active"
	transport := TransportRefPrefix + branch
	runGit(t, fixture.root, "update-ref", transport, fixture.second)
	runGit(t, fixture.root, "tag", "core-v1.2.3", fixture.first)
	before := runGit(t, fixture.root, "for-each-ref")
	unreachable := filepath.Join(t.TempDir(), "no-endpoint.git")

	require.NoError(t, fixture.git.PushAtomicAdvances(ctx, unreachable, nil))
	deletions, err := fixture.git.DeleteRemoteBranchesLease(ctx, unreachable, nil)
	require.NoError(t, err)
	require.Empty(t, deletions)
	heads, err := fixture.git.ListRemoteHeadsExact(ctx, unreachable, nil)
	require.NoError(t, err)
	require.Empty(t, heads)
	require.NoError(t, fixture.git.FetchRefs(ctx, unreachable, nil))
	require.NoError(t, fixture.git.DeleteLocalTransportRefs(ctx, nil))
	releases, err := fixture.git.PushReleaseRefs(ctx, unreachable, nil)
	require.NoError(t, err)
	require.Empty(t, releases)
	require.Equal(t, before, runGit(t, fixture.root, "for-each-ref"))

	_, err = fixture.git.ListRemoteHeadsExact(ctx, unreachable, []string{branch})
	require.ErrorContains(t, err, unreachable, "the absent endpoint really refuses a nonempty listing")
}

func TestTransportObjectReaderRejectsInvalidCommitAndTree(t *testing.T) {
	fixture := newTransportFixture(t)
	ctx := t.Context()
	invalid := strings.Repeat("z", len(fixture.second))
	parents, err := fixture.git.CommitParents(ctx, invalid)
	require.ErrorContains(t, err, "invalid commit object id")
	require.Empty(t, parents)
	reader, err := OpenObjectReader(ctx, fixture.git)
	require.NoError(t, err)
	defer func() { require.NoError(t, reader.Close()) }()
	parents, err = reader.CommitParents(invalid)
	require.ErrorContains(t, err, "invalid commit object id")
	require.Empty(t, parents)

	malformed := writeRawTransportCommit(t, fixture.root,
		"parent "+fixture.first+"\n\ncommit lost its initial tree line\n")
	tree, err := reader.ReadCommitTree(malformed)
	require.ErrorContains(t, err, "commit "+malformed+" has no tree line")
	require.Empty(t, tree)
	tree, err = reader.ReadCommitTree(fixture.second)
	require.NoError(t, err)
	require.Equal(t, strings.TrimSpace(runGit(t, fixture.root, "rev-parse", "HEAD^{tree}")), tree)
	parents, err = reader.CommitParents(fixture.second)
	require.NoError(t, err)
	require.Equal(t, []string{fixture.first}, parents)
}

func TestTransportTreeReadsPreserveThePlumbingErrorUntilASeparateRetry(t *testing.T) {
	fixture := newTransportFixture(t)
	ctx := t.Context()
	const path = "packages/core/main.txt"
	const absent = "refs/heads/abandoned"
	plumbing := NewPlumbing(fixture.git)
	entry, found := plumbing.TreeEntryAtPath(ctx, absent, path)
	require.False(t, found)
	require.Zero(t, entry)
	first := plumbing.Err()
	require.ErrorContains(t, first, absent)

	entry, found = plumbing.TreeEntryAtPath(ctx, fixture.second, path)
	require.False(t, found)
	require.Zero(t, entry)
	entry, found = plumbing.CommitTreeEntryAtPath(ctx, fixture.second, path)
	require.False(t, found)
	require.Zero(t, entry)
	require.Equal(t, first, plumbing.Err())

	retry := NewPlumbing(fixture.git)
	entry, found = retry.CommitTreeEntryAtPath(ctx, fixture.second, path)
	require.True(t, found)
	require.NoError(t, retry.Err())
	require.Equal(t, strings.TrimSpace(runGit(t, fixture.root, "rev-parse", "HEAD:"+path)), entry.OID)
}
