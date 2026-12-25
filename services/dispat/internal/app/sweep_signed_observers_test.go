package app

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

const signedObserverSweepBound = 5 * time.Second

// peerSlotWork models a distributed sweep whose peers claim from the signed
// graph in their own order. Two peer slots are already held by finished
// tasks of the packages listed in held; a held slot is freed only when that
// package's observer runs, which is where the first node signs its terminal.
// Every other package's task needs a free slot before it can finish.
type peerSlotWork struct {
	held  map[string]bool
	slots chan struct{}
	mu    sync.Mutex
	order []string
}

func newPeerSlotWork(held ...string) *peerSlotWork {
	w := &peerSlotWork{held: map[string]bool{}, slots: make(chan struct{}, len(held))}
	for _, pkg := range held {
		w.held[pkg] = true
	}
	return w
}

func (w *peerSlotWork) stage() string { return "run:build" }

func (w *peerSlotWork) resolve(_ context.Context, rel *plan.Release) (task, error) {
	pkg := rel.Pkg.Name
	return func(ctx context.Context) error {
		if w.held[pkg] {
			w.slots <- struct{}{}
		} else {
			select {
			case <-w.slots:
			case <-ctx.Done():
				return ctx.Err()
			}
			w.slots <- struct{}{}
		}
		w.mu.Lock()
		w.order = append(w.order, pkg)
		w.mu.Unlock()
		return nil
	}, nil
}

func signedObserverApp(t *testing.T, budget int, names []string, providers map[string][]string) (*App, *plan.Plan) {
	t.Helper()
	root := t.TempDir()
	pl := runPlan(root, names, providers)
	cfg := &config.File{Spaces: map[string]config.SpaceConfig{"libs": {Path: config.PathList{"libs"}}},
		BuildConcurrency: budget}
	return newTestApp(root, cfg, zerolog.Nop()), pl
}

// TestSweepSignedObserversSettleClaimsOutsideTheBudget is the wait cycle of
// a distributed `dispat run` with more ready packages than the root budget:
// the peers hold finished tasks of the last packages while the first
// `concurrency` packages wait for a slot. Observing every package lets the
// held results settle and the run drain.
func TestSweepSignedObserversSettleClaimsOutsideTheBudget(t *testing.T) {
	names := []string{"p1", "p2", "p3", "p4", "p5"}
	a, pl := signedObserverApp(t, 3, names, nil)
	w := newPeerSlotWork("p4", "p5")
	ctx, cancel := context.WithTimeout(context.Background(), signedObserverSweepBound)
	defer cancel()

	rep, err := a.runSweep(ctx, pl, names, w, sweepOptions{SignedObservers: true})

	require.NoError(t, err)
	assert.Equal(t, sweepReport{Ran: 5, Resolved: 5}, rep)
}

// TestSweepBudgetedWindowCannotSettleClaimsOutsideIt pins why the signed
// observers exist: the same work under the budgeted window never drains.
func TestSweepBudgetedWindowCannotSettleClaimsOutsideIt(t *testing.T) {
	names := []string{"p1", "p2", "p3", "p4", "p5"}
	a, pl := signedObserverApp(t, 3, names, nil)
	w := newPeerSlotWork("p4", "p5")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	_, err := a.runSweep(ctx, pl, names, w, sweepOptions{})

	assert.ErrorIs(t, err, context.DeadlineExceeded)
}

// TestSweepSignedObserversKeepProvidersFirst: observing every package does
// not make a consumer ready before its provider settled, and a package
// heavier than the whole budget is still observed beside the others.
func TestSweepSignedObserversKeepProvidersFirst(t *testing.T) {
	names := []string{"a", "b", "c", "d"}
	a, pl := signedObserverApp(t, 1, names, map[string][]string{"b": {"a"}, "c": {"b"}})
	pl.Releases["d"].Pkg.BuildWeight = 4
	w := &fakeWork{block: make(chan struct{})}
	done := make(chan sweepReport, 1)
	go func() {
		rep, err := a.runSweep(context.Background(), pl, names, w, sweepOptions{SignedObservers: true})
		assert.NoError(t, err)
		done <- rep
	}()

	assert.Eventually(t, func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		return len(w.started) == 2
	}, signedObserverSweepBound, time.Millisecond, "a and the heavy d are observed together under a budget of one")
	w.mu.Lock()
	assert.ElementsMatch(t, []string{"a", "d"}, w.started, "b waits for its provider, not for the budget")
	w.mu.Unlock()
	close(w.block)
	assert.Equal(t, sweepReport{Ran: 4, Resolved: 4}, <-done)
	assert.Equal(t, []string{"a", "b", "c"}, filterOrder(w.order(), "a", "b", "c"))
}

func filterOrder(order []string, keep ...string) []string {
	wanted := map[string]bool{}
	for _, name := range keep {
		wanted[name] = true
	}
	var kept []string
	for _, name := range order {
		if wanted[name] {
			kept = append(kept, name)
		}
	}
	return kept
}

// TestChoreographedSweepObservesEveryPackage: a sweep over a signed task graph
// is drained with signed observers, and only such a sweep is.
func TestChoreographedSweepObservesEveryPackage(t *testing.T) {
	signed := &execution.Coordinator{GraphRootOID: strings.Repeat("a", 40)}
	broker := &execution.FirstNodeBroker{}

	policy := newSweepPolicy(OnErrorContinue, signed, broker)

	assert.True(t, policy.SignedObservers, "a choreographed sweep observes every package")
	assert.Equal(t, OnErrorContinue, policy.OnError)
	assert.False(t, newSweepPolicy(OnErrorSkip, nil, nil).SignedObservers, "a local sweep keeps the budgeted window")
	assert.False(t, newSweepPolicy(OnErrorSkip, signed, nil).SignedObservers, "no broker, no signed claims")
	assert.False(t, newSweepPolicy(OnErrorSkip, &execution.Coordinator{}, broker).SignedObservers,
		"a legacy sweep without a graph root keeps the budgeted window")
}
