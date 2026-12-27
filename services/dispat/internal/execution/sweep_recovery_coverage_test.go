//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	sweepRecoveryTask          = "core:run"
	sweepRecoveryControlTask   = "other:run"
	sweepRecoveryFile          = "core.out"
	sweepRecoveryControlFile   = "other.out"
	sweepRecoveryFileBody      = "core coverage\n"
	sweepRecoveryControlBody   = "other coverage\n"
	sweepRecoveryRoot          = "coverage"
	sweepRecoveryObjectPrefix  = 2
	sweepRecoveryHiddenObject  = "retained-tree"
	sweepRecoveryExitWrapper   = "#!/bin/sh\n\"$DISPAT_SWEEP_TEST_REAL_GIT\" \"$@\" || exit\ncase \" $* \" in *' cat-file --batch '*) exit 73 ;; esac\n"
	sweepRecoveryRealGitEnv    = "DISPAT_SWEEP_TEST_REAL_GIT"
	sweepRecoveryGitCommand    = "git"
	sweepRecoveryPathEnv       = "PATH"
	sweepRecoveryExecutable    = 0o700
	sweepRecoveryTypedExport   = "COVERAGE_FILE"
	sweepRecoveryScalarExport  = "MODULE"
	sweepRecoveryScalarValue   = "core"
	sweepRecoveryFailedExit    = 1
	sweepRecoveryFirstAttempt  = 1
	sweepRecoveryMissingFile   = "missing.out"
	sweepRecoveryOtherRepo     = "unknown-repository"
	sweepRecoveryUnownedInput  = "names no repository"
	sweepRecoveryGitFolder     = ".git"
	sweepRecoveryObjectFolder  = "objects"
	sweepRecoverySingleExport  = 1
	sweepRecoveryFirstExport   = 0
	sweepRecoveryReaderFailure = "starting the object reader"
)

func TestSweepEarlyStagingLeavesMissingTreeToMergeWithoutLosingOtherSet(t *testing.T) {
	fixture := newSweepMergeFixture(t)
	lost := fixture.admitFiles(t, sweepRecoveryTask, map[string]string{sweepRecoveryFile: sweepRecoveryFileBody})
	control := fixture.admitFiles(t, sweepRecoveryControlTask, map[string]string{sweepRecoveryControlFile: sweepRecoveryControlBody})
	tree := lost.manifest.OutputTree
	looseObject := filepath.Join(fixture.dir, sweepRecoveryGitFolder, sweepRecoveryObjectFolder,
		tree[:sweepRecoveryObjectPrefix], tree[sweepRecoveryObjectPrefix:])
	require.NoError(t, os.Rename(looseObject, filepath.Join(t.TempDir(), sweepRecoveryHiddenObject)))
	fixture.stageAhead(t, lost, control)

	err := fixture.coordinator.MergeSweepOutputs(t.Context())

	require.ErrorContains(t, err, lost.task)
	require.NotContains(t, err.Error(), control.task)
	require.Contains(t, fixture.log.String(), sweepStageAheadLeftMessage)
	require.Contains(t, fixture.log.String(), sweepStagedAheadMessage)
	require.NoFileExists(t, filepath.Join(fixture.dir, sweepRecoveryRoot, sweepRecoveryFile))
	require.Equal(t, sweepRecoveryControlBody, readInstalled(t, fixture.dir, filepath.Join(sweepRecoveryRoot, sweepRecoveryControlFile)))
	fixture.requireNoStagingLeft(t)
}

func TestSweepEarlyStagingRetriesWhenItsObjectReaderCannotStart(t *testing.T) {
	fixture := newSweepMergeFixture(t)
	set := fixture.admitFiles(t, sweepRecoveryTask, map[string]string{sweepRecoveryFile: sweepRecoveryFileBody})
	path := os.Getenv(sweepRecoveryPathEnv)
	t.Setenv(sweepRecoveryPathEnv, t.TempDir())
	fixture.stageAhead(t, set)

	require.Empty(t, fixture.coordinator.sweepStaging.finish())
	require.Contains(t, fixture.log.String(), sweepRecoveryReaderFailure)
	require.NoDirExists(t, filepath.Join(fixture.dir, sweepRecoveryRoot))
	fixture.requireNoStagingLeft(t)
	t.Setenv(sweepRecoveryPathEnv, path)

	require.NoError(t, fixture.coordinator.MergeSweepOutputs(t.Context()))
	require.Equal(t, sweepRecoveryFileBody, readInstalled(t, fixture.dir, filepath.Join(sweepRecoveryRoot, sweepRecoveryFile)))
	fixture.requireNoStagingLeft(t)
}

