// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"

	"github.com/yohimik/dispat/services/dispat/internal/clocktest"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

// clockHooksStart is long past, so a duration or a deadline read on the wall
// clock instead of the run's clock is decades off.
var clockHooksStart = time.Date(2000, time.January, 1, 0, 0, 0, 0, time.UTC)

// errClockGateReleased is what a held call answers when its test ended before
// its context did, which only a broken bound makes happen.
var errClockGateReleased = errors.New("the test ended before the held call's context")

// clockGate holds the first call handed to it until the call's context ends,
// and reports how it ended. It lets go of the call when the test ends, so a
// write whose bound is broken fails the test instead of outliving it.
type clockGate struct {
	mu      sync.Mutex
	claimed bool
	entered chan struct{}
	ended   chan error
	release chan struct{}
}

func newClockGate(t *testing.T) *clockGate {
	g := &clockGate{entered: make(chan struct{}, 1), ended: make(chan error, 1), release: make(chan struct{})}
	t.Cleanup(func() { close(g.release) })
	return g
}

func (g *clockGate) hold(ctx context.Context) error {
	g.mu.Lock()
	first := !g.claimed
	g.claimed = true
	g.mu.Unlock()
	if !first {
		return nil
	}
	g.entered <- struct{}{}
	select {
	case <-ctx.Done():
		g.ended <- ctx.Err()
		return ctx.Err()
	case <-g.release:
		return errClockGateReleased
	}
}

// gateReverter holds the first revert on its gate.
type gateReverter struct{ gate *clockGate }

func (r gateReverter) RevertDir(ctx context.Context, _ string) error { return r.gate.hold(ctx) }

// startClockRun runs p on e in the background, under a context the test can
// cancel, and closes the returned channel once the run returned.
func startClockRun(e *Executor, p *plan.Plan) (context.CancelFunc, <-chan map[string]*Result) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan map[string]*Result, 1)
	go func() { done <- e.Run(ctx, p) }()
	return cancel, done
}

