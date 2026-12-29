// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

func TestReleaseAndSweepRefuseInvalidDispatchArgumentsBeforeStarting(t *testing.T) {
	for _, scenario := range []struct {
		name      string
		release   ReleaseOptions
		sweep     RunOptions
		wantError string
	}{
		{name: "unrecognized dispatch mode", release: ReleaseOptions{DistributionMode: "unknown"},
			sweep: RunOptions{DistributionMode: "unknown"}, wantError: "unsupported distribution mode"},
		{name: "listen address without authenticated return endpoint", release: ReleaseOptions{ReturnListen: runJournalErrorsListen},
			sweep: RunOptions{ReturnListen: runJournalErrorsListen}, wantError: returnListenWithoutEndpointError},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			var logs bytes.Buffer
			app := newTestApp(t.TempDir(), &config.File{}, zerolog.New(&logs))
			results, err := app.Release(t.Context(), scenario.release)
			require.ErrorContains(t, err, scenario.wantError)
			require.Nil(t, results)
			require.ErrorContains(t, app.RunScript(t.Context(), "build", scenario.sweep), scenario.wantError)
			require.Empty(t, logs.String())
			require.Empty(t, app.runID)
			require.Nil(t, app.returnJournal)
		})
	}
}

func TestReleaseAndSweepDoNotWorkAroundUnreadableExplicitCapacity(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("APPDATA", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	slotRoot, err := sharedNodeSlotRoot()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(slotRoot), 0o700))
	require.NoError(t, os.WriteFile(slotRoot, []byte("occupied by a regular file"), 0o600))
	fixture := newTagFixture(t, historyPreviewFormat,
		map[string][]string{historyPreviewPackage: {historyPreviewBaselineTag}}, []string{historyPreviewPackage})
	app := fixture.app
	app.cfg.Execution = &models.ExecutionConfig{Name: "local-capacity", Concurrency: models.Int(1)}
	app.cfg.UnsafeDisableLock = true
	refsBefore := recoveryRefs(t, app.root)

	results, err := app.Release(t.Context(), ReleaseOptions{})
	require.ErrorContains(t, err, "explicit local node capacity cannot be established")
	require.Nil(t, results)
	require.ErrorContains(t, app.RunScript(t.Context(), "build", RunOptions{}), "explicit local node capacity cannot be established")
	require.Nil(t, app.localNodeSlots)
	require.Empty(t, app.localSlotRunID)
	require.Nil(t, app.returnJournal)
	require.Equal(t, refsBefore, recoveryRefs(t, app.root))
	require.FileExists(t, slotRoot)
}

func TestReleaseAndSweepKeepAnUnreadableRetainedRunInPlace(t *testing.T) {
	fixture := newTagFixture(t, historyPreviewFormat,
		map[string][]string{historyPreviewPackage: {historyPreviewBaselineTag}}, []string{historyPreviewPackage})
	app := fixture.app
	app.cfg.UnsafeDisableLock = true
	locator := filepath.Join(runIdentityErrorsRunsDir(app), firstRunJournalActiveLocatorFileName)
	require.NoError(t, os.MkdirAll(filepath.Dir(locator), 0o700))
	invalid := []byte("unreadable active run identity")
	require.NoError(t, os.WriteFile(locator, invalid, 0o600))
	refsBefore := recoveryRefs(t, app.root)

	results, err := app.Release(t.Context(), ReleaseOptions{})
	require.ErrorContains(t, err, firstRunJournalUnsafeActiveLocatorErrorText)
	require.Nil(t, results)
	require.ErrorContains(t, app.RunScript(t.Context(), "build", RunOptions{}), firstRunJournalUnsafeActiveLocatorErrorText)
	retained, err := os.ReadFile(locator)
	require.NoError(t, err)
	require.Equal(t, invalid, retained)
	require.Equal(t, refsBefore, recoveryRefs(t, app.root))
}

func TestReleaseCleanupRefusesToUnlockAfterItsJournalDisappears(t *testing.T) {
	journal := admissionJournalFixture(t, firstRunAdmissionInertState)
	identity, err := journal.read()
	require.NoError(t, err)
	path := filepath.Join(journal.dir, firstRunJournalIdentityFileName)
	require.NoError(t, os.Remove(path))
	app := &App{runID: journal.run, returnJournal: journal, choreographyRetained: true}
	var unlockAttempts int
	cleanup := &releaseCleanup{BeforeUnlock: app.requireChoreographyQuiescent,
		unlock: func() error { unlockAttempts++; return nil }}
	require.Error(t, cleanup.finish())
	require.Zero(t, unlockAttempts)
	app.choreographyBound, app.isCoordinatorClosed = true, true
	require.Error(t, cleanup.finish())
	require.Zero(t, unlockAttempts)
	require.NoError(t, journal.write(identity))
	require.NoError(t, cleanup.finish())
	require.Equal(t, 1, unlockAttempts)
}

