// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

// aheadFixture is a serving node's planner over a pinned sweep, with the
// options its probe and its join would hand it.
type aheadFixture struct {
	sweep    peerSweepFixture
	ahead    *interpretedPlansAhead
	log      *aheadLog
	checkout string
}

func newAheadFixture(t *testing.T) aheadFixture {
	t.Helper()
	sweep := newPeerSweepFixture(t)
	loaded, err := config.Load(filepath.Join(sweep.root, "dispat.json"), nil)
	require.NoError(t, err)
	log := &aheadLog{}
	node := newTestApp(t.TempDir(), loaded, zerolog.New(log).Level(zerolog.TraceLevel))
	ahead := node.newInterpretedPlansAhead()
	t.Cleanup(ahead.Stop)
	return aheadFixture{sweep: sweep, ahead: ahead, log: log, checkout: t.TempDir()}
}

// aheadLog is a log the derivation's goroutine and the test write at once.
type aheadLog struct {
	mu      sync.Mutex
	written bytes.Buffer
}

func (l *aheadLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.written.Write(p)
}

func (l *aheadLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.written.String()
}

// probed is what the node knows when it has answered the probe: the
// verified bootstrap, and no graph carrier yet.
func (f aheadFixture) probed(bootstrapOID string) execution.InterpretedRunOptions {
	return execution.InterpretedRunOptions{
		Bootstrap: execution.RunBootstrap{ChoreographyRunBinding: f.sweep.binding,
			PinnedInputs: f.sweep.inputs},
		BootstrapOID: bootstrapOID, ObjectStoreDir: f.sweep.root, CheckoutDir: f.checkout,
	}
}

// joined is what the join hands the planner once it verified the carrier.
func (f aheadFixture) joined(bootstrapOID, semanticGraphDigest string) execution.InterpretedRunOptions {
	options := f.probed(bootstrapOID)
	options.Carrier.SemanticGraphDigest = semanticGraphDigest
	return options
}

func (f aheadFixture) countCheckouts(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir(f.checkout)
	require.NoError(t, err)
	return len(entries)
}

// TestAJoinTakesThePlanDerivedWhenTheProbeWasAnswered: the plan of an
// interpreted sweep takes a private checkout and a planning pass, which the
// join would otherwise pay after the notice. Started when the probe is
// answered, from the bootstrap verified there, it is what the join of that
// bootstrap uses, once, with no second checkout.
func TestAJoinTakesThePlanDerivedWhenTheProbeWasAnswered(t *testing.T) {
	fixture := newAheadFixture(t)
	fixture.ahead.Start(t.Context(), fixture.probed("bootstrap"))

	private, err := fixture.ahead.take(t.Context(), fixture.joined("bootstrap", fixture.sweep.graphDigest))
	require.NoError(t, err)
	require.NotNil(t, private, "the join uses the derivation started ahead")
	require.Equal(t, []string{"core"}, private.covered)
	require.Equal(t, 1, fixture.countCheckouts(t), "and makes no checkout of its own")
	require.Contains(t, fixture.log.String(), interpretedAheadTakenMessage)

	again, err := fixture.ahead.take(t.Context(), fixture.joined("bootstrap", fixture.sweep.graphDigest))
	require.NoError(t, err)
	require.Nil(t, again, "a derivation is taken once")
	require.NoError(t, private.close())
	require.Zero(t, fixture.countCheckouts(t))
}

// TestADerivationStartedAheadIsComparedWithTheSignedGraph: the result is
// held to the carrier the join verified, as a derivation started at the join
// is, and a mismatch removes its checkout.
func TestADerivationStartedAheadIsComparedWithTheSignedGraph(t *testing.T) {
	fixture := newAheadFixture(t)
	fixture.ahead.Start(t.Context(), fixture.probed("bootstrap"))

	private, err := fixture.ahead.take(t.Context(), fixture.joined("bootstrap", "another graph"))
	require.ErrorContains(t, err, pinnedPlanningPeerSweepGraphMismatchErrorText,
		"the same refusal as a join's own derivation")
	require.Nil(t, private)
	require.Zero(t, fixture.countCheckouts(t))
}

