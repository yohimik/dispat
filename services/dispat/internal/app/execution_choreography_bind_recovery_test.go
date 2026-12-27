//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

func TestChoreographyBindRetainsThePublishedGraphWhenFrameIndexingFails(t *testing.T) {
	f := newRetainedReleaseReplayFixture(t, nil)
	ctx, log := t.Context(), zerolog.Nop()
	first := f.coordinator
	endpoint := t.TempDir()
	fixtureGit(t, endpoint, "init", "--bare", "-q")
	c := execution.NewCoordinator(first.Run, first.PlanDigest, first.Generation, first.Local,
		nil, nil, f.signer, first.Timeouts, first.Limits, log)
	c.Pool = execution.NewPool(nil, nil, c.Local, log)
	c.GraphDigest, c.Mode, c.AlgorithmVersion = first.GraphDigest, first.Mode, first.AlgorithmVersion
	c.ReturnEndpoint, c.ReturnCertSHA256 = first.ReturnEndpoint, first.ReturnCertSHA256
	c.JoinPolicy = first.JoinPolicy
	c.JoinPolicy.Authorized = []execution.ChoreographyAuthorizedNode{{Name: c.Local.Name, CoordinationEndpoint: endpoint}}
	c.PinnedInputs, c.PinnedSources = first.PinnedInputs, first.PinnedSources
	mailbox := execution.NewGitMailbox(endpoint, f.app.git, f.signer, log)
	require.NoError(t, c.SetCanonicalChoreographyMailbox(endpoint, mailbox))
	require.NoError(t, c.PrepareChoreographyBootstrap(ctx, execution.CoordinatorBootstrapSources{}))

	tasks := slices.Clone(f.options.Tasks)
	for i := range tasks {
		tasks[i].Branch, tasks[i].ReservationOID = "", ""
	}
	budgets, err := releaseChoreographyBudgets(f.compiled, f.settings.BuildConcurrency, f.settings.PublishConcurrency)
	require.NoError(t, err)
	channel := &runReturnChannel{gate: &runReturnGate{}, probe: http.NotFoundHandler()}
	factoryCalls := 0
	options := choreographyBindOptions{Coordinator: c, ReturnChannel: channel,
		Tasks: tasks, Templates: f.options.Templates, PackagePolicies: releaseChoreographyPackagePolicies(f.compiled),
		SemanticGraphDigest: f.compiled.Digest(), Budgets: budgets, OutcomePolicy: f.compiled.NewOutcomeEvaluator(),
		ResolveBindingsFactory: func(persist *execution.GitChoreographyPersist, ledger string) (
			func(context.Context, string, string) (execution.ChoreographyTaskBindings, error), error) {
			factoryCalls++
			retained, err := f.journal.read()
			require.NoError(t, err)
			require.Equal(t, ledger, retained.LedgerRootOID)
			require.Equal(t, c.BootstrapOID, retained.BootstrapOID)
			require.Equal(t, firstRunAdmissionInertState, retained.AdmissionState)
			require.NotEmpty(t, c.GraphRootOID)

			// A repeated logical entry cannot produce an exact frame index.
			duplicate := append(slices.Clone(tasks), tasks[0])
			return f.app.newReleaseChoreographyBindingCache(releaseChoreographyBindingCacheOptions{
				Plan: f.selected, Compiled: f.compiled, Coordinator: c, Persist: persist,
				LedgerRootOID: ledger, Tasks: duplicate, Templates: f.options.Templates,
			})
		},
	}

	broker, err := f.app.initializeAndBindChoreography(ctx, options)
	require.ErrorContains(t, err, firstRunJournalLedgerAlreadyPreparedErrorText)
	require.Nil(t, broker)
	require.Zero(t, factoryCalls)
	require.Empty(t, c.GraphRootOID)
	require.Empty(t, recordGit(t, endpoint, "for-each-ref", "--format=%(refname)", "refs/heads/"))
	require.NoError(t, f.journal.recordBootstrap(c.BootstrapOID, c.Generation))

	broker, err = f.app.initializeAndBindChoreography(ctx, options)
	require.ErrorContains(t, err, "repeats a logical task")
	require.Nil(t, broker)
	require.Equal(t, 1, factoryCalls)
	require.True(t, f.app.choreographyRetained)
	require.False(t, f.app.choreographyBound)
	inert, err := f.app.isUnboundChoreographyInert()
	require.NoError(t, err)
	require.True(t, inert)
	graphBranch := execution.FormatChoreographyGraphRootBranch(c.Run)
	require.Equal(t, c.GraphRootOID, recordGit(t, endpoint, "rev-parse", graphBranch))
	before := recordGit(t, endpoint, "for-each-ref", "--format=%(refname) %(objectname)", "refs/heads/")
	require.NotEmpty(t, before)

	request := httptest.NewRequest(http.MethodPost, returnHandlerChoreographyRoute, nil)
	response := httptest.NewRecorder()
	channel.gate.ServeHTTP(response, request)
	require.Equal(t, http.StatusServiceUnavailable, response.Code)
	require.Contains(t, response.Body.String(), runReturnNotReadyErrorText)
	require.Empty(t, channel.tempDir)

	broker, err = f.app.initializeAndBindChoreography(ctx, options)
	require.ErrorContains(t, err, "preflight")
	require.Nil(t, broker)
	require.Equal(t, 1, factoryCalls)
	require.Equal(t, before, recordGit(t, endpoint, "for-each-ref", "--format=%(refname) %(objectname)", "refs/heads/"))
}
