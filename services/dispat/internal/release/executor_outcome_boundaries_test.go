// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func TestDelegatedFailureHookUsesItsOwnOutcomeReservation(t *testing.T) {
	denied := errors.New("no first-node outcome lease")
	for _, tc := range []struct {
		name            string
		reserve         string
		failOutputSetup bool
		warnOnlyFailure bool
		wantErr         string
		wantFinish      string
	}{
		{name: "missing settlement", reserve: "nil", wantErr: "local outcome hook returned no settlement"},
		{name: "denied", reserve: "error", wantErr: denied.Error()},
		{name: "panicked", reserve: "panic", wantErr: "local outcome capacity acquisition panicked: lease store interrupted"},
		{name: "output setup failure", failOutputSetup: true, wantFinish: "failed"},
		{name: "hook command warns and continues", warnOnlyFailure: true, wantFinish: "succeeded"},
		{name: "hook success", wantFinish: "succeeded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := mkPlan(planSpec{Names: []string{"a"}})
			p.Releases["a"].Pkg.Space.OnFailScript = []string{"on-fail", "finish-hook"}
			runner := &fakeRunner{fail: map[string]bool{"on-fail a": tc.warnOnlyFailure}}
			if tc.failOutputSetup {
				absent := filepath.Join(t.TempDir(), "missing")
				for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
					t.Setenv(name, absent)
				}
			}
			tagger := &fakeTagger{}
			e := newExecutor(execSpec{Runner: runner, Tagger: tagger, Build: 1, Publish: 1})
			e.Remote = &fakeRemote{failBuild: "a", failPart: PartCommands}
			var logs bytes.Buffer
			e.Log = zerolog.New(zerolog.SyncWriter(&logs))
			var reserved, finished int
			var status string
			e.LocalOutcomeHookLifecycle = func(_ context.Context, pkg, hook string) (func(context.Context, string) error, error) {
				reserved++
				if pkg != "a" || hook != "onFail" {
					t.Errorf("unexpected outcome reservation (%q, %q)", pkg, hook)
				}
				switch tc.reserve {
				case "nil":
					return nil, nil
				case "error":
					return nil, denied
				case "panic":
					panic("lease store interrupted")
				}
				return func(_ context.Context, state string) error {
					finished++
					status = state
					return nil
				}, nil
			}
			compiled, err := e.CompileTaskGraph(p)
			require.NoError(t, err)

			results, err := e.RunCompiled(t.Context(), p, compiled)
			require.Equal(t, StatusFailed, results["a"].Status)
			require.Equal(t, "build", results["a"].FailedStage)
			require.Empty(t, tagger.tags)
			require.Zero(t, runner.countPrefix("publish"))
			require.Equal(t, 1, reserved)
			if tc.wantErr != "" {
				require.ErrorContains(t, err, "reserving package a outcome capacity")
				require.ErrorContains(t, err, tc.wantErr)
				require.Zero(t, runner.countPrefix("on-fail"))
				require.Zero(t, finished)
			} else {
				require.NoError(t, err)
				if tc.failOutputSetup {
					require.Empty(t, runner.events)
				} else {
					require.Equal(t, []string{"on-fail a", "finish-hook a"}, runner.events)
				}
				require.Equal(t, 1, finished)
				require.Equal(t, tc.wantFinish, status)
				if tc.warnOnlyFailure {
					require.Contains(t, logs.String(), "onFail script failed (not fatal)")
				} else {
					require.NotContains(t, logs.String(), "onFail script failed (not fatal)")
				}
			}
		})
	}
}

func TestTaskAndPackageFinalityPersistenceContainPanics(t *testing.T) {
	for _, tc := range []struct {
		name    string
		install func(*Executor)
		want    string
	}{
		{
			name: "accepted task",
			install: func(e *Executor) {
				e.TaskOutcomeSettled = func(context.Context, string, PackageOutcome) error {
					panic("task journal unavailable")
				}
			},
			want: "task outcome persistence panicked: task journal unavailable",
		},
		{
			name: "first-only task",
			install: func(e *Executor) {
				e.BlockFirstOnlyTask = authorityBoundaryBlock
				e.BeginFirstOnlyTask = func(context.Context, string) (func(context.Context, bool, PackageOutcome) error, error) {
					return func(context.Context, bool, PackageOutcome) error {
						panic("ticket journal unavailable")
					}, nil
				}
			},
			want: "first-only task persistence panicked: ticket journal unavailable",
		},
		{
			name: "package failure",
			install: func(e *Executor) {
				e.PackageOutcomeSettled = func(context.Context, string, string, PackageOutcome) error {
					panic("package journal unavailable")
				}
			},
			want: "package outcome persistence panicked: package journal unavailable",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := mkPlan(planSpec{Names: []string{"a"}})
			runner, tagger := &fakeRunner{fail: map[string]bool{"build a": true}}, &fakeTagger{}
			e := newExecutor(execSpec{Runner: runner, Tagger: tagger, Build: 1, Publish: 1})
			tc.install(e)
			compiled, err := e.CompileTaskGraph(p)
			require.NoError(t, err)

			_, err = e.RunCompiled(t.Context(), p, compiled)
			require.ErrorContains(t, err, tc.want)
			require.Zero(t, runner.countPrefix("publish"))
			require.Empty(t, tagger.tags)
		})
	}
}