// TestADerivationAheadThatDiffersFromTheSignedRunIsTheJoinsRefusal: the
// pinned inputs of a verified bootstrap do not change, so a derivation
// started ahead that differs from the signed plan is the join's refusal too,
// and the join does not materialize and plan the same inputs a second time.
func TestADerivationAheadThatDiffersFromTheSignedRunIsTheJoinsRefusal(t *testing.T) {
	fixture := newAheadFixture(t)
	fixture.sweep.binding.PlanDigest = "another plan"
	fixture.ahead.Start(t.Context(), fixture.probed("bootstrap"))

	private, err := fixture.ahead.take(t.Context(), fixture.joined("bootstrap", fixture.sweep.graphDigest))
	require.ErrorContains(t, err, pinnedPlanningPeerSweepPlanMismatchErrorText)
	require.True(t, execution.IsInterpretedMismatch(err), "the join quarantines the run")
	require.Nil(t, private)
	require.NotContains(t, fixture.log.String(), interpretedAheadRedoneMessage)
	require.Zero(t, fixture.countCheckouts(t))
}

// TestADerivationOfAnotherBootstrapIsNotUsed: a notice that names another
// bootstrap than the probe did is derived at the join, and what was started
// ahead is removed.
func TestADerivationOfAnotherBootstrapIsNotUsed(t *testing.T) {
	fixture := newAheadFixture(t)
	fixture.ahead.Start(t.Context(), fixture.probed("probed bootstrap"))

	private, err := fixture.ahead.take(t.Context(), fixture.joined("noticed bootstrap", fixture.sweep.graphDigest))
	require.NoError(t, err)
	require.Nil(t, private, "the join derives the plan itself")
	require.Contains(t, fixture.log.String(), interpretedAheadOtherBootstrap)
	fixture.ahead.Stop()
	require.Zero(t, fixture.countCheckouts(t))
}

// TestAFailedDerivationAheadIsLeftToTheJoin: whatever failed ahead is done
// again at the join, which then answers for it as it always did.
func TestAFailedDerivationAheadIsLeftToTheJoin(t *testing.T) {
	fixture := newAheadFixture(t)
	broken := fixture.probed("bootstrap")
	broken.ObjectStoreDir = t.TempDir()
	fixture.ahead.Start(t.Context(), broken)
	joined := fixture.joined("bootstrap", fixture.sweep.graphDigest)
	joined.ObjectStoreDir = broken.ObjectStoreDir

	private, err := fixture.ahead.take(t.Context(), joined)
	require.NoError(t, err)
	require.Nil(t, private)
	require.Contains(t, fixture.log.String(), interpretedAheadFailed)
	require.Zero(t, fixture.countCheckouts(t))
}

// TestADerivationNoJoinTookIsRemoved: a run whose notice never came leaves
// no checkout behind, whether the node forgets its probe or stops.
func TestADerivationNoJoinTookIsRemoved(t *testing.T) {
	fixture := newAheadFixture(t)
	fixture.ahead.Start(t.Context(), fixture.probed("bootstrap"))
	fixture.ahead.Discard(fixture.sweep.binding.Run)
	fixture.ahead.Stop()
	require.Zero(t, fixture.countCheckouts(t))

	private, err := fixture.ahead.take(t.Context(), fixture.joined("bootstrap", fixture.sweep.graphDigest))
	require.NoError(t, err)
	require.Nil(t, private, "a discarded derivation is not taken")
}

