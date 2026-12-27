// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/filter"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	planningRecoveryMissingRef  = "refs/heads/planning-missing"
	planningRecoverySourceInput = "pkg/input"
	planningRecoverySourceDrift = "source changed during planning"
	planningRecoveryBadTag      = "release~candidate"
	planningRecoveryAbsentHex   = "c"
	planningRecoveryDangling    = "dangling-config.json"
)

func TestPlanningSourceRecoveryRequiresEveryHistoryHead(t *testing.T) {
	f := newPlanningImportFixture(t)
	a := f.app
	ctx := t.Context()
	pin, err := a.pinSweepSince(ctx, "HEAD")
	require.NoError(t, err)
	require.Equal(t, config.ControlRepository, pin.Repository)
	require.Equal(t, recordGit(t, f.roots[config.ControlRepository], "rev-parse", "HEAD"), pin.OID)
	pin, err = a.pinSweepSince(ctx, planningRecoveryMissingRef)
	require.ErrorContains(t, err, fmt.Sprintf("resolving --since %q", planningRecoveryMissingRef))
	require.Nil(t, pin)

	private, err := a.openPinnedPlanning(ctx, f.pinned, nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, private.close()) })
	planned, err := a.planFromMaterialization(ctx, private, nil)
	require.NoError(t, err)
	require.NotNil(t, planned.Releases[planningImportPackage])

	source := f.roots[planningImportSource]
	a.cfg.Execution = &config.ExecutionConfig{Workers: []config.ExecutionWorkerConfig{{Name: "peer"}}}
	headName := recordGit(t, source, "symbolic-ref", "HEAD")
	headOID := recordGit(t, source, "rev-parse", "HEAD")
	recordGit(t, source, "symbolic-ref", "HEAD", planningRecoveryMissingRef)
	captured, err := a.capturePrePlanningSources(ctx)
	require.ErrorContains(t, err, "reading planning head of "+planningImportSource)
	require.Nil(t, captured)
	recordGit(t, source, "symbolic-ref", "HEAD", headName)
	require.Equal(t, headOID, recordGit(t, source, "rev-parse", "HEAD"))

	delete(a.plannedHeads, planningImportSource)
	captured, _, err = a.capturePinnedRunSources(ctx, planned, f.pinned)
	require.EqualError(t, err, fmt.Sprintf(pinnedPlanningRepositoryHeadAbsentErrorFormat, planningImportSource))
	require.Nil(t, captured)
	a.plannedHeads[planningImportSource] = headOID

	controlRoot := a.workspace.ControlRoot
	a.workspace.ControlRoot = t.TempDir()
	sources, _, err := a.planningSources()
	require.EqualError(t, err, pinnedPlanningWorkspaceRootAbsentErrorText)
	require.Empty(t, sources)
	pin, err = a.pinSweepSince(ctx, "HEAD")
	require.EqualError(t, err, pinnedPlanningSweepEntryRepositoryAbsentErrorText)
	require.Nil(t, pin)
	invalid, err := a.openPinnedPlanning(ctx, f.pinned, nil)
	require.EqualError(t, err, pinnedPlanningControlRepositoryAbsentErrorText)
	require.Nil(t, invalid)
	a.workspace.ControlRoot = controlRoot

	sources, root, err := a.planningSources()
	require.NoError(t, err)
	require.Equal(t, config.ControlRepository, root)
	require.Len(t, sources, len(f.pinned.Repositories))
	require.Equal(t, headOID, sources[1].Head)
}

func TestPlanningSourceRecoveryDetectsDriftWhileReusingUnchangedSnapshots(t *testing.T) {
	f := newPlanningImportFixture(t)
	a := f.app
	ctx := t.Context()
	private, err := a.openPinnedPlanning(ctx, f.pinned, nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, private.close()) })
	planned, err := a.planFromMaterialization(ctx, private, nil)
	require.NoError(t, err)
	a.cfg.Execution = &config.ExecutionConfig{Workers: []config.ExecutionWorkerConfig{{Name: "peer"}}}
	captured, root, err := a.capturePinnedRunSources(ctx, planned, f.pinned)
	require.NoError(t, err)
	require.Equal(t, config.ControlRepository, root)
	t.Cleanup(captured.Close)
	require.True(t, samePinnedPlanningSources(f.pinned, captured))
	require.Equal(t, f.pinned.Repositories, captured.Repositories)

	writePlanningClosureFile(t, filepath.Join(f.roots[planningImportSource], planningRecoverySourceInput), planningRecoverySourceDrift)
	changed, _, err := a.capturePinnedRunSources(ctx, planned, captured)
	require.NoError(t, err)
	t.Cleanup(changed.Close)
	require.False(t, samePinnedPlanningSources(captured, changed))
	require.Equal(t, captured.Repositories[0], changed.Repositories[0])
	require.Equal(t, captured.Repositories[1].PlannedHead, changed.Repositories[1].PlannedHead)
	require.NotEqual(t, captured.Repositories[1].Snapshot, changed.Repositories[1].Snapshot)
	require.NotEqual(t, captured.Trees[planningImportSource], changed.Trees[planningImportSource])

	repo := &a.workspace.Repositories[1]
	existing := repo.Root
	repo.Root = filepath.Join(t.TempDir(), planningImportSource)
	absent, _, err := a.capturePinnedRunSources(ctx, planned, captured)
	require.ErrorContains(t, err, "locating the index of "+repo.Root)
	require.Nil(t, absent)
	repo.Root = existing
	restored, _, err := a.capturePinnedRunSources(ctx, planned, changed)
	require.NoError(t, err)
	t.Cleanup(restored.Close)
	require.Equal(t, changed.Repositories, restored.Repositories)
	require.True(t, samePinnedPlanningSources(changed, restored))
}

