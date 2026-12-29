// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/workspaceenv"
)

func TestWorkspacePublicationReturnsAllLanesAfterSettlementRefusal(t *testing.T) {
	fixture := newSettleFleet(t, true, false)
	recorder := fixture.recorder
	apiBefore, sdkBefore := recoveryRefs(t, fixture.api), recoveryRefs(t, fixture.sdk)

	unlock, err := recorder.acquirePublish(t.Context(), fixture.rel)
	require.ErrorContains(t, err, "release commits are disabled")
	require.Equal(t, config.DiagnosticBoundary, config.DiagnosticCode(err))
	require.Nil(t, unlock)
	require.Empty(t, recorder.byName["api"].publishGate)
	require.Empty(t, recorder.byName["sdk"].publishGate)
	require.Equal(t, apiBefore, recoveryRefs(t, fixture.api))
	require.Equal(t, sdkBefore, recoveryRefs(t, fixture.sdk))

	recorder.byName["sdk"].repo.Commit.Enabled = recorder.byName["api"].repo.Commit.Enabled
	for _, record := range recorder.ordered {
		record.expectedHead = recordGit(t, record.repo.Root, "rev-parse", "HEAD")
	}
	unlock, err = recorder.acquirePublish(t.Context(), fixture.rel)
	require.NoError(t, err)
	require.NotNil(t, unlock)
	require.Len(t, recorder.byName["api"].publishGate, 1)
	require.Empty(t, recorder.byName["sdk"].publishGate)
	require.Equal(t, fixture.head, recordGit(t, fixture.api, "rev-parse", "HEAD:.links/sdk"))
	unlock()
	unlock()
	require.Empty(t, recorder.byName["api"].publishGate)
}

func TestWorkspacePublicationRefusesMissingAndCancelledLanesWithoutLosingCapacity(t *testing.T) {
	workspace, rel := recordFixture(t, false, false)
	sourceName := rel.Pkg.Repository
	source := workspace.byName[sourceName]

	held, err := workspace.takeLanes(t.Context(), []string{sourceName, sourceName, "unknown"})
	require.ErrorContains(t, err, "no repository unknown to reserve for publication")
	require.Nil(t, held)
	require.Empty(t, source.publishGate)

	sourceHold, err := workspace.takeLanes(t.Context(), []string{sourceName})
	require.NoError(t, err)
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	held, err = workspace.takeLanes(cancelled, []string{sourceName})
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, held)
	require.Len(t, source.publishGate, 1, "the existing holder still owns its lane")
	sourceHold[sourceName]()
	require.Empty(t, source.publishGate)

	unlock, err := workspace.acquirePublish(t.Context(), rel)
	require.NoError(t, err)
	require.NotNil(t, unlock)
	require.Len(t, source.publishGate, 1)
	unlock()
	require.Empty(t, source.publishGate)
}

func TestWorkspaceSnapshotRejectsPublicationWithoutItsPlannerIdentity(t *testing.T) {
	workspace, rel := recordFixture(t, false, false)
	require.NoError(t, workspace.captureSnapshot(t.Context(), nil))
	source := workspace.byName[rel.Pkg.Repository]
	original := source.snapshot.expected
	err := workspace.verifySnapshot(t.Context(), &plan.Release{})
	require.ErrorContains(t, err, "release has no package identity")
	require.Equal(t, config.DiagnosticRepositoryInvalid, config.DiagnosticCode(err))
	err = workspace.verifySnapshot(t.Context(), rel)
	require.ErrorContains(t, err, "release "+rel.Pkg.Name+" has no repository input closure")
	require.Equal(t, config.DiagnosticRepositoryInvalid, config.DiagnosticCode(err))
	require.Equal(t, original, source.snapshot.expected)

	pl := snapshotPlan(t, workspace, rel)
	workspace.setSnapshotPlan(pl)
	require.NoError(t, workspace.prepare(t.Context(), pl))
	require.NoError(t, workspace.verifySnapshot(t.Context(), rel))
}

type observeSnapshotHead struct {
	t           *testing.T
	onFirstRead func()
	readCount   int
}

func (observer *observeSnapshotHead) Write(raw []byte) (int, error) {
	var line struct {
		Message   string   `json:"message"`
		Arguments []string `json:"args"`
	}
	require.NoError(observer.t, json.Unmarshal(raw, &line))
	if line.Message == "git" && len(line.Arguments) == 2 && line.Arguments[0] == "rev-parse" &&
		line.Arguments[1] == "HEAD^{commit}" {
		observer.readCount++
		if observer.readCount == 1 {
			observer.onFirstRead()
		}
	}
	return len(raw), nil
}

func TestWorkspaceSnapshotRepeatsObservationIfNativeJournalChangesDuringRead(t *testing.T) {
	workspace, rel, scope := nativeAdmissionFixture(t)
	source := workspace.byName[rel.Pkg.Repository]
	prior := source.expectedHead
	proof := nativeTransitionFor(nativeTransitionSpec{release: rel, owner: source.repo.Name, priorHead: prior})
	proof.Kind = workspaceenv.NativeTransitionSourceRecord
	observer := &observeSnapshotHead{t: t, onFirstRead: func() {
		token, err := workspaceenv.BeginNativeTransition(scope, proof)
		require.NoError(t, err)
		proof.NewHead = prior
		require.NoError(t, workspaceenv.CompleteNativeTransition(scope, token, proof))
	}}
	source.git.Log = zerolog.New(observer).Level(zerolog.TraceLevel)

	require.NoError(t, workspace.verifySnapshot(t.Context(), rel))
	require.GreaterOrEqual(t, observer.readCount, 2, "the first Git observation preceded a new journal revision")
	require.Equal(t, prior, source.expectedHead)
	require.Empty(t, recordGit(t, source.repo.Root, "for-each-ref", "refs/tags"))
}

func TestWorkspaceSnapshotRefusesWhenItsNativeJournalClosesDuringRead(t *testing.T) {
	for _, isClosedDuringRead := range []bool{true, false} {
		name := "closed before reading Git"
		if isClosedDuringRead {
			name = "closed after reading HEAD"
		}
		t.Run(name, func(t *testing.T) {
			workspace, rel, _ := nativeAdmissionFixture(t)
			source := workspace.byName[rel.Pkg.Repository]
			refsBefore, headBefore := recoveryRefs(t, source.repo.Root), source.expectedHead
			observer := &observeSnapshotHead{t: t, onFirstRead: func() {
				if isClosedDuringRead {
					require.NoError(t, workspace.pins.live.Close())
				}
			}}
			source.git.Log = zerolog.New(observer).Level(zerolog.TraceLevel)
			if !isClosedDuringRead {
				require.NoError(t, workspace.pins.live.Close())
			}

			err := workspace.verifySnapshot(t.Context(), rel)
			require.ErrorContains(t, err, "live pin context is closed")
			require.Equal(t, config.DiagnosticRepositoryInvalid, config.DiagnosticCode(err))
			if isClosedDuringRead {
				require.ErrorContains(t, err, "rechecking native journal revision")
				require.Equal(t, 1, observer.readCount)
			} else {
				require.ErrorContains(t, err, "reading native journal revision")
				require.Zero(t, observer.readCount)
			}
			require.Equal(t, headBefore, source.expectedHead)
			require.Equal(t, refsBefore, recoveryRefs(t, source.repo.Root))
		})
	}
}
