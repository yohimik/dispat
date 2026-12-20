//go:build !tinygo

package mining

import (
	"context"
	"sync"
	"time"
)

// defaultJuryReexecutions is how many juror re-executions run at once unless miner.juryReexecutions says otherwise.
const defaultJuryReexecutions = 1

// reexecutionKey names one round's re-execution of one case.
type reexecutionKey struct {
	job   [32]byte
	round uint8
}

// reexecution is one juror re-execution: running until done, then its digest or its error.
type reexecution struct {
	timeout time.Duration
	done    bool
	digest  [32]byte
	err     error
	cancel  context.CancelFunc
}

// reexecutions runs a juror's re-executions beside its duty loop, at most a fixed number at a time, so seeds,
// seat claims, reveals and appeals never wait for a run that can take as long as the job's timeout.
type reexecutions struct {
	mu    sync.Mutex
	slots chan struct{}
	runs  map[reexecutionKey]*reexecution
	group sync.WaitGroup
}

func newReexecutions(capacity int) *reexecutions {
	if capacity <= 0 {
		capacity = defaultJuryReexecutions
	}
	return &reexecutions{slots: make(chan struct{}, capacity), runs: map[reexecutionKey]*reexecution{}}
}

// start queues a re-execution of the case's round unless one is queued, running or done, and cancels it at the
// deadline. compute runs once a slot is free.
func (w *reexecutions) start(ctx context.Context, key reexecutionKey, deadline time.Time, timeout time.Duration, compute func(context.Context) ([32]byte, error)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.runs[key] != nil {
		return
	}
	ctx, cancel := context.WithDeadline(ctx, deadline)
	run := &reexecution{timeout: timeout, cancel: cancel}
	w.runs[key] = run
	w.group.Go(func() {
		defer cancel()
		digest, err := w.compute(ctx, compute)
		w.mu.Lock()
		defer w.mu.Unlock()
		run.done, run.digest, run.err = true, digest, err
	})
}

func (w *reexecutions) compute(ctx context.Context, compute func(context.Context) ([32]byte, error)) ([32]byte, error) {
	select {
	case w.slots <- struct{}{}:
	case <-ctx.Done():
		return [32]byte{}, ctx.Err()
	}
	defer func() { <-w.slots }()
	return compute(ctx)
}

// result reports a re-execution's outcome: whether one exists, whether it is done, and its digest or error.
func (w *reexecutions) result(key reexecutionKey) (exists, done bool, digest [32]byte, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	run := w.runs[key]
	if run == nil {
		return false, false, [32]byte{}, nil
	}
	return true, run.done, run.digest, run.err
}

// forget cancels and drops the re-executions of a case, so a failed run can start again or a finished case
// holds nothing.
func (w *reexecutions) forget(job [32]byte) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for key, run := range w.runs {
		if key.job == job {
			run.cancel()
			delete(w.runs, key)
		}
	}
}

// backlog is the work queued or running, measured by the timeouts of the runs not done, spread over the slots:
// how long a new re-execution may wait for a slot at worst.
func (w *reexecutions) backlog() time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()
	var total time.Duration
	for _, run := range w.runs {
		if !run.done {
			total += run.timeout
		}
	}
	return total / time.Duration(cap(w.slots))
}

// stop cancels every re-execution and waits for them: the duty's cases are journaled, so a restart runs again
// what was cut short.
func (w *reexecutions) stop() {
	w.mu.Lock()
	for _, run := range w.runs {
		run.cancel()
	}
	w.mu.Unlock()
	w.group.Wait()
}