func TestPlanningCheckoutRejectsMissingSourcesBeforeExposingFiles(t *testing.T) {
	f := newPeerSweepFixture(t)
	ctx := t.Context()
	head := f.inputs.Repositories[0].PlannedHead
	missing := strings.Repeat(planningRecoveryAbsentHex, len(head))
	for _, tc := range []struct {
		name, want string
		edit       func(*planningMaterializationOptions)
	}{
		{name: "repository list empty", want: pinnedPlanningRepositoriesAbsentErrorText,
			edit: func(o *planningMaterializationOptions) { o.repositories = nil }},
		{name: "source directory absent from roster", want: "incomplete planning repository",
			edit: func(o *planningMaterializationOptions) { delete(o.sourceDirs, "") }},
		{name: "checkout path omitted", want: "invalid checkout path",
			edit: func(o *planningMaterializationOptions) { o.repositories[0].Path = "" }},
		{name: "private parent is missing", want: "creating private planning workspace",
			edit: func(o *planningMaterializationOptions) {
				o.parentDir = filepath.Join(o.parentDir, planningImportAlternate)
			}},
		{name: "snapshot object absent from source", want: "importing pinned planning source",
			edit: func(o *planningMaterializationOptions) { o.repositories[0].Snapshot = missing }},
		{name: "fully qualified tag name refused", want: "invalid pinned tag",
			edit: func(o *planningMaterializationOptions) {
				o.refs = []execution.PinnedNativeRef{{Name: planningRecoveryMissingRef, Object: head}}
			}},
		{name: "malformed tag name refused", want: "private planning Git check-ref-format",
			edit: func(o *planningMaterializationOptions) {
				o.refs = []execution.PinnedNativeRef{{Name: planningRecoveryBadTag, Object: head}}
			}},
		{name: "signed tag identity absent from exact source", want: "exact source object unavailable",
			edit: func(o *planningMaterializationOptions) {
				o.refs = []execution.PinnedNativeRef{{Name: "missing-release", Object: missing}}
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parent := t.TempDir()
			options := planningMaterializationOptions{repositories: slices.Clone(f.inputs.Repositories),
				sourceDirs: map[string]string{"": f.root}, parentDir: parent, log: zerolog.Nop()}
			tc.edit(&options)
			materialized, err := materializePlanningInputs(ctx, options)
			require.ErrorContains(t, err, tc.want)
			require.Nil(t, materialized)
			requirePlanningValidationEmptyCheckout(t, parent)
			require.Equal(t, head, recordGit(t, f.root, "rev-parse", "HEAD"))
		})
	}

	require.NoError(t, os.Symlink(planningImportMissing, filepath.Join(f.root, planningRecoveryDangling)))
	git := &gitx.LocalGitx{Dir: f.root, Log: zerolog.Nop()}
	pin, err := execution.CapturePinnedRunSources(ctx, execution.PinnedSourceCaptureOptions{
		Sources:        []execution.Source{{Path: ".", Dir: f.root, Head: head}},
		OpenRepository: func(string) *gitx.LocalGitx { return git }, Store: git, Log: zerolog.Nop()})
	require.NoError(t, err)
	t.Cleanup(pin.Close)
	parent := t.TempDir()
	options := planningMaterializationOptions{repositories: pin.Repositories,
		sourceDirs: map[string]string{"": f.root}, parentDir: parent, log: zerolog.Nop()}
	materialized, err := materializePlanningInputs(ctx, options)
	require.ErrorContains(t, err, planningRecoveryDangling)
	require.ErrorContains(t, err, "cannot be resolved")
	require.Nil(t, materialized)
	requirePlanningValidationEmptyCheckout(t, parent)

	options.repositories = f.inputs.Repositories
	materialized, err = materializePlanningInputs(ctx, options)
	require.NoError(t, err)
	require.Equal(t, head, recordGit(t, materialized.root, "rev-parse", "HEAD"))
	require.NoError(t, materialized.close())
	requirePlanningValidationEmptyCheckout(t, parent)
}

func TestPinnedSelectionRefusesUnresolvableEntryAndControlRoot(t *testing.T) {
	live, a := guardRepo(t, &config.File{})
	entry := filepath.Join(live, planningImportAlternate)
	selection, policy, err := a.pinnedReleaseDocuments(ReleaseOptions{Filter: filter.Filter{Dir: entry}})
	require.ErrorIs(t, err, fs.ErrNotExist)
	require.ErrorContains(t, err, "selection directory")
	require.Nil(t, selection)
	require.Nil(t, policy)

	require.NoError(t, os.Mkdir(entry, 0o700))
	a.workspace = &config.Workspace{ControlRoot: filepath.Join(live, planningImportMissing)}
	selection, policy, err = a.pinnedSweepDocuments("check",
		RunOptions{Window: WindowOptions{Filter: filter.Filter{Dir: entry}}}, nil)
	require.ErrorIs(t, err, fs.ErrNotExist)
	require.ErrorContains(t, err, "pinned workspace root")
	require.Nil(t, selection)
	require.Nil(t, policy)

	a.workspace = nil
	selection, policy, err = a.pinnedReleaseDocuments(ReleaseOptions{Filter: filter.Filter{Dir: entry}})
	require.NoError(t, err)
	require.NotEmpty(t, policy)
	pinned, err := decodePinnedReleaseSelection(selection)
	require.NoError(t, err)
	require.Equal(t, planningImportAlternate, pinned.Dir)
}
