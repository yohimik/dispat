// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func TestReleaseFinalizationRecordsHealthyTagAfterACompetingTag(t *testing.T) {
	fixture, app, rel := newDurableRecoveryApp(t, true)
	app.cfg.Commit.Push = false
	app.cfg.Run = &config.RunConfig{}
	planned := fixture.git("rev-parse", "HEAD")
	fixture.git("tag", rel.TagName(), planned)
	pkg := *rel.Pkg
	pkg.Name = recoveryPeerPackage
	peer := *rel
	peer.Pkg = &pkg
	require.NoError(t, os.WriteFile(filepath.Join(fixture.root, "f.txt"), []byte("release changes"), 0o644))
	remoteBefore := recoveryRefs(t, fixture.bare)
	critical := &criticals{}
	observed, stop := newRecordHooks(t.Context(), t.Context())
	defer stop()
	hooks := &runHooks{cfg: app.cfg, root: app.root, log: app.log}

	isTagged := app.commitAndTag(t.Context(), finalizer{crit: critical, observed: observed, hooks: hooks}, releaseCommit{
		rels: []*plan.Release{rel, &peer},
		dirs: []string{fixture.root},
		pkgs: []string{rel.Pkg.Name, peer.Pkg.Name},
		tags: []string{rel.TagName(), peer.TagName()},
	})

	require.False(t, isTagged)
	require.Equal(t, 1, critical.len())
	require.ErrorIs(t, critical.err(), release.ErrTagAtOtherCommit)
	head := fixture.git("rev-parse", "HEAD")
	require.NotEqual(t, planned, head)
	require.Equal(t, planned, fixture.git("rev-parse", "refs/tags/"+rel.TagName()+"^{commit}"))
	require.Equal(t, head, fixture.git("rev-parse", "refs/tags/"+peer.TagName()+"^{commit}"))
	require.Equal(t, remoteBefore, recoveryRefs(t, fixture.bare))
}

func TestReleaseFinalizationRefusesAnUnresolvableExportBeforeTagging(t *testing.T) {
	fixture, app, rel := newDurableRecoveryApp(t, true)
	app.cfg.Run = &config.RunConfig{}
	planned := fixture.git("rev-parse", "HEAD")
	receipt := writeRecoveryReceipt(t, fixture, rel, planned)
	app.receipts.remember(receipt)
	exported := pinnedRelease(rel, "refs/heads/no-such-export")
	remoteBefore := recoveryRefs(t, fixture.bare)
	critical := &criticals{}
	observed, stop := newRecordHooks(t.Context(), t.Context())
	defer stop()
	hooks := &runHooks{cfg: app.cfg, root: app.root, log: app.log}

	isTagged := app.commitAndTag(t.Context(), finalizer{crit: critical, observed: observed, hooks: hooks}, releaseCommit{
		rels: []*plan.Release{exported}, pkgs: []string{rel.Pkg.Name}, tags: []string{rel.TagName()},
	})

	require.False(t, isTagged)
	require.Equal(t, 1, critical.len())
	require.ErrorContains(t, critical.err(), "release tags could not be prepared")
	require.ErrorContains(t, critical.err(), "resolving "+receipt.Tag+" target")
	require.Empty(t, fixture.git("for-each-ref", "refs/tags", recoveryPreparedRefPrefix))
	require.Equal(t, receipt.Object, fixture.git("rev-parse", receipt.Ref()))
	require.Equal(t, remoteBefore, recoveryRefs(t, fixture.bare))
}