// TestAJoinOfOtherInputsDerivesThePlanItself: the result is taken only for
// the bootstrap the join verified, read from the same store into the same
// checkout folder; any other join derives the plan itself, says what
// differed, and leaves no checkout of the derivation behind.
func TestAJoinOfOtherInputsDerivesThePlanItself(t *testing.T) {
	cases := []struct {
		name   string
		join   func(*execution.InterpretedRunOptions, *testing.T)
		reason string
	}{
		{"bootstrap object", func(o *execution.InterpretedRunOptions, _ *testing.T) { o.BootstrapOID = "noticed" },
			interpretedAheadOtherBootstrap},
		{"bootstrap content", func(o *execution.InterpretedRunOptions, _ *testing.T) {
			o.Bootstrap.Generation = "another generation"
		}, interpretedAheadOtherBootstrap},
		{"object store", func(o *execution.InterpretedRunOptions, t *testing.T) { o.ObjectStoreDir = t.TempDir() },
			interpretedAheadOtherStore},
		{"checkout folder", func(o *execution.InterpretedRunOptions, t *testing.T) { o.CheckoutDir = t.TempDir() },
			interpretedAheadOtherCheckout},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newAheadFixture(t)
			fixture.ahead.Start(t.Context(), fixture.probed("bootstrap"))
			joined := fixture.joined("bootstrap", fixture.sweep.graphDigest)
			tc.join(&joined, t)

			private, err := fixture.ahead.take(t.Context(), joined)
			require.NoError(t, err)
			require.Nil(t, private, "the join derives the plan itself")
			require.Contains(t, fixture.log.String(), tc.reason)
			fixture.ahead.Stop()
			require.Zero(t, fixture.countCheckouts(t))
		})
	}
}

// TestACancelledJoinTakesNothing: a join whose context ended takes no plan,
// answers why, and the derivation is removed.
func TestACancelledJoinTakesNothing(t *testing.T) {
	fixture := newAheadFixture(t)
	fixture.ahead.Start(t.Context(), fixture.probed("bootstrap"))
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()

	private, err := fixture.ahead.take(cancelled, fixture.joined("bootstrap", fixture.sweep.graphDigest))
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, private)
	fixture.ahead.Stop()
	require.Zero(t, fixture.countCheckouts(t))
}

// TestATakenDerivationReleasesItsContext: a node serves runs for as long as
// it lives, so a derivation's context ends with the derivation, not with the
// node's poll context it was made from.
func TestATakenDerivationReleasesItsContext(t *testing.T) {
	fixture := newAheadFixture(t)
	fixture.ahead.Start(t.Context(), fixture.probed("bootstrap"))
	fixture.ahead.mu.Lock()
	derivation := fixture.ahead.runs[fixture.sweep.binding.Run]
	fixture.ahead.mu.Unlock()

	private, err := fixture.ahead.take(t.Context(), fixture.joined("bootstrap", fixture.sweep.graphDigest))
	require.NoError(t, err)
	require.NotNil(t, private)
	defer func() { require.NoError(t, private.close()) }()
	require.Error(t, derivation.ctx.Err(), "the derivation's context ended with it")
	require.NoError(t, t.Context().Err(), "and the node's context goes on")
}

// TestDerivationsAheadAreBounded: a node holds at most
// interpretedPlansAheadMaximum derivations; a probe beyond them starts
// nothing, and its join derives the plan as before.
func TestDerivationsAheadAreBounded(t *testing.T) {
	fixture := newAheadFixture(t)
	for index := range interpretedPlansAheadMaximum + 1 {
		probed := fixture.probed("bootstrap")
		probed.Bootstrap.Run = fmt.Sprintf("run-%d", index)
		fixture.ahead.Start(t.Context(), probed)
	}
	fixture.ahead.mu.Lock()
	held := len(fixture.ahead.runs)
	_, isBeyondHeld := fixture.ahead.runs[fmt.Sprintf("run-%d", interpretedPlansAheadMaximum)]
	fixture.ahead.mu.Unlock()
	require.Equal(t, interpretedPlansAheadMaximum, held)
	require.False(t, isBeyondHeld, "the probe beyond the limit started nothing")
	require.Contains(t, fixture.log.String(), interpretedAheadFullMessage)
}
