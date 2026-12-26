package release

import (
	"bytes"
	"context"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

// clockWaitBound is how long a test waits for the code under test to reach
// its clock. It is far longer than any of them needs, and far shorter than the
// package timeout, so a regression fails with a message instead of hanging.
const clockWaitBound = 5 * time.Second

// awaitTimers waits until mock holds n timers, and fails the test if the code
// under test has not set them within clockWaitBound.
func awaitTimers(t testing.TB, mock *clock.Mock, n int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), clockWaitBound)
	defer cancel()
	require.NoError(t, mock.AwaitTimers(ctx, n),
		"the code under test did not set %d timers on its clock within %s", n, clockWaitBound)
}

// TestExecutorWithoutAClockRefusesToRun: an Executor that NewExecutor did not
// build has no time to read, and a run on it stops before its first task.
func TestExecutorWithoutAClockRefusesToRun(t *testing.T) {
	_, err := (&Executor{}).runWithCompiledGraph(t.Context(), nil, nil)
	require.ErrorIs(t, err, errExecutorWithoutClock)
	require.PanicsWithError(t, errExecutorWithoutClock.Error(), func() { (&Executor{}).Run(t.Context(), nil) })
}

// TestConstructorsWithoutAClockPanicAtOnce: NewExecutor, NewLock and
// NewAutoVersioner refuse a nil clock where the value is built.
func TestConstructorsWithoutAClockPanicAtOnce(t *testing.T) {
	require.PanicsWithError(t, errExecutorWithoutClock.Error(), func() { NewExecutor(nil, Executor{}) })
	require.PanicsWithError(t, errLockWithoutClock.Error(), func() { NewLock(nil, LockSettings{Remote: "origin"}) })
	require.PanicsWithError(t, errAutoVersionerWithoutClock.Error(), func() {
		NewAutoVersioner(t.Context(), nil, AutoVersionerSettings{Plan: &plan.Plan{}})
	})
}

// TestAutoVersionerWithoutAClockRefusesToReconcile: an AutoVersioner whose
// run has no clock writes no manifest and says why.
func TestAutoVersionerWithoutAClockRefusesToReconcile(t *testing.T) {
	v := &AutoVersioner{run: &run{Executor: &Executor{}, avChanged: map[string]bool{}}}
	err := v.Package(t.Context(), nil, nil)
	require.ErrorIs(t, err, errAutoVersionerWithoutClock)
	assert.False(t, v.IsChanged("sdk"), "nothing was reconciled")
}

// TestLockWithoutAClockRefusesToBeTaken: a Lock that NewLock did not build
// neither pushes nor adopts a tag, so it never comes to be held.
func TestLockWithoutAClockRefusesToBeTaken(t *testing.T) {
	git := &fakeLockGit{remote: &lockRead{object: "object-id"}}
	lock := &Lock{LockSettings: LockSettings{Git: git, Remote: "origin", Log: zerolog.New(&bytes.Buffer{})}}
	require.ErrorIs(t, lock.Acquire(t.Context()), errLockWithoutClock)
	prepared := PreparedLockIdentity{Run: "run-1", Remote: "origin",
		LocalTag: gitx.LockAttemptTagPrefix + "attempt", Object: "object-id"}
	lock.Run = prepared.Run
	require.ErrorIs(t, lock.AdoptPrepared(t.Context(), prepared), errLockWithoutClock)
	assert.Empty(t, git.calls, "a lock without a clock asks git nothing")
}

// TestLockTagIsDatedByItsClock: the tag message carries the lock's clock's
// instant, to the nanosecond.
func TestLockTagIsDatedByItsClock(t *testing.T) {
	now := time.Date(2026, time.March, 1, 12, 0, 0, 123456789, time.UTC)
	git := &fakeLockGit{}
	lock := NewLock(clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: now}}),
		LockSettings{Git: git, Remote: "origin", Log: zerolog.New(&bytes.Buffer{})})
	require.NoError(t, lock.Acquire(t.Context()))
	require.Len(t, git.messages, 1)
	assert.Contains(t, git.messages[0], "\nat 2026-03-01T12:00:00.123456789Z\n")
}

