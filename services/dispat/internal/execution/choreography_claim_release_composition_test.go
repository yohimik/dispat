// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"
)

const (
	composedOrdinaryRelease  = "ordinary-decision"
	composedPickupDecision   = "pickup-decision"
	composedPickupSettlement = "pickup-settlement"
	composedLocalRelease     = "local-outcome"
)

var composedClaimReleasePaths = []string{
	composedOrdinaryRelease, composedPickupDecision, composedPickupSettlement, composedLocalRelease,
}

type composedClaimReleaseStore struct {
	*brokerErrorsPersist
}

func (s *composedClaimReleaseStore) PersistPickupSettlement(context.Context, ChoreographyPickupSettlement) (ChoreographyEventCursor, error) {
	return ChoreographyEventCursor{OID: s.decisionOID}, nil
}

func (s *composedClaimReleaseStore) PersistLocalOutcome(context.Context, ChoreographyLocalOutcome) (string, error) {
	return s.decisionOID, nil
}

func newComposedClaimReleaseFixture(t *testing.T, capacity int) (*FirstNodeBroker, *clock.Mock) {
	t.Helper()
	f := brokerErrorsNew(t)
	mock := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: decisionWaitTestStart}})
	f.broker.clock = mock
	f.broker.persist = &composedClaimReleaseStore{brokerErrorsPersist: f.persist}
	f.broker.nodeCaps[brokerErrorsWorker] = capacity
	f.broker.budgets[ChoreographyBudgetBuild] = 2 * capacity
	f.broker.claimsAhead = true
	return f.broker, mock
}

// addComposedClaim starts with an admitted physical claim and returns the
// same exact request for the first release and every attempted replay.
func addComposedClaim(t *testing.T, broker *FirstNodeBroker, path string, weight int) func() error {
	t.Helper()
	spec := broker.tasks[brokerErrorsBuild].spec
	spec.Task = path
	spec.Branch += "-" + path
	spec.Package = path
	spec.Weight = weight
	require.LessOrEqual(t, broker.used[spec.Budget]+weight, broker.budgets[spec.Budget])
	if broker.nodeUsed[brokerErrorsWorker]+weight > broker.nodeCaps[brokerErrorsWorker] {
		require.True(t, broker.isClaimAheadAdmissibleLocked(brokerErrorsWorker, weight))
	}
	task := &indexedChoreographyTask{spec: spec, attempt: brokerErrorsFirstAttempt,
		claim: "claim-" + path, owner: brokerErrorsWorker, result: brokerErrorsResultOID}
	task.tip = task.claim
	broker.tasks[spec.Task] = task
	broker.used[spec.Budget] += spec.Weight
	broker.chargeNodeClaimLocked(task.owner, task, task.claim)
	decision := ChoreographyDecision{ChoreographyRunBinding: broker.binding, Task: spec.Task,
		Branch: spec.Branch, Attempt: task.attempt, Node: task.owner, ResultOID: task.result, Succeeded: true}

	switch path {
	case composedPickupDecision, composedPickupSettlement:
		pickup := &indexedChoreographyPickup{id: brokerErrorsPickupID, claimOID: task.claim, attempt: task.attempt,
			node: task.owner, resultReceiptOID: task.result}
		task.pickups = map[string]*indexedChoreographyPickup{pickup.id: pickup}
		if path == composedPickupSettlement {
			task.terminal = true
			task.tip = brokerErrorsFinalOID
			task.claim = ""
		}
	case composedLocalRelease:
		task.spec.LocalAuthority = true
		evidence := ChoreographyLocalEffectEvidence{Operation: spec.Kind, Package: spec.Package,
			Version: "1.0.0", Tag: "v1.0.0", PlanDigest: broker.binding.PlanDigest, Attempt: task.attempt,
			Observation: choreographyLocalFailedObservation, RecordingMode: choreographyLocalOnlyMode}
		digest, err := DigestChoreographyLocalEffect(evidence)
		require.NoError(t, err)
		outcome := ChoreographyLocalOutcome{ChoreographyRunBinding: broker.binding, Task: spec.Task,
			Node: task.owner, EffectDigest: digest, EffectEvidence: evidence, PackageOutcome: brokerErrorsFailed}
		return func() error { return broker.AcceptLocalOutcome(t.Context(), outcome) }
	}
	return func() error { return broker.DecideAttempt(t.Context(), decision) }
}

func TestComposedClaimReleaseDebitsExactlyOnceAndRecordsTime(t *testing.T) {
	for _, path := range composedClaimReleasePaths {
		t.Run(path, func(t *testing.T) {
			broker, mock := newComposedClaimReleaseFixture(t, brokerErrorsNodeCapacity)
			release := addComposedClaim(t, broker, path, brokerErrorsWeight)
			require.True(t, broker.budgetReleasedAt.IsZero())
			require.Equal(t, brokerErrorsWeight, broker.used[ChoreographyBudgetBuild])
			require.Equal(t, brokerErrorsWeight, broker.nodeUsed[brokerErrorsWorker])
			mock.Advance(time.Nanosecond)
			require.NoError(t, release())
			require.Zero(t, broker.used[ChoreographyBudgetBuild])
			require.Zero(t, broker.nodeUsed[brokerErrorsWorker])
			require.Equal(t, mock.Now(), broker.budgetReleasedAt)
		})
	}
}

