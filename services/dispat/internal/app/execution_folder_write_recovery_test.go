// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	folderRecoveryGroup      = "released-siblings"
	folderRecoveryStage      = "version"
	folderRecoveryOtherRepo  = "other-checkout"
	folderRecoveryUntracked  = "packages/core/interrupted.tmp"
	folderRecoveryLatePath   = "packages/core/late-rewrite"
	folderRecoveryWindowPath = "packages/core/source.txt"
)

func TestNativeFolderWritesRequireAnOwnedSiblingFolderAndAnOpenRegistration(t *testing.T) {
	f := newInputRecoveryFixture(t)
	ctx := t.Context()
	writer := f.plan.Releases[inputRecoveryProvider]
	writer.Pkg.Space.Versioning, writer.Pkg.Space.VersionGroup = model.VersioningFixed, folderRecoveryGroup
	reader := f.release
	reader.Pkg.Space.Versioning, reader.Pkg.Space.VersionGroup = model.VersioningFixed, folderRecoveryGroup
	reader.FixedRide = true
	coordinator := &execution.Coordinator{}
	require.NoError(t, coordinator.Start(ctx, execution.Dispatch{}))
	t.Cleanup(func() { require.NoError(t, coordinator.Close(context.WithoutCancel(ctx))) })
	inputs := f.app.newRelevantInputs(f.plan, nil, coordinator)
	reader.Pkg.Repository = folderRecoveryOtherRepo
	require.Nil(t, inputs.NativeStepStarted(ctx, writer, folderRecoveryStage))
	require.Empty(t, coordinator.FolderWriteHistory("").Registrations)
	reader.Pkg.Repository = ""

	unowned := f.app.newRelevantInputs(f.plan, &workspaceRecorder{}, coordinator)
	require.Nil(t, unowned.NativeStepStarted(ctx, writer, folderRecoveryStage))
	unowned.FolderRestorationStarted(ctx, writer)
	require.NoError(t, unowned.checkRelevantInputs(ctx, writer, nil))
	require.Empty(t, coordinator.FolderWriteHistory("").Registrations)

	registrar := inputs.NativeStepStarted(ctx, writer, folderRecoveryStage)
	require.NotNil(t, registrar)
	t.Cleanup(func() { registrar.EndNativeStep(context.WithoutCancel(ctx)) })
	foreign := filepath.Join(f.root, inputRecoverySharedInput)
	path := filepath.Join(f.root, inputRecoveryProviderSource)
	registrar.RegisterNativeWrite(ctx, foreign, []byte(inputRecoveryChanged), inputRecoveryFileMode)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	registrar.RegisterNativeWrite(cancelled, path, []byte(inputRecoveryChanged), inputRecoveryFileMode)
	history := coordinator.FolderWriteHistory("").Registrations
	require.Len(t, history, 1)
	require.Empty(t, history[0].Contents)
	require.Contains(t, f.logs.String(), nativeWriteOutsideFolderLogText)
	require.Contains(t, f.logs.String(), nativeWriteUnregisteredLogText)

	registrar.RegisterNativeWrite(ctx, path, []byte(inputRecoveryChanged), inputRecoveryFileMode)
	f.write(t, inputRecoveryProviderSource, inputRecoveryChanged)
	registrar.NativeWriteDone(ctx, path)
	registrar.EndNativeStep(ctx)
	registrar.RegisterNativeWrite(ctx, filepath.Join(f.root, folderRecoveryLatePath),
		[]byte(inputRecoveryChanged), inputRecoveryFileMode)
	history = coordinator.FolderWriteHistory("").Registrations
	require.Len(t, history, 1)
	exact, err := f.app.git.HashBlobAt(ctx, inputRecoveryProviderSource, []byte(inputRecoveryChanged))
	require.NoError(t, err)
	require.Len(t, history[0].Contents, 1)
	require.Equal(t, exact, history[0].Contents[inputRecoveryProviderSource].Object)
	require.Positive(t, history[0].Written[inputRecoveryProviderSource])
	require.Greater(t, history[0].Closed, history[0].Written[inputRecoveryProviderSource])
	require.Contains(t, f.logs.String(), execution.ErrFolderRegistrationClosed.Error())
}

