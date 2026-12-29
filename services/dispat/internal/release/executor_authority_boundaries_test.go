// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

func TestReleaseRefusesMissingOrFailedTaskAuthority(t *testing.T) {
	unavailable := errors.New("task authority offline")
	for _, tc := range []struct {
		name             string
		setup            func(*Executor)
		want             string
		wrapsUnavailable bool
		wantBuilds       int
	}{
		{
			name: "first-only denial has no recorder",
			setup: func(e *Executor) {
				e.BeginFirstOnlyTask = authorityBoundaryClaim
			},
			want: "has no denied-admission recorder",
		},
		{
			name: "first-only placement has no release",
			setup: func(e *Executor) {
				e.BeginFirstOnlyTask = authorityBoundaryClaim
				e.BlockFirstOnlyTask = authorityBoundaryBlock
				e.ReserveFirstOnlyTask = func(context.Context, string) (func(), error) { return nil, nil }
			},
			want: "first-only placement returned no release",
		},
		{
			name: "physical reservation has no settlement",
			setup: func(e *Executor) {
				e.LocalTaskLifecycle = func(context.Context, string) (func(context.Context, string) error, error) {
					return nil, nil
				}
			},
			want: "local task lifecycle returned no settlement",
		},
		{
			name: "first-only claim has no settlement",
			setup: func(e *Executor) {
				e.BeginFirstOnlyTask = func(context.Context, string) (func(context.Context, bool, PackageOutcome) error, error) {
					return nil, nil
				}
				e.BlockFirstOnlyTask = authorityBoundaryBlock
			},
			want: "first-only task claim returned no settlement",
		},
		{
			name: "first-only claim panics",
			setup: func(e *Executor) {
				e.BeginFirstOnlyTask = func(context.Context, string) (func(context.Context, bool, PackageOutcome) error, error) {
					panic("claim authority interrupted")
				}
				e.BlockFirstOnlyTask = authorityBoundaryBlock
			},
			want: "first-only task claim panicked: claim authority interrupted",
		},
		{
			name: "distributed reservation fails",
			setup: func(e *Executor) {
				e.Remote = &authorityBoundaryRemote{reserve: func(StageReservationRequest) (StageReservationx, error) {
					return nil, unavailable
				}}
			},
			want:             "reserving distributed task",
			wrapsUnavailable: true,
		},
		{
			name: "native claim fails",
			setup: func(e *Executor) {
				e.BeginFirstOnlyTask = authorityBoundaryClaim
				e.BlockFirstOnlyTask = authorityBoundaryBlock
				e.BeginLocalAuthorityTask = func(context.Context, string) error { return unavailable }
				e.BlockLocalAuthorityTask = authorityBoundaryBlock
				e.LocalAuthoritySettled = func(context.Context, string, *plan.Release, bool, PackageOutcome) error { return nil }
			},
			want:             "claiming local authority task",
			wrapsUnavailable: true,
			wantBuilds:       1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner, tagger := &fakeRunner{}, &fakeTagger{}
			e := newExecutor(execSpec{Runner: runner, Tagger: tagger, Build: 1, Publish: 1})
			tc.setup(e)
			p := mkPlan(planSpec{Names: []string{"a"}})
			compiled, err := e.CompileTaskGraph(p)
			require.NoError(t, err)
			results, err := e.RunCompiled(t.Context(), p, compiled)
			require.ErrorContains(t, err, tc.want)
			if tc.wrapsUnavailable {
				require.ErrorIs(t, err, unavailable)
			}
			require.Equal(t, tc.wantBuilds, runner.countPrefix("build"))
			require.Zero(t, runner.countPrefix("publish"))
			require.Empty(t, tagger.tags)
			require.NotEqual(t, StatusPublished, results["a"].Status)
		})
	}
}

func authorityBoundaryClaim(context.Context, string) (func(context.Context, bool, PackageOutcome) error, error) {
	return func(context.Context, bool, PackageOutcome) error { return nil }, nil
}

func authorityBoundaryBlock(context.Context, string, string, PackageOutcome) error {
	return nil
}

type authorityBoundaryRemote struct {
	fakeRemote
	reserve func(StageReservationRequest) (StageReservationx, error)
}

func (r *authorityBoundaryRemote) ReserveStage(_ context.Context, request StageReservationRequest) (StageReservationx, error) {
	return r.reserve(request)
}

func TestReleaseCancelsTaskAdmittedAfterItsPhysicalWait(t *testing.T) {
	runner, tagger := &fakeRunner{}, &fakeTagger{}
	e := newExecutor(execSpec{Runner: runner, Tagger: tagger, Build: 1, Publish: 1})
	p := mkPlan(planSpec{Names: []string{"a"}})
	compiled, err := e.CompileTaskGraph(p)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	type settlement struct {
		taskID, status string
		cause          error
	}
	var settlements []settlement
	e.LocalTaskLifecycle = func(_ context.Context, id string) (func(context.Context, string) error, error) {
		cancel()
		return func(ctx context.Context, status string) error {
			settlements = append(settlements, settlement{id, status, ctx.Err()})
			return nil
		}, nil
	}

	results, err := e.RunCompiled(ctx, p, compiled)
	require.NoError(t, err)
	require.Equal(t, StatusCancelled, results["a"].Status)
	require.Empty(t, runner.events)
	require.Empty(t, tagger.tags)
	require.Len(t, settlements, 1)
	require.NotEmpty(t, settlements[0].taskID)
	require.Equal(t, "confirmed-stop", settlements[0].status)
	require.NoError(t, settlements[0].cause, "capacity must be released using a live settlement context")
}
