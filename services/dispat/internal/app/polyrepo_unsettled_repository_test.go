// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

// The two repositories use the same local tag format and have separate stores.
// Both own a package. Only the control package is selected for this release.
func TestUnsettledReceiptBelongsToItsRepository(t *testing.T) {
	const tagFormat = "v{version}"
	for _, tc := range []struct {
		name      string
		isSource  bool
		isControl bool
	}{
		{"neither", false, false},
		{"source only", true, false},
		{"control only", false, true},
		{"both", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			w, pl, _, _ := interruptedWorkspaceRecordFixture(t)
			lib := pl.Releases["lib"]
			lib.Pkg.Space.TagFormat = tagFormat
			lib.Deselected = true
			tool := &plan.Release{
				Pkg:  &model.Package{Name: "tool", Repository: config.ControlRepository, Space: &model.Space{TagFormat: tagFormat}},
				Next: lib.Next, Bump: lib.Bump, Channel: lib.Channel, NewWork: true,
			}
			pl.Releases[tool.Pkg.Name] = tool
			pl.Order = append(pl.Order, tool.Pkg.Name)
			require.False(t, lib.IsReleasing())
			require.True(t, tool.IsReleasing())
			require.Equal(t, "v1.0.0", lib.TagName())
			require.Equal(t, lib.TagName(), tool.TagName())

			// A child of HEAD is a real object this checkout cannot yet reach.
			write := func(rel *plan.Release) string {
				record := w.byName[rel.Pkg.Repository]
				commit := recordGit(t, record.repo.Root, "commit-tree", "HEAD^{tree}", "-p", "HEAD", "-m", "unsettled")
				receipt, err := record.git.WriteReceipt(ctx, gitx.Receipt{
					Tag: rel.TagName(), Package: rel.Pkg.Name, Version: rel.Next.String(), Commit: commit,
				})
				require.NoError(t, err)
				_, err = record.git.PushReceipt(ctx, record.remote(), receipt)
				require.NoError(t, err)
				return commit
			}
			wanted := map[string]string{}
			if tc.isSource {
				wanted[lib.Pkg.Repository] = write(lib)
			}
			if tc.isControl {
				wanted[tool.Pkg.Repository] = write(tool)
			}
			_, err := w.settleReceipts(ctx, ReleaseOptions{}, pl,
				func(context.Context, ReleaseOptions) (*plan.Plan, error) {
					t.Fatal("an unreachable receipt must not trigger a replan")
					return nil, nil
				})
			require.NoError(t, err)

			for _, rel := range []*plan.Release{lib, tool} {
				name := rel.Pkg.Repository
				expected, present := wanted[name]
				got, recorded := w.recordedCommit(w.byName[name], rel.TagName())
				assert.Equal(t, present, recorded, "repository %s", name)
				assert.Equal(t, expected, got, "repository %s", name)
			}
			err = w.refuseRecordedVersions(pl)
			if tc.isControl {
				require.Error(t, err)
				assert.Equal(t, "E335", config.DiagnosticCode(err))
				assert.ErrorContains(t, err, wanted[tool.Pkg.Repository])
				return
			}
			assert.NoError(t, err, "the selected package has no receipt in its repository")
		})
	}
}

// A repository may have more than one outstanding version at a time.
// Retain each exact tag and leave the next version available.
func TestUnsettledReceiptDistinguishesTagsWithinRepository(t *testing.T) {
	ctx := t.Context()
	w, rel := recordFixture(t, true, true)
	source := w.byName[rel.Pkg.Repository]
	source.repo.Commit.Push = true
	commits := make(map[string]string)
	for _, version := range []string{"1.0.0", "1.0.1"} {
		commit := recordGit(t, source.repo.Root, "commit-tree", "HEAD^{tree}", "-p", "HEAD", "-m", version)
		_, err := source.git.WriteReceipt(ctx, gitx.Receipt{
			Tag: "v" + version, Package: rel.Pkg.Name, Version: version, Commit: commit,
		})
		require.NoError(t, err)
		commits["v"+version] = commit
	}
	require.NoError(t, w.rememberUnsettled(ctx, []fleetReceiptSet{{record: source, hadReceipts: true}}))
	for tag, expected := range commits {
		got, recorded := w.recordedCommit(source, tag)
		require.True(t, recorded, "missing receipt for %s", tag)
		assert.Equal(t, expected, got, "receipt for %s", tag)
	}
	_, recorded := w.recordedCommit(source, "v1.0.2")
	assert.False(t, recorded, "neither receipt belongs to the next version")
}
