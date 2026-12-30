// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/ccme"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

func TestWorkspaceChecksPlannedReceiptTagCollisionForTagOnlyPush(t *testing.T) {
	const repository = "source"
	const tagFormat = "v{version}"
	makeRelease := func(name string) *plan.Release {
		return &plan.Release{
			Pkg:  &model.Package{Name: name, Repository: repository, Space: &model.Space{TagFormat: tagFormat}},
			Next: ccme.Version{Major: 1}, Bump: ccme.BumpMinor, NewWork: true,
		}
	}
	first, second := makeRelease("lib"), makeRelease("sdk")
	pl := &plan.Plan{
		Order:    []string{first.Pkg.Name, second.Pkg.Name},
		Releases: map[string]*plan.Release{first.Pkg.Name: first, second.Pkg.Name: second},
	}
	require.True(t, first.IsReleasing())
	require.True(t, second.IsReleasing())
	require.Equal(t, "v1.0.0", first.TagName())
	require.Equal(t, first.TagName(), second.TagName())

	for _, mode := range []struct {
		name   string
		isPush bool
	}{
		{name: "tag-only push", isPush: true},
		{name: "local tags only"},
	} {
		t.Run(mode.name, func(t *testing.T) {
			isCommitEnabled := false
			commit := &config.CommitConfig{Enabled: &isCommitEnabled, Push: mode.isPush}
			recorder := &workspaceRecorder{byName: map[string]*repositoryRecord{
				repository: {repo: &config.Repository{Name: repository, Commit: commit}, git: &gitx.LocalGitx{}},
			}}
			require.Equal(t, mode.isPush, commit.IsTagPushEnabled())
			err := recorder.refuseRecordedVersions(pl)
			if !mode.isPush {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			require.Equal(t, "E335", config.DiagnosticCode(err))
			require.ErrorContains(t, err, "both plan release tag")
			require.ErrorContains(t, err, first.Pkg.Name)
			require.ErrorContains(t, err, second.Pkg.Name)
			require.ErrorContains(t, err, first.TagName())
		})
	}
}
