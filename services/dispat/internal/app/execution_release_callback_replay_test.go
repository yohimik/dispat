//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func TestReleaseCallbacksRejectWrongGraphAuthorityBeforeNativeEffects(t *testing.T) {
	f := newRetainedReleaseReplayFixture(t, nil)
	ctx := t.Context()
	c := f.coordinator
	budgets, err := releaseChoreographyBudgets(f.compiled, f.settings.BuildConcurrency, f.settings.PublishConcurrency)
	require.NoError(t, err)
	capacity := make(map[string]int, len(budgets))
	for _, budget := range budgets {
		capacity[budget.Name] = budget.Capacity
	}
	broker, err := execution.RecoverFirstNodeBroker(ctx, execution.FirstNodeBrokerOptions{
		Binding: f.options.Binding, GraphRootOID: c.GraphRootOID, InitialMembershipEpochOID: f.options.InitializationCompleteOID,
		FirstNode: c.Local.Name, Members: c.ChoreographyNodes(), NodeCapacity: map[string]int{c.Local.Name: c.Local.Capacity},
		Budgets: capacity, Tasks: f.options.Tasks, Templates: f.options.Templates, JoinPolicy: c.JoinPolicy,
		Persist: f.persist, OutcomePolicy: f.compiled.NewOutcomeEvaluator(),
	})
	require.NoError(t, err)
	require.NoError(t, c.AttachChoreography(ctx, f.persist, broker))
	executor := &release.Executor{}
	err = f.app.bindReleaseExecutorChoreography(releaseExecutorChoreographyOptions{
		Executor: executor, Plan: f.selected, Compiled: f.compiled, Coordinator: c, Broker: broker,
	})
	require.NoError(t, err)
	var publish, delegated string
	for _, shape := range f.compiled.TaskShapes() {
		if shape.Kind == execution.KindPublish {
			publish = shape.ID
		}
		if !shape.FirstOnly && !shape.Virtual && shape.Kind == execution.KindBuild {
			delegated = shape.ID
		}
	}
	require.NotEmpty(t, publish)
	require.NotEmpty(t, delegated)
	rel := f.selected.Releases[retainedEvidencePackage]
	require.NotNil(t, rel)
	before, err := f.persist.LedgerHead(ctx)
	require.NoError(t, err)
	branch := execution.FormatChoreographyTaskBranch(c.Run, publish)
	reservation := recordGit(t, f.remote, "rev-parse", branch)

	ticket, err := executor.BeginFirstOnlyTask(ctx, delegated)
	require.EqualError(t, err, choreographyMissingNativeTicketTaskErrorText)
	require.Nil(t, ticket)
	require.EqualError(t, executor.BlockFirstOnlyTask(ctx, delegated, publish, release.OutcomeFailed), choreographyFirstOnlyBlockMismatchErrorText)
	require.EqualError(t, executor.BlockDelegatedTask(ctx, publish, delegated, release.OutcomeFailed), choreographyDelegatedBlockMismatchErrorText)
	require.EqualError(t, executor.BlockDelegatedTask(ctx, delegated, "", release.OutcomeFailed), choreographyMissingBlockedIdentityErrorText)
	require.EqualError(t, executor.BlockDelegatedFailure(ctx, publish, release.DelegatedFailureEvidence{}, release.OutcomeFailed),
		fmt.Sprintf(choreographyNondelegatedFailureErrorFormat, publish))
	require.EqualError(t, executor.TaskOutcomeSettled(ctx, publish, release.OutcomeFailed), choreographyNondelegatedSettlementErrorText)
	require.EqualError(t, executor.BeginLocalAuthorityTask(ctx, delegated), choreographyLocalAuthorityClaimMismatchErrorText)
	require.EqualError(t, executor.BeginLocalAuthorityTask(ctx, publish), fmt.Sprintf(localClaimLeaseMissingErrorFormat, publish))
	require.EqualError(t, executor.LocalAuthoritySettled(ctx, delegated, rel, true, ""), choreographyLocalEffectTaskMismatchErrorText)
	require.ErrorContains(t, executor.LocalAuthoritySettled(ctx, publish, rel, true, ""), "local release tag "+rel.TagName()+" cannot be read")
	require.EqualError(t, executor.BlockLocalAuthorityTask(ctx, delegated, publish, release.OutcomeFailed), choreographyLocalAuthorityBlockMismatchErrorText)
	require.Equal(t, before.OID, recordGit(t, f.remote, "rev-parse", f.options.Ledger.Branch))
	require.Equal(t, reservation, recordGit(t, f.remote, "rev-parse", branch))
	held, err := f.app.localNodeSlots.Held(ctx)
	require.NoError(t, err)
	require.Empty(t, held)

	stopped, err := broker.StopClaims(ctx)
	require.NoError(t, err)
	done, err := executor.ReserveFirstOnlyTask(ctx, publish)
	require.ErrorIs(t, err, release.ErrSignedPreEffectCancellation)
	require.Nil(t, done)
	require.True(t, broker.IsInertCancelled(publish))
	require.ErrorContains(t, executor.TaskOutcomeSettled(ctx, publish, ""), "inert cancellation requires")
	require.True(t, broker.IsInertCancelled(publish))
	require.NoError(t, executor.TaskOutcomeSettled(ctx, publish, release.OutcomeCancelled))
	require.False(t, broker.IsInertCancelled(publish))

	page, err := f.persist.ReadEvents(ctx, stopped, retainedRunEventPageSizeCount)
	require.NoError(t, err)
	require.Len(t, page.Events, 2)
	require.Equal(t, execution.ChoreographyInertCancelled, page.Events[0].Kind)
	require.Equal(t, execution.ChoreographyInertCancelSettled, page.Events[1].Kind)
	require.Equal(t, publish, page.Events[0].Task)
	require.Equal(t, publish, page.Events[1].Task)
	require.Equal(t, string(release.OutcomeCancelled), page.Events[1].PackageOutcome)
	require.Equal(t, page.Events[0].TaskOID, recordGit(t, f.remote, "rev-parse", branch))
	held, err = f.app.localNodeSlots.Held(ctx)
	require.NoError(t, err)
	require.Empty(t, held)
}
