//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

const (
	firstRunCoverageSlotName      = "first-node"
	firstRunCoverageSlotRoot      = "node-slots"
	firstRunCoverageSavedSlotRoot = "offline-node-slots"
)

func TestFirstRunPrepareRetiresUnwrittenLocatorAfterIdentityWriteFails(t *testing.T) {
	runJournalErrorsSkipUnlessPosixUser(t)
	a := runIdentityErrorsApp(t, true)
	base := runIdentityErrorsRunsDir(a)
	runDir := filepath.Join(base, a.runID)
	require.NoError(t, os.MkdirAll(runDir, firstRunJournalPrivateDirectoryMode))
	require.NoError(t, os.WriteFile(filepath.Join(runDir, firstRunJournalOwnerLockFileName), nil, firstRunJournalPrivateFileMode))
	require.NoError(t, os.Chmod(runDir, runJournalErrorsReadOnlyDirMode))
	t.Cleanup(func() { require.NoError(t, os.Chmod(runDir, firstRunJournalPrivateDirectoryMode)) })

	ctx := t.Context()
	activePath := filepath.Join(base, firstRunJournalActiveLocatorFileName)
	require.ErrorIs(t, a.prepareFirstRunIdentity(ctx, runIdentityErrorsEndpoint, runIdentityErrorsListen), os.ErrPermission)
	require.Nil(t, a.returnJournal)
	require.NoFileExists(t, activePath)
	require.NoFileExists(t, filepath.Join(runDir, firstRunJournalIdentityFileName))

	require.NoError(t, os.Chmod(runDir, firstRunJournalPrivateDirectoryMode))
	require.NoError(t, a.prepareFirstRunIdentity(ctx, runIdentityErrorsEndpoint, runIdentityErrorsListen))
	t.Cleanup(func() { require.NoError(t, a.returnJournal.close()) })
	run, err := readActiveRun(activePath)
	require.NoError(t, err)
	require.Equal(t, a.runID, run)
	require.NoError(t, a.finishFirstRunIdentity(true))
	require.NoFileExists(t, activePath)
}

func TestFirstRunFinishRetainsLocatorWhenSlotJournalCannotBeInspected(t *testing.T) {
	a := runIdentityErrorsApp(t, true)
	ctx := t.Context()
	require.NoError(t, a.prepareFirstRunIdentity(ctx, runIdentityErrorsEndpoint, runIdentityErrorsListen))
	t.Cleanup(func() { require.NoError(t, a.returnJournal.close()) })
	original, err := a.returnJournal.read()
	require.NoError(t, err)
	temp := t.TempDir()
	slotRoot := filepath.Join(temp, firstRunCoverageSlotRoot)
	offline := filepath.Join(temp, firstRunCoverageSavedSlotRoot)
	authority, err := execution.OpenNodeSlotAuthority(ctx, slotRoot, firstRunCoverageSlotName, reconcileRecoveryCapacity)
	require.NoError(t, err)
	a.localNodeSlots = authority
	require.NoError(t, os.Rename(slotRoot, offline))

	inspectionFailure, _, _ := strings.Cut(firstRunCapacityInspectionErrorFormat, "%")
	retainedFailure, _, _ := strings.Cut(firstRunActiveReconciliationErrorFormat, "%")
	err = a.finishFirstRunIdentity(true)
	require.ErrorContains(t, err, strings.TrimSpace(inspectionFailure))
	require.ErrorContains(t, err, strings.TrimSpace(retainedFailure))
	require.Nil(t, a.returnJournal)

	require.NoError(t, os.Rename(offline, slotRoot))
	journal, identity, err := reopenActiveFirstRunIdentity(ctx, a.git)
	require.NoError(t, err)
	require.NotNil(t, journal)
	a.returnJournal = journal
	require.Equal(t, original.Run, identity.Run)
	require.Equal(t, original.CertPin, identity.CertPin)
	require.NoError(t, a.finishFirstRunIdentity(true))
	require.NoFileExists(t, filepath.Join(runIdentityErrorsRunsDir(a), firstRunJournalActiveLocatorFileName))
}

