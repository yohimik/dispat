// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

func TestPublicationOutputCaptureFailureClosesTheWindowWithoutAttributingWrites(t *testing.T) {
	f := newInputRecoveryFixture(t)
	c, setSource := f.startCompiled(t)
	ctx := t.Context()
	inputs := f.app.newRelevantInputs(f.plan, nil, c)
	rel := f.release
	inputs.PublicationCommandStarted(rel)
	inputs.PublicationCommandEnded(ctx, rel)
	require.Empty(t, c.FolderWriteHistory("").Windows)

	require.NoError(t, f.app.composePrePublishCheck(nil, inputs)(ctx, rel, nil))
	checked := inputs.checked[rel.Pkg.Name]
	require.NotEmpty(t, checked)
	unowned := f.app.newRelevantInputs(f.plan, &workspaceRecorder{}, c)
	unowned.checked[rel.Pkg.Name] = checked
	unowned.PublicationCommandStarted(rel)
	unowned.PublicationCommandEnded(ctx, rel)
	require.Empty(t, c.FolderWriteHistory("").Windows)

	inputs.PublicationCommandStarted(rel)
	running := c.FolderWriteHistory("").Windows
	require.Len(t, running, 1)
	require.Equal(t, inputRecoveryConsumerFolder, running[0].Folder)
	require.Equal(t, checked, running[0].Checked)
	require.Zero(t, running[0].Ended)
	const placed = inputRecoveryConsumerFolder + "/published.txt"
	f.write(t, placed, inputRecoveryChanged)
	setSource(false)
	inputs.PublicationCommandEnded(ctx, rel)
	require.Contains(t, f.logs.String(), publicationOutputUncapturedLogText)
	closed := c.FolderWriteHistory("").Windows
	require.Len(t, closed, 1)
	require.True(t, closed[0].IsEndUncaptured())
	require.Empty(t, closed[0].Left)
	require.Equal(t, checked, inputs.checked[rel.Pkg.Name])

	setSource(true)
	inputs.PublicationCommandEnded(ctx, rel)
	require.Equal(t, closed, c.FolderWriteHistory("").Windows)
	snapshot, err := c.CaptureCurrentPreparedSnapshot(ctx, rel.Pkg.Name, "")
	require.NoError(t, err)
	require.Contains(t, settleGit(t, f.root, "ls-tree", "-r", "--name-only", snapshot), placed)
}

func TestPublicationOutputWindowUsesCheckedFolderWhenReleaseIsOutsideHeldPlan(t *testing.T) {
	f := newInputRecoveryFixture(t)
	c, _ := f.startCompiled(t)
	ctx := t.Context()
	inputs := f.app.newRelevantInputs(f.plan, nil, c)
	require.NoError(t, inputs.checkRelevantInputs(ctx, f.release, nil))
	checked := inputs.checked[f.release.Pkg.Name]
	require.NotEmpty(t, checked)

	// A resolved pending release can retain its checked snapshot after
	// being removed from the current set of planned folder holders.
	fallback := f.app.newRelevantInputs(nil, nil, nil)
	_, ok := fallback.resolvePublicationCommand(f.release)
	require.False(t, ok)
	fallback.app, fallback.coordinator = f.app, c
	fallback.plan = &plan.Plan{}
	fallback.checked[f.release.Pkg.Name] = checked
	command, ok := fallback.resolvePublicationCommand(f.release)
	require.True(t, ok)
	require.Equal(t, execution.PublicationCommand{Package: f.release.Pkg.Name,
		Folder: inputRecoveryConsumerFolder, Checked: checked}, command)
}