func TestReleaseUnderLockRequiresTheComputedPinnedPlan(t *testing.T) {
	fixture := newTagFixture(t, historyPreviewFormat,
		map[string][]string{historyPreviewPackage: {historyPreviewBaselineTag}}, []string{historyPreviewPackage})
	app := fixture.app
	refsBefore := recoveryRefs(t, app.root)
	planned, err := app.planUnderLock(t.Context(), ReleaseOptions{}, nil, &execution.PinnedRunSources{})
	require.ErrorContains(t, err, pinnedPlanningRepositoriesAbsentErrorText)
	require.Nil(t, planned)
	require.Equal(t, refsBefore, recoveryRefs(t, app.root))
	require.Empty(t, app.plannedHeads)
	require.Nil(t, app.receipts)

	planned, err = app.planUnderLock(t.Context(), ReleaseOptions{}, nil, nil)
	require.NoError(t, err)
	require.NotNil(t, planned)
	require.Contains(t, planned.Releases, historyPreviewPackage)
	require.Equal(t, refsBefore, recoveryRefs(t, app.root))
}

func TestReleaseUnderLockRefusesAStaleCheckoutWithoutPreparedEvidence(t *testing.T) {
	fixture, app, _ := newDurableRecoveryApp(t, true)
	localTip := fixture.git("rev-parse", "HEAD")
	remoteTip := fixture.commitEmpty("fix: published by another checkout")
	fixture.git("push", "-q", fixture.store.remote, "HEAD")
	fixture.git("reset", "--hard", localTip)
	var logs bytes.Buffer
	app.log = zerolog.New(&logs)
	refsBefore := recoveryRefs(t, fixture.root)

	planned, err := app.planUnderLock(t.Context(), ReleaseOptions{}, nil, nil)
	require.ErrorContains(t, err, "the checkout is behind "+fixture.store.remote+"/main")
	require.Nil(t, planned)
	require.Contains(t, logs.String(), "refusing to release")
	require.Equal(t, refsBefore, recoveryRefs(t, fixture.root))
	require.Equal(t, remoteTip, recordGit(t, fixture.bare, "rev-parse", recoveryBranchRef))

	app.cfg.Commit.Remote = filepath.Join(fixture.bare, "unavailable")
	planned, err = app.planUnderLock(t.Context(), ReleaseOptions{}, nil, nil)
	require.Error(t, err)
	require.Nil(t, planned)
	require.Contains(t, logs.String(), "git remote verification failed")
	require.Equal(t, refsBefore, recoveryRefs(t, fixture.root))
}

func TestReleaseCleanupRetainsPublicationExclusionOverSignedClosure(t *testing.T) {
	unresolved := errors.New("published output has no established record")
	app := &App{publicationExclusionErr: unresolved, choreographyRetained: true, choreographyBound: true, isCoordinatorClosed: true}
	require.ErrorIs(t, app.requireChoreographyQuiescent(), unresolved)
	app.publicationExclusionErr = nil
	require.NoError(t, app.requireChoreographyQuiescent())
}

func TestReleaseAndSweepRejectUnplaceableTasksBeforeTheirCommands(t *testing.T) {
	fixture := newTagFixture(t, historyPreviewFormat,
		map[string][]string{historyPreviewPackage: {historyPreviewBaselineTag}}, []string{historyPreviewPackage})
	app := fixture.app
	app.cfg.UnsafeDisableLock = true
	libs := app.cfg.Spaces["libs"]
	libs.RunOnly = &models.RunOnly{Build: "choreographer", Publish: "orchestrator"}
	app.cfg.Spaces["libs"] = libs
	app.forgetDiscovery()
	fixtureGit(t, app.root, "commit", "--allow-empty", "-qm", "feat(core): queued command")
	refsBefore := recoveryRefs(t, app.root)

	results, err := app.Release(t.Context(), ReleaseOptions{})
	require.ErrorContains(t, err, "a stage that may only run on a worker has nowhere to run")
	require.Nil(t, results)
	require.ErrorContains(t, app.RunScript(t.Context(), "build", RunOptions{}), "task may only run on a worker")
	require.Equal(t, refsBefore, recoveryRefs(t, app.root))
}
