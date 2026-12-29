// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/filter"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

const (
	historyPreviewPackage       = "core"
	historyPreviewFormat        = "{name}@{version}"
	historyPreviewBaselineTag   = "core@1.0.0"
	historyPreviewRecordedTag   = "core@1.5.0-rc.2"
	historyPreviewFutureTag     = "core@2.0.0"
	historyPreviewReleaseChange = "recorded feature"
	historyPreviewFutureChange  = "future feature"
)

func TestPreviewHistoryRendersTheRecordedVersionAndKeepsTheCheckout(t *testing.T) {
	fixture := newTagFixture(t, historyPreviewFormat,
		map[string][]string{historyPreviewPackage: {historyPreviewBaselineTag}}, []string{historyPreviewPackage})
	a := fixture.app
	a.cfg.GitHub = &config.GitHubConfig{Channels: []string{"stable"}}
	a.forgetDiscovery()
	root := a.root
	fixtureGit(t, root, "commit", "--allow-empty", "-qm", "feat(core): "+historyPreviewReleaseChange)
	fixtureGit(t, root, "tag", "-a", "-m", "historical record", historyPreviewRecordedTag)
	fixtureGit(t, root, "commit", "--allow-empty", "-qm", "feat(core): "+historyPreviewFutureChange)
	fixtureGit(t, root, "tag", "-a", "-m", "future record", historyPreviewFutureTag)
	var logs bytes.Buffer
	a.log = zerolog.New(&logs)
	statusBefore := recordGit(t, root, "status", "--porcelain")
	worktreesBefore := recordGit(t, root, "worktree", "list", "--porcelain")
	refsBefore := recoveryRefs(t, root)

	result, err := a.Preview(t.Context(), PreviewOptions{Version: historyPreviewRecordedTag, Changelog: true, GitHub: true})
	require.NoError(t, err)
	require.Equal(t, historyPreviewPackage, result.Scope)
	require.Contains(t, result.Notes, historyPreviewRecordedTag)
	require.Contains(t, result.Notes, historyPreviewReleaseChange)
	require.NotContains(t, result.Notes, historyPreviewFutureChange)
	require.Contains(t, result.Notes, "github release withheld: the channels do not admit rc")
	require.Contains(t, logs.String(), "computes another version")
	require.Contains(t, logs.String(), "\"released\":\"1.5.0-rc.2\"")
	require.Equal(t, statusBefore, recordGit(t, root, "status", "--porcelain"))
	require.Equal(t, worktreesBefore, recordGit(t, root, "worktree", "list", "--porcelain"))
	require.Equal(t, refsBefore, recoveryRefs(t, root))
}

func TestPreviewHistoryRefusalsLeaveNoWorktreeOrNotes(t *testing.T) {
	fixture := newTagFixture(t, historyPreviewFormat,
		map[string][]string{historyPreviewPackage: {historyPreviewBaselineTag}}, []string{historyPreviewPackage})
	a := fixture.app
	root := a.root
	recorded := previewedRelease{pkg: fixture.candidates[0].pkg,
		tag: releaseTag(t, historyPreviewBaselineTag, "1.0.0", strings.Repeat("a", 40))}
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TEMP", tmp)
	t.Setenv("TMP", tmp)
	var logs bytes.Buffer
	a.log = zerolog.New(&logs)
	worktreesBefore := recordGit(t, root, "worktree", "list", "--porcelain")
	refsBefore := recoveryRefs(t, root)

	planAtTag, err := a.planAtRelease(t.Context(), recorded)
	require.Error(t, err)
	require.Nil(t, planAtTag)
	require.Contains(t, logs.String(), "cannot read the history at the release's commit")
	scratchEntries, err := os.ReadDir(tmp)
	require.NoError(t, err)
	require.Empty(t, scratchEntries)
	require.Equal(t, worktreesBefore, recordGit(t, root, "worktree", "list", "--porcelain"))
	require.Equal(t, refsBefore, recoveryRefs(t, root))

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	planAtTag, err = a.planAtRelease(cancelled, recorded)
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, planAtTag)

	result, err := a.Preview(t.Context(), PreviewOptions{Version: historyPreviewBaselineTag,
		Filter: filter.Filter{Packages: []string{"no-such-package"}}})
	require.ErrorContains(t, err, "no-such-package")
	require.Empty(t, result)
	a.workspace = &config.Workspace{}
	result, err = a.Preview(t.Context(), PreviewOptions{Version: historyPreviewBaselineTag})
	require.ErrorContains(t, err, "a composed workspace plans several histories")
	require.Empty(t, result)
	require.Equal(t, worktreesBefore, recordGit(t, root, "worktree", "list", "--porcelain"))
	require.Equal(t, refsBefore, recoveryRefs(t, root))
}

func TestPreviewHistoryDoesNotRenderAReleaseMissingFromItsPlan(t *testing.T) {
	fixture := newTagFixture(t, historyPreviewFormat,
		map[string][]string{historyPreviewPackage: {historyPreviewBaselineTag}}, []string{historyPreviewPackage})
	recorded := previewedRelease{pkg: fixture.candidates[0].pkg,
		tag: releaseTag(t, historyPreviewBaselineTag, "1.0.0", "")}
	recomputed := &plan.Plan{Releases: map[string]*plan.Release{historyPreviewPackage: {Pkg: recorded.pkg}}}

	release, err := fixture.app.alignPreviewedRelease(recomputed, recorded)
	require.ErrorContains(t, err, "releases nothing for "+historyPreviewPackage)
	require.ErrorContains(t, err, historyPreviewBaselineTag)
	require.Nil(t, release)
	require.Zero(t, recomputed.Releases[historyPreviewPackage].Next)
}

func TestPreviewHistoryRefusesUnverifiedAliasAndRunHistory(t *testing.T) {
	inventory := previewInventory(t, "dispat")
	readErr := errors.New("history read unavailable")

	inventory.findTag = func(string) (gitx.Tag, bool, error) { return gitx.Tag{}, false, readErr }
	released, err := inventory.resolve("v1")
	require.ErrorIs(t, err, readErr)
	require.ErrorContains(t, err, "looking up v1")
	require.Empty(t, released)

	inventory.firstParents = func(string, int) ([]gitx.CommitMessage, error) { return nil, readErr }
	released, err = inventory.resolve("services/dispat/v1.10.0")
	require.ErrorIs(t, err, readErr)
	require.Empty(t, released)
}