func TestFolderRestorationRegistersOnlyChangesReadFromTheRealCheckout(t *testing.T) {
	f := newInputRecoveryFixture(t)
	ctx := t.Context()
	coordinator := &execution.Coordinator{}
	require.NoError(t, coordinator.Start(ctx, execution.Dispatch{}))
	t.Cleanup(func() { require.NoError(t, coordinator.Close(context.WithoutCancel(ctx))) })
	rel := f.plan.Releases[inputRecoveryProvider]
	untracked := filepath.Join(f.root, folderRecoveryUntracked)
	f.write(t, inputRecoveryProviderSource, inputRecoveryChanged)
	f.write(t, folderRecoveryUntracked, inputRecoveryChanged)
	uncoordinated := f.app.newRelevantInputs(f.plan, nil, nil)
	uncoordinated.FolderRestorationStarted(ctx, rel)
	uncoordinated.FolderRestored(ctx, rel)
	uncoordinated.FolderRestorationEnded(ctx, rel)
	require.Empty(t, uncoordinated.restorations)

	inputs := f.app.newRelevantInputs(f.plan, nil, coordinator)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	inputs.FolderRestorationStarted(cancelled, rel)
	require.Contains(t, f.logs.String(), folderRestorationUnregistered)
	require.Empty(t, inputs.restorations)
	require.Empty(t, coordinator.FolderWriteHistory("").Registrations)

	inputs.FolderRestorationStarted(ctx, rel)
	history := coordinator.FolderWriteHistory("").Registrations
	require.Len(t, history, 1)
	require.Equal(t, execution.FolderWriterRestoration, history[0].Writer)
	prior := recordGit(t, f.root, "rev-parse", "HEAD:"+inputRecoveryProviderSource)
	require.Equal(t, prior, history[0].Contents[inputRecoveryProviderSource].Object)
	removed, found := history[0].Contents[folderRecoveryUntracked]
	require.True(t, found)
	require.Zero(t, removed, "the native clean records the file's absence")
	require.FileExists(t, untracked)

	settleGit(t, f.root, "checkout", "--", inputRecoveryProviderSource)
	settleGit(t, f.root, "clean", "-f", "--", folderRecoveryUntracked)
	inputs.FolderRestored(ctx, rel)
	inputs.FolderRestorationEnded(ctx, rel)
	require.NoFileExists(t, untracked)
	require.Empty(t, inputs.restorations)
	history = coordinator.FolderWriteHistory("").Registrations
	require.Len(t, history, 1)
	require.Positive(t, history[0].Closed)
	require.Positive(t, history[0].Written[inputRecoveryProviderSource])
	require.Positive(t, history[0].Written[folderRecoveryUntracked])
}

func TestFolderWriteComparisonsRefuseUnavailableSnapshotsAndRetryRealHistory(t *testing.T) {
	f := newInputRecoveryFixture(t)
	ctx := t.Context()
	c := &execution.Coordinator{}
	inputs := f.app.newRelevantInputs(f.plan, nil, c)
	id := c.OpenFolderRegistration(execution.FolderRegistrationRequest{
		Package: inputRecoveryProvider, Folder: inputRecoveryProviderFolder,
		Writer: execution.FolderWriterRestoration})
	require.NoError(t, c.RegisterFolderContents(id, map[string]execution.FolderContent{
		folderRecoveryWindowPath: {Object: recordGit(t, f.root, "rev-parse", "HEAD:"+folderRecoveryWindowPath)},
	}))
	f.write(t, folderRecoveryWindowPath, inputRecoveryChanged)
	settleGit(t, f.root, "add", "-A")
	settleGit(t, f.root, "commit", "-qm", inputRecoverySourceCommit)
	current := recordGit(t, f.root, "rev-parse", "HEAD")
	check := trustedFolderWriteCheck{Release: f.release, Git: f.app.git, Baseline: f.planned, Current: current,
		Folders: []string{inputRecoveryProviderFolder}, Changed: []string{folderRecoveryWindowPath}}
	for _, bad := range []trustedFolderWriteCheck{
		{Release: check.Release, Git: check.Git, Baseline: inputRecoveryMissingCommit, Current: current, Folders: check.Folders, Changed: check.Changed},
		{Release: check.Release, Git: check.Git, Baseline: check.Baseline, Current: inputRecoveryMissingCommit, Folders: check.Folders, Changed: check.Changed},
	} {
		paths, err := inputs.filterTrustedFolderWrites(ctx, bad)
		require.ErrorContains(t, err, "reading what the writers")
		require.Nil(t, paths)
	}
	foreign, err := inputs.filterTrustedFolderWrites(ctx, check)
	require.NoError(t, err)
	require.Equal(t, check.Changed, foreign, "the unrelated edit does not match the restoration")

	window := execution.PublicationWindow{Package: inputRecoveryProvider, Folder: inputRecoveryProviderFolder,
		Checked: f.planned, Left: inputRecoveryMissingCommit, Ended: 1}
	paths, err := inputs.resolveTrustedFolderCandidates(ctx, check, folderWriters{windows: []execution.PublicationWindow{window}})
	require.ErrorContains(t, err, "reading what the writers")
	require.Nil(t, paths)
	require.Empty(t, inputs.windowChanges)
	_, err = readFolderPathFacts(ctx, check, folderWriters{windows: []execution.PublicationWindow{window}}, check.Changed)
	require.Error(t, err)
	window.Left = current
	paths, err = inputs.resolveTrustedFolderCandidates(ctx, check, folderWriters{windows: []execution.PublicationWindow{window}})
	require.NoError(t, err)
	require.Equal(t, check.Changed, paths)
	require.Len(t, inputs.windowChanges, 1)
	facts, err := readFolderPathFacts(ctx, check, folderWriters{windows: []execution.PublicationWindow{window}}, paths)
	require.NoError(t, err)
	require.Equal(t, facts[folderRecoveryWindowPath].current, facts[folderRecoveryWindowPath].left[0])
}

