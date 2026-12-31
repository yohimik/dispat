// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChoreographyFinalityLogNamesCause(t *testing.T) {
	unavailable := errors.New("finality store unavailable")
	recordOutcome := func(context.Context, string, PackageOutcome) error { return nil }
	proveNoClaim := func(tc *taskCtx, res *Result, proven bool, proofErr error) {
		res.Status = StatusFailed
		tc.firstOnlyFailed = true
		tc.Remote = &fakeRemote{}
		tc.TaskOutcomeSettled = recordOutcome
		tc.ProveDelegatedNoClaim = func(context.Context, string) (string, bool, error) {
			return "", proven, proofErr
		}
	}
	for _, scenario := range []struct {
		name    string
		setup   func(*taskCtx, *Result)
		message string
	}{
		{
			name: "proof read",
			setup: func(tc *taskCtx, res *Result) {
				proveNoClaim(tc, res, false, unavailable)
			},
			message: "delegated task no-claim proof could not be read",
		},
		{
			name: "missing blocker",
			setup: func(tc *taskCtx, res *Result) {
				proveNoClaim(tc, res, true, nil)
			},
			message: "delegated task no-claim proof has no blocker",
		},
		{
			name: "delegated causal sibling",
			setup: func(tc *taskCtx, res *Result) {
				res.Status = StatusFailed
				tc.recordSettlement(task{"a", taskTest, ""})
				tc.noClaim = &NoClaimFinality{Blocker: "a"}
			},
			message: "delegated task finality has no settled causal sibling",
		},
		{
			name: "missing recorder",
			setup: func(tc *taskCtx, res *Result) {
				tc.recordSignedPreEffectCancellation(res)
			},
			message: "delegated task finality has no recorder",
		},
		{
			name: "persistence failure",
			setup: func(tc *taskCtx, res *Result) {
				tc.recordSignedPreEffectCancellation(res)
				tc.TaskOutcomeSettled = func(context.Context, string, PackageOutcome) error { return unavailable }
			},
			message: "task finality could not be persisted",
		},
		{
			name: "accepted causal sibling",
			setup: func(tc *taskCtx, res *Result) {
				res.Status = StatusFailed
				tc.recordSettlement(task{"a", taskTest, ""})
				tc.PackageOutcomeSettled = func(context.Context, string, string, PackageOutcome) error {
					tc.TaskOutcomeSettled = recordOutcome
					return nil
				}
			},
			message: "accepted task finality has no settled causal sibling",
		},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			plan := mkPlan(planSpec{Names: []string{"a"}})
			run := newRunFor(plan, map[string]bool{"a": true}, &fakeRunner{})
			var logs bytes.Buffer
			run.runLog = captureLog(&logs)
			ctx, stop := context.WithCancelCause(t.Context())
			defer stop(nil)
			run.stop = stop
			build := task{"a", taskBuild, ""}
			run.enter(build.pkg)
			tc := &taskCtx{run: run, t: build, rel: plan.Releases[build.pkg],
				stage: run.plans[build.pkg].stage(build), log: run.runLog}
			result := run.results[build.pkg]
			scenario.setup(tc, result)

			tc.finishTask(ctx, result)

			cause := context.Cause(ctx)
			require.Error(t, cause)
			require.Same(t, cause, run.outcomeErr)
			var errorLines []map[string]any
			for _, line := range logLines(t, &logs) {
				if line["level"] == "error" {
					errorLines = append(errorLines, line)
				}
			}
			require.Len(t, errorLines, 1, logs.String())
			require.Equal(t, scenario.message, errorLines[0]["message"])
			require.Equal(t, taskGraphID(build), errorLines[0]["task"])
			require.Equal(t, cause.Error(), errorLines[0]["error"])
		})
	}
}