// requireHeldForBoundOnClock checks the held call: it survives the run's
// cancellation, it is not abandoned before bound has passed on clk, it ends
// with its deadline once bound has passed on clk, and the run then returns.
func requireHeldForBoundOnClock(t *testing.T, clk *clock.Mock, gate *clockGate, bound time.Duration,
	cancelRun context.CancelFunc, done <-chan map[string]*Result) {
	t.Helper()
	select {
	case <-gate.entered:
	case <-time.After(clocktest.WaitBound):
		t.Fatal("the run never reached the bounded call")
	}
	cancelRun()
	select {
	case err := <-gate.ended:
		t.Fatalf("the bounded call ended with the run's cancellation: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	clocktest.AwaitTimers(t, clk, 1)
	clk.Advance(bound - time.Nanosecond)
	select {
	case err := <-gate.ended:
		t.Fatalf("the bounded call was abandoned before its bound on the run's clock: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	clk.Advance(time.Nanosecond)
	select {
	case err := <-gate.ended:
		require.ErrorIs(t, err, context.DeadlineExceeded)
	case <-time.After(clocktest.WaitBound):
		t.Fatal("the bounded call outlived its bound on the run's clock")
	}
	select {
	case <-done:
	case <-time.After(clocktest.WaitBound):
		t.Fatal("the run never returned after the bounded call ended")
	}
}

// withFirstOnlyAuthority gives e the callbacks a run with first-only tasks and
// local authority needs, each answering at once.
func withFirstOnlyAuthority(e *Executor) {
	e.BeginFirstOnlyTask = func(context.Context, string) (func(context.Context, bool, PackageOutcome) error, error) {
		return func(context.Context, bool, PackageOutcome) error { return nil }, nil
	}
	e.BeginLocalAuthorityTask = func(context.Context, string) error { return nil }
	e.BlockFirstOnlyTask = func(context.Context, string, string, PackageOutcome) error { return nil }
	e.BlockLocalAuthorityTask = func(context.Context, string, string, PackageOutcome) error { return nil }
	e.LocalAuthoritySettled = func(context.Context, string, *plan.Release, bool, PackageOutcome) error { return nil }
}

// publishOverlapRunner makes the publish commands of first and second overlap: the
// first ends only once the second started, and the second only once the first
// ended.
type publishOverlapRunner struct {
	first, second             string
	secondStarted, firstEnded chan struct{}
}

func newPublishOverlapRunner(first, second string) *publishOverlapRunner {
	return &publishOverlapRunner{first: first, second: second,
		secondStarted: make(chan struct{}), firstEnded: make(chan struct{})}
}

func (r *publishOverlapRunner) Run(_ context.Context, dir, command string, _ []string, _, _ io.Writer) error {
	if command != laneProbePublishCommand {
		return nil
	}
	switch dir {
	case r.first:
		select {
		case <-r.secondStarted:
		case <-time.After(clocktest.WaitBound):
		}
		close(r.firstEnded)
	case r.second:
		close(r.secondStarted)
		select {
		case <-r.firstEnded:
		case <-time.After(clocktest.WaitBound):
		}
	}
	return nil
}

// TestRunBoundsItsSettlementHooksOnItsClock: every settlement callback of a
// task, and the revalidation after an overlapped publication, runs on a
// context detached from the run's cancellation and bounded on the run's clock:
// not abandoned before its bound, and ended once it passed.
func TestRunBoundsItsSettlementHooksOnItsClock(t *testing.T) {
	buildTask := taskGraphID(task{pkg: "a", kind: taskBuild})
	publishTask := taskGraphID(task{pkg: "a", kind: taskPublish})
	for _, tc := range []struct {
		name      string
		bound     time.Duration
		plan      func() *plan.Plan
		configure func(*Executor, *clockGate)
	}{
		{
			name: "the first-only task's finish",
			plan: func() *plan.Plan { return mkPlan(planSpec{Names: []string{"a"}}) },
			configure: func(e *Executor, gate *clockGate) {
				withFirstOnlyAuthority(e)
				e.BeginFirstOnlyTask = func(context.Context, string) (func(context.Context, bool, PackageOutcome) error, error) {
					return func(ctx context.Context, _ bool, _ PackageOutcome) error { return gate.hold(ctx) }, nil
				}
			},
		},
		{
			name: "the local authority settlement",
			plan: func() *plan.Plan { return mkPlan(planSpec{Names: []string{"a"}}) },
			configure: func(e *Executor, gate *clockGate) {
				withFirstOnlyAuthority(e)
				e.LocalAuthoritySettled = func(ctx context.Context, taskID string, _ *plan.Release, _ bool, _ PackageOutcome) error {
					if taskID != publishTask {
						return nil
					}
					return gate.hold(ctx)
				}
			},
		},
		{
			name: "the delegated no-claim proof",
			plan: func() *plan.Plan { return mkPlan(planSpec{Names: []string{"a"}}) },
			configure: func(e *Executor, gate *clockGate) {
				e.Remote = &fakeRemote{failBuild: "a", failPart: PartInputs}
				e.ProveDelegatedNoClaim = func(ctx context.Context, taskID string) (string, bool, error) {
					if taskID != buildTask {
						return "", false, nil
					}
					return "", false, gate.hold(ctx)
				}
				e.BlockDelegatedFailure = func(context.Context, string, DelegatedFailureEvidence, PackageOutcome) error { return nil }
				e.TaskOutcomeSettled = func(context.Context, string, PackageOutcome) error { return nil }
			},
		},
		{
			name: "the delegated no-claim settlement",
			plan: func() *plan.Plan { return mkPlan(planSpec{Names: []string{"a"}}) },
			configure: func(e *Executor, gate *clockGate) {
				e.Remote = &fakeRemote{noClaimBuild: "a"}
				e.BlockDelegatedFailure = func(ctx context.Context, taskID string, _ DelegatedFailureEvidence, _ PackageOutcome) error {
					if taskID != buildTask {
						return nil
					}
					return gate.hold(ctx)
				}
				e.TaskOutcomeSettled = func(context.Context, string, PackageOutcome) error { return nil }
			},
		},
		{
			name: "the task outcome",
			plan: func() *plan.Plan { return mkPlan(planSpec{Names: []string{"a"}}) },
			configure: func(e *Executor, gate *clockGate) {
				e.TaskOutcomeSettled = func(ctx context.Context, _ string, _ PackageOutcome) error { return gate.hold(ctx) }
			},
		},
		{
			name: "the local task lease's finish",
			plan: func() *plan.Plan { return mkPlan(planSpec{Names: []string{"a"}}) },
			configure: func(e *Executor, gate *clockGate) {
				e.LocalTaskLifecycle = func(context.Context, string) (func(context.Context, string) error, error) {
					return func(ctx context.Context, _ string) error { return gate.hold(ctx) }, nil
				}
			},
		},
		{
			name: "the outcome hook lease's finish",
			plan: func() *plan.Plan {
				p := mkPlan(planSpec{Names: []string{"a"}})
				p.Releases["a"].Pkg.Space.OnFailScript = []string{"on-fail"}
				return p
			},
			configure: func(e *Executor, gate *clockGate) {
				e.Runner = &fakeRunner{fail: map[string]bool{"build a": true}}
				e.LocalOutcomeHookLifecycle = func(context.Context, string, string) (func(context.Context, string) error, error) {
					return func(ctx context.Context, _ string) error { return gate.hold(ctx) }, nil
				}
			},
		},
		{
			name: "the revalidation after an overlapped publication",
			plan: func() *plan.Plan { return lanePlan("a", "b") },
			configure: func(e *Executor, gate *clockGate) {
				e.BuildConcurrency, e.PublishConcurrency = 4, 2
				e.Runner = newPublishOverlapRunner("a", "b")
				e.PublishGroup = ownerLaneSingleHistoryGroup
				e.PublishLanes = NewOwnerLanes()
				e.AfterPublicationCommand = func(ctx context.Context, _ *plan.Release, _ []string) error {
					return gate.hold(ctx)
				}
			},
		},
		{
			name:  "the revert of a panicked package",
			bound: panicRevertTimeout,
			plan: func() *plan.Plan {
				p := mkPlan(planSpec{Names: []string{"a"}})
				p.Releases["a"].Pkg.Space.RevertOnFail = true
				return p
			},
			configure: func(e *Executor, gate *clockGate) {
				e.Runner = &panickingRunner{panicOn: "build a"}
				e.Reverter = gateReverter{gate: gate}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bound := tc.bound
			if bound == 0 {
				bound = RecordTimeout
			}
			clk := clock.NewMock(clock.MockOptions{Start: clockHooksStart})
			gate := newClockGate(t)
			e := NewExecutor(clk, Executor{BuildConcurrency: 1, PublishConcurrency: 1, Runner: &fakeRunner{},
				Tagger: &fakeTagger{}, Log: zerolog.Nop()})
			tc.configure(e, gate)
			cancel, done := startClockRun(e, tc.plan())
			defer cancel()
			requireHeldForBoundOnClock(t, clk, gate, bound, cancel, done)
		})
	}
}

// clockPanickingRunner moves the run's clock by step during the command it
// panics on, or fails with, and runs every other command at once.
type clockPanickingRunner struct {
	fakeRunner
	clk     *clock.Mock
	step    time.Duration
	on      string
	isPanic bool
}

func (r *clockPanickingRunner) Run(ctx context.Context, dir, command string, env []string, stdout, stderr io.Writer) error {
	if command+" "+dir == r.on {
		r.clk.Advance(r.step)
		if r.isPanic {
			panic("stage bug")
		}
		return errors.New("boom")
	}
	return r.fakeRunner.Run(ctx, dir, command, env, stdout, stderr)
}

// TestFailedPackageDurationRunsOnItsClock: a package that fails, or whose
// task panics, carries the time its run's clock moved from its first admitted
// stage to its settlement, exactly.
func TestFailedPackageDurationRunsOnItsClock(t *testing.T) {
	const step = 7*time.Minute + 3*time.Second
	for name, isPanic := range map[string]bool{"a failed stage": false, "a panicked stage": true} {
		t.Run(name, func(t *testing.T) {
			clk := clock.NewMock(clock.MockOptions{Start: clockHooksStart})
			runner := &clockPanickingRunner{clk: clk, step: step, on: "build a", isPanic: isPanic}
			e := NewExecutor(clk, Executor{BuildConcurrency: 1, PublishConcurrency: 1, Runner: runner,
				Tagger: &fakeTagger{}, Log: zerolog.Nop()})
			_, done := startClockRun(e, mkPlan(planSpec{Names: []string{"a"}}))
			var results map[string]*Result
			select {
			case results = <-done:
			case <-time.After(clocktest.WaitBound):
				t.Fatal("the run never returned")
			}
			require.Equal(t, StatusFailed, results["a"].Status)
			assert.Equal(t, "build", results["a"].FailedStage)
			if isPanic {
				assert.ErrorContains(t, results["a"].Err, "internal error: stage bug")
			}
			assert.Equal(t, step, results["a"].Duration)
		})
	}
}
