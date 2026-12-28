// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/ccme"
)

func TestTagSnapshotRetainsAChannelOnlyRelease(t *testing.T) {
	fixture := newTransportFixture(t)
	ctx := t.Context()
	const packageName = "core"
	const format = TagFormat("{name}@v{version}-{channel}.{counter}")
	const name = "core@v1.2.3-preview"
	version := ccme.Version{Major: 1, Minor: 2, Patch: 3, Prerelease: []string{"preview"}}
	require.NoError(t, format.Validate())
	require.Equal(t, name, format.Render(packageName, version))
	require.Equal(t, "1.2.3-preview", format.RenderVersion(version))
	runGit(t, fixture.root, "tag", "-a", "-m", "preview release", name, fixture.second)

	matcher := NewTagSnapshotMatcher([]TagNamespace{{Package: packageName, Release: format}})
	snapshot, err := fixture.git.RelevantTagSnapshot(ctx, matcher)
	require.NoError(t, err)
	require.Len(t, snapshot, 1)
	target := snapshot[name]
	require.NotEqual(t, fixture.second, target.Object, "the snapshot captures the annotation")
	require.Equal(t, fixture.second, target.Peeled)
	tags := tagsOf(t, fixture.git, ctx, packageName, format)
	baseline, found := tags.Baseline()
	require.True(t, found)
	require.Equal(t, name, baseline.Name)
	require.True(t, baseline.Parsed)
	require.Equal(t, version.String(), baseline.Version.String())
	require.Equal(t, fixture.second, baseline.Commit)
}
