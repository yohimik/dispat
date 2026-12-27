// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

func TestPlanningRefsPreserveLastExactFleetInventoryUntilAllOwnersCanBeRead(t *testing.T) {
	const (
		controlOwner = "z-control"
		otherOwner   = "a-provider"
		tag          = "core/v1.0.0"
		addedTag     = "core/v1.0.1"
	)
	settings := &config.File{Execution: &config.ExecutionConfig{Workers: []config.ExecutionWorkerConfig{{Name: "peer"}}}}
	root, a := guardRepo(t, settings)
	other, _ := guardRepo(t, &config.File{})
	a.workspace = &config.Workspace{ControlRoot: root, Repositories: []config.Repository{
		{Name: controlOwner, Root: root, Control: true}, {Name: otherOwner, Root: other},
	}}
	fixtureGit(t, root, "tag", tag)
	fixtureGit(t, other, "tag", "-a", "-m", "provider tag", tag)
	ref := func(dir, repository, name string, annotated bool) execution.PinnedNativeRef {
		out := execution.PinnedNativeRef{Repository: repository, Name: name,
			Object: recordGit(t, dir, "rev-parse", "refs/tags/"+name)}
		if annotated {
			out.Peeled = recordGit(t, dir, "rev-parse", "refs/tags/"+name+"^{}")
		}
		return out
	}
	captures, err := a.capturePlanningRefs(t.Context(), nil)
	require.NoError(t, err)
	require.NoError(t, a.finishPlanningRefs(t.Context(), captures))
	original := []execution.PinnedNativeRef{ref(other, otherOwner, tag, true), ref(root, controlOwner, tag, false)}
	require.Equal(t, original, a.pinnedNativeRefs)

	fixtureGit(t, other, "tag", addedTag)
	require.ErrorContains(t, a.finishPlanningRefs(t.Context(), captures), otherOwner)
	require.Equal(t, original, a.pinnedNativeRefs)

	aside := filepath.Join(t.TempDir(), "offline")
	require.NoError(t, os.Rename(other, aside))
	unreadable, err := a.capturePlanningRefs(t.Context(), nil)
	require.ErrorContains(t, err, otherOwner)
	require.Nil(t, unreadable)
	fleet := &workspaceRecorder{ordered: []*repositoryRecord{
		{repo: &a.workspace.Repositories[0], git: a.openRepositoryGit(controlOwner)},
		{repo: &a.workspace.Repositories[1], git: a.openRepositoryGit(otherOwner)},
	}}
	unreadable, err = a.capturePlanningRefs(t.Context(), fleet)
	require.ErrorContains(t, err, otherOwner)
	require.Nil(t, unreadable)
	single := newTestApp(other, settings, a.log)
	unreadable, err = single.capturePlanningRefs(t.Context(), nil)
	require.Error(t, err)
	require.Nil(t, unreadable)
	require.ErrorContains(t, a.finishPlanningRefs(t.Context(), captures), otherOwner)
	require.Equal(t, original, a.pinnedNativeRefs)
	require.NoError(t, os.Rename(aside, other))

	captures, err = a.capturePlanningRefs(t.Context(), nil)
	require.NoError(t, err)
	require.NoError(t, a.finishPlanningRefs(t.Context(), captures))
	want := slices.Insert(original, 1, ref(other, otherOwner, addedTag, false))
	require.Equal(t, want, a.pinnedNativeRefs)
}