func TestComposedClaimReleaseReplayKeepsChargesAndTime(t *testing.T) {
	for _, path := range composedClaimReleasePaths {
		t.Run(path, func(t *testing.T) {
			broker, mock := newComposedClaimReleaseFixture(t, brokerErrorsNodeCapacity)
			release := addComposedClaim(t, broker, path, brokerErrorsWeight)
			require.NoError(t, release())
			releasedAt := broker.budgetReleasedAt
			mock.Advance(time.Nanosecond)
			// A repeated exact settlement may return the saved outcome or a
			// terminal-state refusal. Neither answer spends capacity again.
			_ = release()
			require.Zero(t, broker.used[ChoreographyBudgetBuild])
			require.Zero(t, broker.nodeUsed[brokerErrorsWorker])
			require.Equal(t, releasedAt, broker.budgetReleasedAt)
		})
	}
}

func TestComposedClaimReleasePreservesTheOtherChargeInEitherOrder(t *testing.T) {
	const (
		lighterWeight     = 1
		aheadWeight       = 2
		predecessorWeight = 3
		nodeCapacity      = lighterWeight + predecessorWeight
	)
	for _, test := range []struct {
		name      string
		order     []string
		nodeUsed  []int
		runUsed   []int
		aheadHeld []bool
	}{
		{
			name: "ahead first", order: []string{composedPickupSettlement, composedLocalRelease, composedOrdinaryRelease},
			nodeUsed: []int{nodeCapacity, lighterWeight, 0}, runUsed: []int{nodeCapacity, lighterWeight, 0},
			aheadHeld: []bool{false, false, false},
		},
		{
			name: "predecessor first", order: []string{composedLocalRelease, composedPickupSettlement, composedOrdinaryRelease},
			nodeUsed: []int{aheadWeight + lighterWeight, lighterWeight, 0}, runUsed: []int{aheadWeight + lighterWeight, lighterWeight, 0},
			aheadHeld: []bool{false, false, false},
		},
		{
			name: "lighter first", order: []string{composedOrdinaryRelease, composedLocalRelease, composedPickupSettlement},
			nodeUsed: []int{predecessorWeight, aheadWeight, 0}, runUsed: []int{predecessorWeight + aheadWeight, aheadWeight, 0},
			aheadHeld: []bool{true, false, false},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			broker, mock := newComposedClaimReleaseFixture(t, nodeCapacity)
			release := map[string]func() error{
				composedOrdinaryRelease:  addComposedClaim(t, broker, composedOrdinaryRelease, lighterWeight),
				composedLocalRelease:     addComposedClaim(t, broker, composedLocalRelease, predecessorWeight),
				composedPickupSettlement: addComposedClaim(t, broker, composedPickupSettlement, aheadWeight),
			}
			heldClaim := choreographyClaimAhead{task: composedPickupSettlement, claim: "claim-" + composedPickupSettlement, weight: aheadWeight}
			require.Equal(t, heldClaim, broker.claimsHeldAhead[brokerErrorsWorker])
			for i, path := range test.order {
				mock.Advance(time.Nanosecond)
				require.NoError(t, release[path]())
				require.Equal(t, mock.Now(), broker.budgetReleasedAt)
				releasedAt := broker.budgetReleasedAt
				mock.Advance(time.Nanosecond)
				_ = release[path]()
				require.Equal(t, test.runUsed[i], broker.used[ChoreographyBudgetBuild])
				require.Equal(t, test.nodeUsed[i], broker.nodeUsed[brokerErrorsWorker])
				require.Equal(t, releasedAt, broker.budgetReleasedAt)
				if test.aheadHeld[i] {
					require.Equal(t, heldClaim, broker.claimsHeldAhead[brokerErrorsWorker])
				} else {
					require.Empty(t, broker.claimsHeldAhead)
				}
			}
		})
	}
}

func TestComposedClaimReleaseMixedPathsAgreeWithLiveClaims(t *testing.T) {
	broker, _ := newComposedClaimReleaseFixture(t, len(composedClaimReleasePaths))
	releases := make([]func() error, 0, len(composedClaimReleasePaths))
	for _, path := range composedClaimReleasePaths {
		releases = append(releases, addComposedClaim(t, broker, path, brokerErrorsWeight))
	}
	for i, release := range releases {
		require.NoError(t, release())
		// Replay an earlier exact request between distinct release paths.
		if i > 0 {
			_ = releases[i-1]()
		}
		liveWeight := 0
		for _, path := range composedClaimReleasePaths {
			task := broker.tasks[path]
			if len(task.pickups) != 0 {
				for _, pickup := range task.pickups {
					if !pickup.settled {
						liveWeight += task.spec.Weight
					}
				}
			} else if !task.terminal && task.claim != "" {
				liveWeight += task.spec.Weight
			}
		}
		require.Equal(t, liveWeight, broker.used[ChoreographyBudgetBuild])
		require.Equal(t, liveWeight, broker.nodeUsed[brokerErrorsWorker])
	}
}
