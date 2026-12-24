// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// recordedPlansAhead records what a worker asks of its planner.
type recordedPlansAhead struct {
	started   []InterpretedRunOptions
	discarded []string
	stopped   int
}

func (r *recordedPlansAhead) Start(_ context.Context, options InterpretedRunOptions) {
	r.started = append(r.started, options)
}
func (r *recordedPlansAhead) Discard(run string) { r.discarded = append(r.discarded, run) }
func (r *recordedPlansAhead) Stop()              { r.stopped++ }

func newPlansAheadWorker(t *testing.T) (*Worker, *recordedPlansAhead) {
	t.Helper()
	store := &gitx.LocalGitx{Dir: t.TempDir(), Log: zerolog.Nop()}
	recorded := &recordedPlansAhead{}
	return &Worker{Node: "build-a", StateDir: t.TempDir(), Log: zerolog.Nop(),
		Mailbox: NewGitMailbox("endpoint", store, nil, zerolog.Nop()),
		PrepareInterpretedRun: func(context.Context, InterpretedRunOptions) (*InterpretedRun, error) {
			return nil, nil
		},
		InterpretedPlansAhead: recorded}, recorded
}

func bootstrapInMode(mode DistributionMode) RunBootstrap {
	return RunBootstrap{ChoreographyRunBinding: ChoreographyRunBinding{Run: "run-1"},
		Protocol: ChoreographyBootstrapProtocol(mode), Mode: string(mode),
		AlgorithmVersion: ChoreographyGraphAlgorithmVersion}
}

// TestAnsweringAnInterpretedProbeStartsThePlanAhead: a node that answered
// an interpreted run's probe would sit idle until the notice and then derive
// the plan; it starts the derivation from the verified bootstrap instead,
// into the store and checkout folder its join uses.
func TestAnsweringAnInterpretedProbeStartsThePlanAhead(t *testing.T) {
	worker, recorded := newPlansAheadWorker(t)
	bootstrap := bootstrapInMode(DistributionInterpretation)
	worker.recordAnsweredProbe(t.Context(), Assignment{Header: Header{Run: bootstrap.Run}, BootstrapOID: "bootstrap"},
		&bootstrap, time.Now())
	require.Contains(t, worker.probedRuns, bootstrap.Run, "the node waits for the run's notice")

	require.Len(t, recorded.started, 1)
	started := recorded.started[0]
	require.Equal(t, "bootstrap", started.BootstrapOID)
	require.Equal(t, worker.Mailbox.(*GitMailbox).ObjectStoreDir(), started.ObjectStoreDir)
	checkoutDir, err := worker.resolveInterpretationCheckoutDir()
	require.NoError(t, err)
	require.Equal(t, checkoutDir, started.CheckoutDir)
	require.Empty(t, started.Carrier.SemanticGraphDigest, "nothing of the carrier is known yet")
}

// TestOnlyAnInterpretedProbeStartsThePlanAhead: a compiled run has no plan
// for a peer to derive, and a node without a planner derives nothing.
func TestOnlyAnInterpretedProbeStartsThePlanAhead(t *testing.T) {
	worker, recorded := newPlansAheadWorker(t)
	worker.planInterpretedRunAhead(t.Context(), "bootstrap", bootstrapInMode(DistributionCompilation))
	require.Empty(t, recorded.started)

	otherVersion := bootstrapInMode(DistributionInterpretation)
	otherVersion.AlgorithmVersion = ChoreographyGraphAlgorithmVersion + "-other"
	worker.planInterpretedRunAhead(t.Context(), "bootstrap", otherVersion)
	require.Empty(t, recorded.started, "the join refuses another algorithm version before it materializes")

	worker.recordAnsweredProbe(t.Context(), Assignment{Header: Header{Run: "unpinned"}}, nil, time.Now())
	require.Empty(t, recorded.started, "an unpinned probe has no bootstrap to derive from")

	worker.PrepareInterpretedRun = nil
	worker.planInterpretedRunAhead(t.Context(), "bootstrap", bootstrapInMode(DistributionInterpretation))
	require.Empty(t, recorded.started)
}

// TestAPlanAheadOutlivesTheEagerPollWindow: the eager window is how fast a
// node polls, not how long its plan is kept. A notice read after the window
// still finds the plan; only the plan's own lifetime removes it.
func TestAPlanAheadOutlivesTheEagerPollWindow(t *testing.T) {
	worker, recorded := newPlansAheadWorker(t)
	bootstrap := bootstrapInMode(DistributionInterpretation)
	worker.recordAnsweredProbe(t.Context(), Assignment{Header: Header{Run: bootstrap.Run}, BootstrapOID: "bootstrap"},
		&bootstrap, time.Now())
	started := worker.interpretedRunsAhead[bootstrap.Run]

	afterWindow := started.Add(workerEagerPollWindow)
	worker.resolveProbedAt(afterWindow)
	worker.expireInterpretedRunsAhead(afterWindow)
	require.Empty(t, worker.probedRuns, "the probe leaves the eager window")
	require.Empty(t, recorded.discarded, "and its plan is still kept")

	worker.expireInterpretedRunsAhead(started.Add(interpretedRunAheadLifetime))
	require.Equal(t, []string{bootstrap.Run}, recorded.discarded)
	require.Empty(t, worker.interpretedRunsAhead)
}

// TestAStoppedNodeRemovesItsPlansAhead: a node that stops serving leaves no
// derivation running and no checkout behind.
func TestAStoppedNodeRemovesItsPlansAhead(t *testing.T) {
	worker, _ := newWorkerFixture(t, "unused", ChainTip{}, validProbe("unused"))
	worker.Mailbox = &fakeMailbox{tips: map[string]ChainTip{}, documents: map[string][]byte{}}
	recorded := &recordedPlansAhead{}
	worker.InterpretedPlansAhead = recorded
	worker.IdleTimeout = 100 * time.Millisecond

	require.Equal(t, StopIdle, worker.Serve(t.Context()))
	require.Equal(t, 1, recorded.stopped)
}
