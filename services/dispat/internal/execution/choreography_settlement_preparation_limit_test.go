// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The tasks of the preparation-limit fixture: two independent tasks the
// first node prepares ahead and nobody claims, which fill the preparation
// limit of its one one-slot node, and a second consumer of the build.
const (
	preparationLimitFillerPackage = "filler"
	preparationLimitFirstFiller   = "filler-1:build"
	preparationLimitSecondFiller  = "filler-2:build"
	preparationLimitOtherConsumer = "other:build"
)

// newPreparationLimitFixture is the settlement fixture with the preparation
// limit filled by prepared, unclaimed independent tasks before the build's
// package settlement; consumers are the tasks the build precedes.
func newPreparationLimitFixture(t *testing.T, consumers []string) settlementTransactionFixture {
	t.Helper()
	tasks := []ChoreographyTaskSpec{{Task: "core:build", Package: "core"}}
	for _, consumer := range consumers {
		tasks = append(tasks, ChoreographyTaskSpec{Task: consumer, Package: consumer,
			Predecessors: []string{"core:build"}, NeedsPreparedInput: true})
	}
	fillers := []string{preparationLimitFirstFiller, preparationLimitSecondFiller}
	for _, filler := range fillers {
		tasks = append(tasks, ChoreographyTaskSpec{Task: filler, Package: preparationLimitFillerPackage,
			NeedsPreparedInput: true})
	}
	// carriers holds the prepared carriers of the tasks other than the
	// fixture's consumer, which the fixture's binding resolution knows.
	carriers := &sync.Map{}
	f := newSettlementTransactionFixtureFrom(t, settlementFixtureSettings{tasks: tasks,
		adjustOptions: func(opts *FirstNodeBrokerOptions) {
			resolve := opts.ResolveBindings
			opts.ResolveBindings = func(ctx context.Context, task, node string) (ChoreographyTaskBindings, error) {
				if carrier, found := carriers.Load(task); found {
					return ChoreographyTaskBindings{PreparedInputOID: carrier.(string)}, nil
				}
				return resolve(ctx, task, node)
			}
		},
		beforeBuildClaim: func(_ *FirstNodeBroker, persist *GitChoreographyPersist) {
			for _, spec := range persist.opts.Tasks[2:] {
				carrierOID, err := persist.opts.Mailbox.PrepareChoreographyPreparedCarrier(t.Context(),
					ChoreographyPreparedCarrier{ChoreographyRunBinding: persist.opts.Binding,
						GraphRootOID: persist.opts.GraphRootOID, Task: spec.Task,
						TemplateDigest: spec.TemplateDigest, PredecessorResultOIDs: []string{},
						Bindings: ChoreographyTaskBindings{Repositories: []AssignmentRepository{{
							Name: "repo", Path: ".", Snapshot: persist.opts.BootstrapOID}}}},
					choreographyFixtureDefaultPackBytes)
				require.NoError(t, err)
				carriers.Store(spec.Task, carrierOID)
			}
		}})
	f.broker.mu.Lock()
	limit := f.broker.preparationLimitLocked(f.build.Budget)
	f.broker.mu.Unlock()
	require.Len(t, fillers, limit, "the fillers fill the limit exactly")
	require.Eventually(t, func() bool {
		f.broker.mu.Lock()
		defer f.broker.mu.Unlock()
		return len(f.broker.preparation.prepared) == limit
	}, readyPreparationTestBound, readyPreparationTestPoll, "the fillers are prepared ahead")
	return f
}

// TestSettlementPreparesTheOneTaskItReadiesAtThePreparationLimit: with as
// many tasks prepared and unclaimed as the preparation limit allows, the
// build's package settlement makes its one consumer ready. The settlement
// transaction still prepares it, so the continuation that names it, sent
// with the build's Result, is admitted in the same transaction rather than
// refused as not ready (chains: two chains of unequal length).
func TestSettlementPreparesTheOneTaskItReadiesAtThePreparationLimit(t *testing.T) {
	f := newPreparationLimitFixture(t, []string{"consumer:build"})
	entry := f.continuationEntry(t)
	require.NoError(t, f.settle(t))
	receipt := f.answer(t, entry)
	require.True(t, receipt.Accepted, "%+v", receipt)
	events := f.lastEvents(3)
	require.Equal(t, ChoreographyTaskPackageSettled, events[0].Kind)
	require.Equal(t, ChoreographyFrameReady, events[1].Kind)
	assert.Equal(t, f.consumer.Task, events[1].Task)
	require.Equal(t, ChoreographyClaimAccepted, events[2].Kind)
	assert.Equal(t, f.consumer.Task, events[2].Task)
	assert.Equal(t, events[0].LedgerOID, events[2].SettlementLedgerOID)
}

// TestSettlementPreparesNoMoreThanTheLimitWhereItReadiesSeveral: the limit
// still bounds ahead preparation. A settlement that makes two consumers
// ready, where a continuation may name only its node's share among the
// prepared tasks, prepares neither while the limit is filled.
func TestSettlementPreparesNoMoreThanTheLimitWhereItReadiesSeveral(t *testing.T) {
	f := newPreparationLimitFixture(t, []string{"consumer:build", preparationLimitOtherConsumer})
	before := f.eventCount()
	require.NoError(t, f.settle(t))
	f.persist.mu.Lock()
	written := f.persist.events[before:]
	f.persist.mu.Unlock()
	require.NotEmpty(t, written)
	assert.Equal(t, ChoreographyTaskPackageSettled, written[0].Kind)
	for _, event := range written {
		assert.NotEqual(t, ChoreographyFrameReady, event.Kind, "nothing is prepared beyond the limit: %s", event.Task)
	}
	f.broker.mu.Lock()
	defer f.broker.mu.Unlock()
	assert.False(t, f.broker.tasks[f.consumer.Task].frameReady)
	assert.False(t, f.broker.tasks[preparationLimitOtherConsumer].frameReady)
}