// TestRunStampsEventsAndDurationsOnItsClock: every event of a run carries an
// instant its clock read, and a package's duration runs on that clock from
// its first admitted stage to its settlement. The runner moves the clock a
// minute per command, so both are exact.
func TestRunStampsEventsAndDurationsOnItsClock(t *testing.T) {
	start := time.Date(2026, time.December, 25, 12, 0, 0, 0, time.UTC)
	clk := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: start}})
	obs := &fakeObserver{}
	runner := &fakeRunner{}
	runner.recorded = func(dir, command string) { clk.Advance(time.Minute) }
	p := mkPlan(planSpec{Names: []string{"a"}})
	e := NewExecutor(clk, Executor{BuildConcurrency: 1, PublishConcurrency: 1, Runner: runner,
		Tagger: &fakeTagger{}, Observer: obs, Log: zerolog.Nop()})
	res := e.Run(context.Background(), p)
	require.Equal(t, StatusPublished, res["a"].Status, "%v", res["a"].Err)
	assert.Equal(t, time.Duration(len(runner.events))*time.Minute, res["a"].Duration)
	obs.mu.Lock()
	defer obs.mu.Unlock()
	require.NotEmpty(t, obs.events)
	for _, ev := range obs.events {
		assert.False(t, ev.Time.Before(start), "event %s is stamped before the run began: %s", ev.Name, ev.Time)
		assert.Zero(t, ev.Time.Sub(start)%time.Minute, "event %s is stamped off its clock: %s", ev.Name, ev.Time)
	}
	assert.Equal(t, start.Add(res["a"].Duration), obs.events[len(obs.events)-1].Time,
		"the last event is the package's settlement, stamped when its duration ends")
}

// blockingHooks stand for a recorder and an outcome store that never answer:
// each blocks its first call until its context ends, and reports how it ended.
type blockingHooks struct {
	mu      sync.Mutex
	entered chan struct{}
	ended   []error
	calls   int
}

func newBlockingHooks() *blockingHooks { return &blockingHooks{entered: make(chan struct{}, 1)} }

func (b *blockingHooks) block(ctx context.Context) error {
	b.mu.Lock()
	b.calls++
	first := b.calls == 1
	b.mu.Unlock()
	if !first {
		return nil
	}
	b.entered <- struct{}{}
	<-ctx.Done()
	b.mu.Lock()
	b.ended = append(b.ended, ctx.Err())
	b.mu.Unlock()
	return ctx.Err()
}

func (b *blockingHooks) Record(ctx context.Context, _ *plan.Release) error { return b.block(ctx) }

func (b *blockingHooks) outcome(ctx context.Context, _, _ string, _ PackageOutcome) error {
	return b.block(ctx)
}

func (b *blockingHooks) taskOutcome(ctx context.Context, _ string, _ PackageOutcome) error {
	return b.block(ctx)
}

// TestRunBoundsItsDetachedWritesOnItsClock: a release record and a package
// outcome are written on contexts detached from the run's own, and each is
// bounded by RecordTimeout on the run's clock, not before and not later.
func TestRunBoundsItsDetachedWritesOnItsClock(t *testing.T) {
	for name, configure := range map[string]func(*Executor, *blockingHooks){
		"the release record":  func(e *Executor, hooks *blockingHooks) { e.Recorders = []ReleaseRecorderx{hooks} },
		"the package outcome": func(e *Executor, hooks *blockingHooks) { e.PackageOutcomeSettled = hooks.outcome },
		"the task outcome":    func(e *Executor, hooks *blockingHooks) { e.TaskOutcomeSettled = hooks.taskOutcome },
	} {
		t.Run(name, func(t *testing.T) {
			clk := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Date(2026, time.December, 25, 0, 0, 0, 0, time.UTC)}})
			hooks := newBlockingHooks()
			settings := Executor{BuildConcurrency: 1, PublishConcurrency: 1, Runner: &fakeRunner{},
				Tagger: &fakeTagger{}, Log: zerolog.Nop()}
			configure(&settings, hooks)
			e := NewExecutor(clk, settings)
			done := make(chan struct{})
			go func() {
				e.Run(context.Background(), mkPlan(planSpec{Names: []string{"a"}}))
				close(done)
			}()
			select {
			case <-hooks.entered:
			case <-time.After(clockWaitBound):
				t.Fatal("the run never reached the write")
			}
			awaitTimers(t, clk, 1)
			clk.Advance(RecordTimeout - time.Nanosecond)
			select {
			case <-done:
				t.Fatal("the write was abandoned before RecordTimeout on the run's clock")
			case <-time.After(100 * time.Millisecond):
			}
			clk.Advance(time.Nanosecond)
			select {
			case <-done:
			case <-time.After(clockWaitBound):
				t.Fatal("the write outlived RecordTimeout on the run's clock")
			}
			hooks.mu.Lock()
			defer hooks.mu.Unlock()
			assert.Equal(t, []error{context.DeadlineExceeded}, hooks.ended)
		})
	}
}