func TestSweepEarlyStagingDiscardsFilesIfItsReaderFailsAtClose(t *testing.T) {
	fixture := newSweepMergeFixture(t)
	first := fixture.admitFiles(t, sweepRecoveryTask, map[string]string{sweepRecoveryFile: sweepRecoveryFileBody})
	second := fixture.admitFiles(t, sweepRecoveryControlTask, map[string]string{sweepRecoveryControlFile: sweepRecoveryControlBody})
	git, err := exec.LookPath(sweepRecoveryGitCommand)
	require.NoError(t, err)
	bin := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(bin, sweepRecoveryGitCommand), []byte(sweepRecoveryExitWrapper), sweepRecoveryExecutable))
	path := os.Getenv(sweepRecoveryPathEnv)
	t.Setenv(sweepRecoveryRealGitEnv, git)
	t.Setenv(sweepRecoveryPathEnv, bin+string(os.PathListSeparator)+path)
	fixture.stageAhead(t, first, second)

	require.Empty(t, fixture.coordinator.sweepStaging.finish())
	require.Contains(t, fixture.log.String(), sweepStagedAheadMessage)
	require.Contains(t, fixture.log.String(), sweepStageAheadDroppedMessage)
	require.NoDirExists(t, filepath.Join(fixture.dir, sweepRecoveryRoot))
	fixture.requireNoStagingLeft(t)
	t.Setenv(sweepRecoveryPathEnv, path)

	require.NoError(t, fixture.coordinator.MergeSweepOutputs(t.Context()))
	require.Equal(t, sweepRecoveryFileBody, readInstalled(t, fixture.dir, filepath.Join(sweepRecoveryRoot, sweepRecoveryFile)))
	require.Equal(t, sweepRecoveryControlBody, readInstalled(t, fixture.dir, filepath.Join(sweepRecoveryRoot, sweepRecoveryControlFile)))
	fixture.requireNoStagingLeft(t)
}

func TestFailedSweepKeepsScalarExportsButRefusesUncapturedPaths(t *testing.T) {
	fixture := newSweepMergeFixture(t)
	request := fixture.request(KindRun)
	sweep := SweepTask{Request: request, Roots: []string{sweepRecoveryRoot}, ContinueOnError: true}
	result := Result{Header: Header{Protocol: ChoreographyProtocolVersion, Kind: KindRun},
		Status: StatusFailed, FailedPart: release.PartCommands, Exit: sweepRecoveryFailedExit,
		Exports: []ExportedValue{{Name: sweepRecoveryScalarExport, Value: sweepRecoveryScalarValue}}}
	outcome, err := fixture.coordinator.readSweepOutcome(t.Context(), sweepRecoveryTask, sweepRecoveryFirstAttempt,
		release.StageOutcome{}, taskReply{result: result}, sweep)
	require.ErrorContains(t, err, fmt.Sprintf(nodeScriptExitStatusFormat, sweepRecoveryFailedExit))
	require.Len(t, outcome.Exports, sweepRecoverySingleExport)
	require.Equal(t, sweepRecoveryScalarExport, outcome.Exports[sweepRecoveryFirstExport].Name)
	require.Equal(t, sweepRecoveryScalarValue, outcome.Exports[sweepRecoveryFirstExport].Value)
	require.False(t, outcome.OutputAdmissionRejected)

	result.Exports = append(result.Exports, ExportedValue{Name: sweepRecoveryTypedExport,
		DeclaredPath: &ExportedDeclaredPath{Repository: request.Release.Pkg.Repository, Package: request.Release.Pkg.Name,
			Root: sweepRecoveryRoot, Relative: sweepRecoveryMissingFile}})
	outcome, err = fixture.coordinator.readSweepOutcome(t.Context(), sweepRecoveryTask, sweepRecoveryFirstAttempt,
		release.StageOutcome{}, taskReply{result: result}, sweep)
	require.ErrorContains(t, err, fmt.Sprintf(nodeScriptExitStatusFormat, sweepRecoveryFailedExit))
	require.ErrorContains(t, err, string(ReasonOutputIdentity))
	require.True(t, outcome.OutputAdmissionRejected)
	require.Empty(t, outcome.Exports)
	require.Empty(t, fixture.coordinator.sweepOutputs.collectMergeable())
}

func TestSweepOutcomeRejectsMissingInputsAndPromisedOutputs(t *testing.T) {
	fixture := newSweepMergeFixture(t)
	request := fixture.request(KindRun)
	sweep := SweepTask{Request: request, Roots: []string{sweepRecoveryRoot}}
	result := Result{Header: Header{Protocol: ChoreographyProtocolVersion, Kind: KindRun}, Status: StatusSucceeded}
	originalRepository := request.Release.Pkg.Repository
	request.Release.Pkg.Repository = sweepRecoveryOtherRepo
	outcome, err := fixture.coordinator.readSweepOutcome(t.Context(), sweepRecoveryTask, sweepRecoveryFirstAttempt,
		release.StageOutcome{}, taskReply{result: result}, sweep)
	require.ErrorContains(t, err, sweepRecoveryUnownedInput)
	require.ErrorContains(t, err, sweepRecoveryOtherRepo)
	require.Equal(t, release.PartInputs, outcome.FailedPart)
	require.True(t, outcome.OutputAdmissionRejected)
	require.Empty(t, fixture.coordinator.sweepOutputs.collectMergeable())

	request.Release.Pkg.Repository = originalRepository
	outcome, err = fixture.coordinator.readSweepOutcome(t.Context(), sweepRecoveryTask, sweepRecoveryFirstAttempt,
		release.StageOutcome{}, taskReply{result: result}, sweep)
	require.ErrorContains(t, err, string(ReasonBytesMissing))
	require.Equal(t, release.PartOutputs, outcome.FailedPart)
	require.True(t, outcome.OutputAdmissionRejected)
	require.Empty(t, fixture.coordinator.sweepOutputs.collectMergeable())
}
