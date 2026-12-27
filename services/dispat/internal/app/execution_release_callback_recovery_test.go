//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func TestReleaseCallbacksRequireDurableCancellationAndPublicationEvidence(t *testing.T) {
	ctx := t.Context()
	f := newRetainedReleaseReplayFixture(t, nil)
	c := f.coordinator
	options := f.options
	var writeError error
	options.VerifyFirst = func(context.Context) error { return writeError }
	persist, err := execution.NewGitChoreographyPersist(options)
	require.NoError(t, err)
	signedBudgets, err := releaseChoreographyBudgets(f.compiled, f.settings.BuildConcurrency, f.settings.PublishConcurrency)
	require.NoError(t, err)
	budgets := make(map[string]int, len(signedBudgets))
	for _, budget := range signedBudgets {
		budgets[budget.Name] = budget.Capacity
	}
	broker, err := execution.RecoverFirstNodeBroker(ctx, execution.FirstNodeBrokerOptions{
		Binding: options.Binding, GraphRootOID: c.GraphRootOID, InitialMembershipEpochOID: options.InitializationCompleteOID,
		JoinPolicy: c.JoinPolicy, FirstNode: c.Local.Name, Tasks: options.Tasks, Templates: options.Templates,
		Members: c.ChoreographyNodes(), NodeCapacity: map[string]int{c.Local.Name: c.Local.Capacity}, Budgets: budgets,
		ResolveBindings: func(context.Context, string, string) (execution.ChoreographyTaskBindings, error) {
			return execution.ChoreographyTaskBindings{}, nil
		}, Persist: persist, OutcomePolicy: f.compiled.NewOutcomeEvaluator(),
	})
	require.NoError(t, err)
	require.NoError(t, c.AttachChoreography(ctx, persist, broker))
	executor := &release.Executor{}
	bindings := releaseExecutorChoreographyOptions{Executor: executor, Plan: f.selected, Compiled: f.compiled, Coordinator: c, Broker: broker}
	incomplete := bindings
	incomplete.Broker = nil
	require.EqualError(t, f.app.bindReleaseExecutorChoreography(incomplete), choreographyUnboundReleaseBrokerErrorText)
	require.Nil(t, executor.ReserveFirstOnlyTask)
	slots := f.app.localNodeSlots
	f.app.localNodeSlots = nil
	require.EqualError(t, f.app.bindReleaseExecutorChoreography(bindings), choreographyMissingReleaseSlotAuthorityErrorText)
	f.app.localNodeSlots = slots
	require.NoError(t, f.app.bindReleaseExecutorChoreography(bindings))

	var publication, firstOnly, delegated execution.ChoreographyTaskSpec
	for _, spec := range options.Tasks {
		if spec.Virtual {
			continue
		}
		if spec.Kind == execution.KindPublish && spec.LocalAuthority {
			publication = spec
		}
		if spec.ExecutorOwned && !spec.LocalAuthority && spec.Placement == execution.PlacementOrchestrator {
			firstOnly = spec
		}
		if spec.Kind == execution.KindBuild && !spec.ExecutorOwned {
			delegated = spec
		}
	}
	require.NotEmpty(t, publication.Task)
	require.NotEmpty(t, firstOnly.Task)
	require.NotEmpty(t, delegated.Task)

	before, err := persist.LedgerHead(ctx)
	require.NoError(t, err)
	// The callback may not fabricate a publication observation after the
	// protected journal was lost, even when the executor reports success.
	enabled := true
	original := f.app.cfg.Commit
	f.app.cfg.Commit = &config.CommitConfig{Enabled: &enabled}
	f.app.returnJournal = nil
	err = executor.LocalAuthoritySettled(ctx, publication.Task, f.selected.Releases[publication.Package], true, release.OutcomePublished)
	f.app.returnJournal, f.app.cfg.Commit = f.journal, original
	require.ErrorContains(t, err, "journal")
	err = executor.BlockDelegatedFailure(ctx, delegated.Task,
		release.DelegatedFailureEvidence{Part: "build", ErrorSHA256: strings.Repeat("d", 64)}, release.OutcomePublished)
	require.ErrorContains(t, err, "outcome")
	require.Equal(t, before.OID, recordGit(t, f.remote, "rev-parse", f.options.Ledger.Branch))

	stopped, err := broker.StopClaims(ctx)
	require.NoError(t, err)
	writeError = errors.New("the signing authority could not fsync the cancellation")
	releaseSlot, err := executor.ReserveFirstOnlyTask(ctx, firstOnly.Task)
	require.Nil(t, releaseSlot)
	require.ErrorIs(t, err, writeError)
	require.ErrorContains(t, err, "signing inert cancellation")
	require.Equal(t, stopped.OID, recordGit(t, f.remote, "rev-parse", f.options.Ledger.Branch))
	require.False(t, broker.IsInertCancelled(firstOnly.Task))

	writeError = nil
	releaseSlot, err = executor.ReserveFirstOnlyTask(ctx, firstOnly.Task)
	require.Nil(t, releaseSlot)
	require.ErrorIs(t, err, release.ErrSignedPreEffectCancellation)
	require.True(t, broker.IsInertCancelled(firstOnly.Task))
	page, err := persist.ReadEvents(ctx, stopped, 8)
	require.NoError(t, err)
	require.Len(t, page.Events, 1)
	require.Equal(t, firstOnly.Task, page.Events[0].Task)
	require.Equal(t, execution.ChoreographyInertCancelled, page.Events[0].Kind)
	held, err := slots.Held(ctx)
	require.NoError(t, err)
	require.Empty(t, held, "no native command was admitted")
}