// TestLockBoundsItsDetachedCallsOnItsClock: a lock's remote call gets the
// caller's deadline when it is the sooner one, and its own maximum otherwise,
// both on the lock's clock. The clock reads a year long past, so a deadline
// read on the wall clock instead would show at once.
func TestLockBoundsItsDetachedCallsOnItsClock(t *testing.T) {
	const maximum = time.Minute
	clk := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Date(2000, time.January, 1, 0, 0, 0, 0, time.UTC)}})
	lock := NewLock(clk, LockSettings{Git: &fakeLockGit{}, Remote: "origin", Log: zerolog.Nop()})

	ctx, cancel := lock.detachedDeadline(context.Background(), maximum)
	defer cancel()
	deadline, ok := ctx.Deadline()
	require.True(t, ok)
	assert.Equal(t, clk.Now().Add(maximum), deadline, "without a caller deadline the maximum applies")

	later, cancelLater := clk.WithTimeout(context.Background(), time.Hour)
	defer cancelLater()
	ctx, cancel = lock.detachedDeadline(later, maximum)
	defer cancel()
	deadline, _ = ctx.Deadline()
	assert.Equal(t, clk.Now().Add(maximum), deadline, "a later caller deadline gives way to the maximum")

	sooner, cancelSooner := clk.WithTimeout(context.Background(), maximum/2)
	defer cancelSooner()
	ctx, cancel = lock.detachedDeadline(sooner, maximum)
	defer cancel()
	deadline, _ = ctx.Deadline()
	assert.Equal(t, clk.Now().Add(maximum/2), deadline, "a sooner caller deadline is kept")
	require.NoError(t, ctx.Err(), "the kept deadline has not passed on the lock's clock")
	clk.Advance(maximum / 2)
	require.ErrorIs(t, ctx.Err(), context.DeadlineExceeded)
}

// silentRemote is a remote that takes every read of the lock tag and never
// answers it, until the read's context ends.
type silentRemote struct {
	fakeLockGit
	reads chan struct{}
}

func (s *silentRemote) RemoteTagObject(ctx context.Context, _, _ string) (string, error) {
	s.reads <- struct{}{}
	<-ctx.Done()
	return "", ctx.Err()
}

// TestLockVerificationPacesItsReadsOnItsClock: each read of the remote lock
// is bounded by the read timeout, and the next read waits out its pause, both
// on the lock's clock.
func TestLockVerificationPacesItsReadsOnItsClock(t *testing.T) {
	clk := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Date(2026, time.December, 25, 0, 0, 0, 0, time.UTC)}})
	remote := &silentRemote{reads: make(chan struct{}, lockVerifyReads)}
	lock := NewLock(clk, LockSettings{Git: remote, Remote: "origin", Log: zerolog.Nop()})
	ctx, cancel := context.WithCancel(context.Background())
	answered := make(chan error, 1)
	go func() {
		_, err := lock.readRemoteObject(ctx)
		answered <- err
	}()
	awaitRead := func(what string) {
		t.Helper()
		select {
		case <-remote.reads:
		case <-time.After(clockWaitBound):
			t.Fatal(what)
		}
	}
	noRead := func(what string) {
		t.Helper()
		select {
		case <-remote.reads:
			t.Fatal(what)
		case <-time.After(100 * time.Millisecond):
		}
	}
	awaitRead("the first read never started")
	awaitTimers(t, clk, 1)
	clk.Advance(lockVerifyReadTimeout - time.Nanosecond)
	require.Equal(t, 1, clk.TimerCount(), "the first read ended before its timeout")
	clk.Advance(time.Nanosecond)
	// The read's deadline is gone and the pause before the second read waits.
	awaitTimers(t, clk, 1)
	clk.Advance(lockVerifyPauses[0] - time.Nanosecond)
	noRead("the second read came before its pause was over")
	clk.Advance(time.Nanosecond)
	awaitRead("the second read never came after its pause")
	cancel()
	select {
	case err := <-answered:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(clockWaitBound):
		t.Fatal("the verification did not stop with its caller")
	}
}