func TestCompiledInputCheckRefusesUnavailableHistoryAndKeepsSharedInputs(t *testing.T) {
	f := newInputRecoveryFixture(t)
	ctx := t.Context()
	c := &execution.Coordinator{GraphRootOID: f.planned}
	inputs := f.app.newRelevantInputs(f.plan, nil, c)
	err := inputs.checkRelevantInputs(ctx, f.release, nil)
	requireInputRecoveryDiagnostic(t, err, execution.CodeIntegrity)
	require.ErrorContains(t, err, "broker")
	require.Empty(t, inputs.checked)

	f.plan.Order = []string{inputRecoveryProvider, inputRecoveryConsumer}
	frame := release.NativeFrameCheck{Writer: inputRecoveryProvider, Stage: folderRecoveryStage}
	err = inputs.afterNativeFrame(ctx, frame)
	requireInputRecoveryDiagnostic(t, err, execution.CodeIntegrity)
	require.ErrorContains(t, err, "broker")

	c, setSource := f.startCompiled(t)
	inputs = f.app.newRelevantInputs(f.plan, nil, c)
	require.NoError(t, inputs.afterNativeFrame(ctx, frame))
	require.Empty(t, inputs.checked, "an unopened build has no accepted snapshot to invalidate")
	setSource(false)
	err = inputs.checkRelevantInputs(ctx, f.release, nil)
	requireInputRecoveryDiagnostic(t, err, execution.CodeIntegrity)
	require.Empty(t, inputs.checked)
	setSource(true)

	f.app.plannedHeads[""] = inputRecoveryMissingCommit
	err = inputs.checkRelevantInputs(ctx, f.release, nil)
	requireInputRecoveryDiagnostic(t, err, execution.CodeIntegrity)
	require.ErrorContains(t, err, inputRecoveryMissingCommit)
	require.Empty(t, inputs.checked)
	f.app.plannedHeads[""] = f.planned
	require.NoError(t, inputs.checkRelevantInputs(ctx, f.release, nil))
	require.NotEmpty(t, inputs.checked[f.release.Pkg.Name])

	provider := f.plan.Releases[inputRecoveryProvider]
	provider.Pkg.Space.BuildOutputs = []string{dispatchCoverageOutput}
	output := inputRecoveryProviderFolder + "/" + dispatchCoverageOutput + "/manifest.json"
	filter := compiledOutputChangeFilter{Release: f.release, Root: f.root, Git: f.app.git,
		CurrentSnapshot: f.planned, Changed: []string{output}}
	uninitialized := f.app.newRelevantInputs(f.plan, nil, &execution.Coordinator{})
	changes, err := uninitialized.filterAdmittedOutputChanges(ctx, filter)
	require.Error(t, err, "every generated substitution must have a readable output registry")
	require.Nil(t, changes)
	f.app.cfg.Commit.Include = []string{"", output}
	changes, err = uninitialized.filterAdmittedOutputChanges(ctx, filter)
	require.NoError(t, err)
	require.Equal(t, filter.Changed, changes, "a shared committed input must bypass generated-output exemptions")
}
