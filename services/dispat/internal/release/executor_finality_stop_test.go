// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
)

func TestChoreographyFinalityFailureStopsRelease(t *testing.T) {
	unavailable := errors.New("finality store unavailable")
	for _, scenario := range []struct {
		name    string
		setup   func(*taskCtx, *Result)
		message string
		cause   error
	}{
		{
			name: "proof read fails",
			setup: func(tc *taskCtx, res *Result) {
				res.Status = StatusFailed
				tc.firstOnlyFailed = true
				tc.Remote = &fakeRemote{}
				tc.TaskOutcomeSettled = func(context.Context, string, PackageOutcome) error { return nil }
				tc.ProveDelegatedNoClaim = func(context.Context, string) (string, bool, error) {
					return "", false, unavailable
				}
			},
			message: "proving no claim",
			cause:   unavailable,
		},
		{
			name: "proof is missing its blocker",
			setup: func(tc *taskCtx, res *Result) {
				res.Status = StatusFailed
				tc.firstOnlyFailed = true
				tc.Remote = &fakeRemote{}
				tc.TaskOutcomeSettled = func(context.Context, string, PackageOutcome) error { return nil }
				tc.ProveDelegatedNoClaim = func(context.Context, string) (string, bool, error) {
					return "", true, nil
				}
			},
			message: "has no proven no-claim finality",
		},
		{
			name: "delegated failure has no causal sibling finality",
			setup: func(tc *taskCtx, res *Result) {
				res.Status = StatusFailed
				tc.recordSettlement(task{"a", taskTest, ""})
				tc.noClaim = &NoClaimFinality{Blocker: "a"}
			},
			message: "failed no-claim task",
		},
		{
			name: "signed terminal has no recorder",
			setup: func(tc *taskCtx, res *Result) {
				tc.recordSignedPreEffectCancellation(res)
			},
			message: "has no blocked-task recorder",
		},
		{
			name: "signed terminal cannot be persisted",
			setup: func(tc *taskCtx, res *Result) {
				tc.recordSignedPreEffectCancellation(res)
				tc.TaskOutcomeSettled = func(context.Context, string, PackageOutcome) error { return unavailable }
			},
			message: "persisting no-claim task",
			cause:   unavailable,
		},
		{
			name: "accepted failure has no causal sibling finality",
			setup: func(tc *taskCtx, res *Result) {
				res.Status = StatusFailed
				tc.recordSettlement(task{"a", taskTest, ""})
				// The app binds both recorders up front. Install this one
				// late, in the same goroutine, to exercise the guard.
				tc.PackageOutcomeSettled = func(context.Context, string, string, PackageOutcome) error {
					tc.TaskOutcomeSettled = func(context.Context, string, PackageOutcome) error { return nil }
					return nil
				}
			},
			message: "failed accepted task",
		},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			p := mkPlan(planSpec{Names: []string{"a"}})
			r := newRunFor(p, map[string]bool{"a": true}, &fakeRunner{})
			var logs bytes.Buffer
			r.runLog = logbridge.FromZerolog(zerolog.New(zerolog.SyncWriter(&logs)))
			ctx, stop := context.WithCancelCause(t.Context())
			defer stop(nil)
			r.stop = stop
			build := task{"a", taskBuild, ""}
			r.enter(build.pkg)
			tc := &taskCtx{run: r, t: build, rel: p.Releases[build.pkg], stage: r.plans[build.pkg].stage(build), log: r.runLog}
			res := r.results[build.pkg]
			scenario.setup(tc, res)

			tc.finishTask(ctx, res)

			require.ErrorContains(t, context.Cause(ctx), scenario.message)
			require.ErrorContains(t, r.outcomeErr, scenario.message)
			require.Same(t, context.Cause(ctx), r.outcomeErr)
			require.Contains(t, logs.String(), scenario.message)
			if scenario.cause != nil {
				require.ErrorIs(t, r.outcomeErr, scenario.cause)
			}
		})
	}
	t.Run("compiled proof read fails", func(t *testing.T) {
		p := mkPlan(planSpec{Names: []string{"a"}})
		e := newExecutor(execSpec{Runner: &fakeRunner{}, Tagger: &fakeTagger{}, Build: 1, Publish: 1})
		e.Remote = &fakeRemote{failBuild: "a", failPart: PartInputs}
		e.TaskOutcomeSettled = func(context.Context, string, PackageOutcome) error { return nil }
		e.ProveDelegatedNoClaim = func(context.Context, string) (string, bool, error) {
			return "", false, unavailable
		}
		compiled, err := e.CompileTaskGraph(p)
		require.NoError(t, err)

		results, err := e.RunCompiled(t.Context(), p, compiled)

		require.Equal(t, StatusFailed, results["a"].Status)
		require.ErrorIs(t, err, unavailable)
	})
	t.Run("compiled signed terminal cannot be persisted", func(t *testing.T) {
		p := mkPlan(planSpec{Names: []string{"a"}})
		runner := &fakeRunner{}
		e := newExecutor(execSpec{Runner: runner, Tagger: &fakeTagger{}, Build: 1, Publish: 1})
		e.BeginFirstOnlyTask = authorityBoundaryClaim
		e.BlockFirstOnlyTask = authorityBoundaryBlock
		e.ReserveFirstOnlyTask = func(context.Context, string) (func(), error) {
			return nil, ErrSignedPreEffectCancellation
		}
		e.TaskOutcomeSettled = func(context.Context, string, PackageOutcome) error { return unavailable }
		compiled, err := e.CompileTaskGraph(p)
		require.NoError(t, err)

		results, err := e.RunCompiled(t.Context(), p, compiled)

		require.Equal(t, StatusCancelled, results["a"].Status)
		require.Empty(t, runner.events)
		require.ErrorIs(t, err, unavailable)
	})
}