func TestFirstNodeBootstrapRetainsSignedRootsWithoutOpeningAdmission(t *testing.T) {
	f := newRetainedRecoveryFixture(t)
	ctx := t.Context()
	tasks := []execution.ChoreographyTaskSpec{{Task: reconcileRecoveryVirtualTask, Virtual: true}}
	binding := execution.ChoreographyRunBinding{Run: f.initial.Run, Generation: reconcileRecoveryGeneration,
		PlanDigest: reconcileRecoveryPlan}
	graph, err := execution.DigestChoreographyLogicalGraph(execution.ChoreographyLogicalGraphInventory{
		Binding: binding, AlgorithmVersion: execution.ChoreographyGraphAlgorithmVersion,
		SemanticGraphDigest: reconcileRecoverySemanticGraph, Tasks: tasks})
	require.NoError(t, err)
	binding.GraphDigest = graph
	local := execution.LocalNode{Name: reconcileRecoveryNode, Capacity: reconcileRecoveryCapacity,
		AuthorityID: strings.Repeat(reconcileRecoveryAuthorityDigit, reconcileRecoveryAuthorityLength)}
	c := execution.NewCoordinator(binding.Run, binding.PlanDigest, binding.Generation, local, nil, nil,
		f.signer, execution.Timeouts{}, f.limits, zerolog.Nop())
	require.NoError(t, c.SetCanonicalChoreographyMailbox(f.remote, f.mailbox))
	c.Pool = execution.NewPool(nil, nil, local, zerolog.Nop())
	c.Mode = string(execution.DistributionCompilation)
	c.AlgorithmVersion, c.GraphDigest = execution.ChoreographyGraphAlgorithmVersion, binding.GraphDigest
	c.ReturnEndpoint, c.ReturnCertSHA256 = f.initial.Endpoint, f.initial.CertPin
	c.JoinPolicy = execution.ChoreographyJoinPolicy{AdmissionDurationSeconds: reconcileRecoveryAdmissionSeconds,
		Authorized: []execution.ChoreographyAuthorizedNode{{Name: local.Name, CoordinationEndpoint: f.remote}}}
	require.EqualError(t, f.app.prepareRunChoreographyBootstrap(ctx, c), pinnedPlanningRunInputsAbsentErrorText)

	head := recordGit(t, f.root, "rev-parse", reconcileRecoveryHead)
	anchor := recordGit(t, f.root, "rev-parse", reconcileRecoveryPlannedHead)
	pinned, err := execution.CapturePinnedRunSources(ctx, execution.PinnedSourceCaptureOptions{
		Sources:        []execution.Source{{Path: ".", Dir: f.root, Head: head}},
		OpenRepository: f.app.openRepository, Store: f.app.git, Log: zerolog.Nop()})
	require.NoError(t, err)
	t.Cleanup(pinned.Close)
	var options RunOptions
	options.Window.Since = anchor
	selection, planningOptions, err := f.app.pinnedSweepDocuments(reconcileRecoveryScript, options, nil)
	require.NoError(t, err)
	nativeRef := execution.PinnedNativeRef{Repository: firstRunCoverageSlotName, Name: "core/v1", Object: anchor}
	f.app.pinnedNativeRefs = []execution.PinnedNativeRef{nativeRef}
	c.PinnedSources = pinned
	c.PinnedInputs = &execution.PinnedRunInputs{Selection: selection, Options: planningOptions, Repositories: pinned.Repositories,
		SinceAnchor: &execution.PinnedSinceAnchor{Repository: firstRunCoverageSlotName, OID: anchor}}
	require.EqualError(t, f.app.prepareRunChoreographyBootstrap(ctx, c),
		fmt.Sprintf(pinnedPlanningTagSourceAbsentErrorFormat, nativeRef.Name, nativeRef.Repository))
	f.app.pinnedNativeRefs = nil
	require.EqualError(t, f.app.prepareRunChoreographyBootstrap(ctx, c), pinnedPlanningSinceAnchorRepositoryAbsentErrorText)
	prior, err := f.journal.read()
	require.NoError(t, err)
	require.Empty(t, prior.BootstrapOID)
	require.Empty(t, c.BootstrapOID)

	c.PinnedInputs.SinceAnchor.Repository = retainedRunAbsentValueText
	require.NoError(t, f.app.prepareRunChoreographyBootstrap(ctx, c))
	channel := &runReturnChannel{gate: &runReturnGate{}}
	bindOptions := choreographyBindOptions{Coordinator: c, ReturnChannel: channel, Tasks: tasks,
		SemanticGraphDigest: reconcileRecoverySemanticGraph,
		Budgets:             []execution.ChoreographyRuntimeBudget{{Name: execution.ChoreographyBudgetBuild, Capacity: reconcileRecoveryCapacity}}}

	identityPath := filepath.Join(f.journal.dir, firstRunJournalIdentityFileName)
	require.NoError(t, os.Chmod(identityPath, runJournalErrorsSharedMode))
	broker, err := f.app.initializeAndBindChoreography(ctx, bindOptions)
	require.ErrorContains(t, err, firstRunJournalUnsafeIdentityFileErrorText)
	require.Nil(t, broker)
	require.Empty(t, recordGit(t, f.remote, "for-each-ref"))
	require.Equal(t, http.StatusServiceUnavailable, bootstrapCoverageReturnStatus(channel, bootstrapCoverageClaimPath))
	require.NoError(t, os.Chmod(identityPath, firstRunJournalPrivateFileMode))

	broker, err = f.app.initializeAndBindChoreography(ctx, bindOptions)
	require.EqualError(t, err, choreographyMissingInputResolverErrorText)
	require.Nil(t, broker)
	require.False(t, f.app.choreographyBound)
	require.True(t, f.app.choreographyRetained)
	require.Equal(t, http.StatusServiceUnavailable, bootstrapCoverageReturnStatus(channel, bootstrapCoverageClaimPath))

	retained, err := execution.ReadRetainedChoreographyIdentity(ctx, execution.RetainedChoreographyFeedOptions{
		Mailbox: f.mailbox, Binding: binding, BootstrapOID: c.BootstrapOID,
		MaxDocumentBytes: f.limits.MaxManifestBytes, MaxTagBytes: f.limits.MaxPackBytes})
	require.NoError(t, err)
	require.Equal(t, c.PinnedInputs.SinceAnchor, retained.Bootstrap.PinnedInputs.SinceAnchor)
	require.Equal(t, c.GraphRootOID, retained.GraphRootOID)
	require.Equal(t, []execution.ChoreographyTaskSpec{{Task: tasks[0].Task, Virtual: true}}, retained.Carrier.Tasks)
	identity, err := f.journal.read()
	require.NoError(t, err)
	require.Equal(t, c.BootstrapOID, identity.BootstrapOID)
	require.Equal(t, binding.Generation, identity.Generation)
	require.Equal(t, retained.Ledger.OID, identity.LedgerRootOID)
	require.Equal(t, firstRunAdmissionInertState, identity.AdmissionState)
}
