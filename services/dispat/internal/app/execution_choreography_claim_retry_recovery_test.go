//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

func TestLocalClaimRetryPreservesTheExactLeaseUntilItsRefusalCanSettle(t *testing.T) {
	f := newRetainedReleaseReplayFixture(t, nil)
	ctx := t.Context()
	c := f.coordinator
	var spec execution.ChoreographyTaskSpec
	for _, task := range f.options.Tasks {
		if task.LocalAuthority && task.Kind == execution.KindPublish {
			spec = task
		}
	}
	require.NotEmpty(t, spec.Task)
	require.NotEmpty(t, spec.Predecessors)
	budgets, err := releaseChoreographyBudgets(f.compiled, f.settings.BuildConcurrency, f.settings.PublishConcurrency)
	require.NoError(t, err)
	capacity := make(map[string]int, len(budgets))
	for _, budget := range budgets {
		capacity[budget.Name] = budget.Capacity
	}
	broker, err := execution.RecoverFirstNodeBroker(ctx, execution.FirstNodeBrokerOptions{
		Binding: f.options.Binding, GraphRootOID: c.GraphRootOID, InitialMembershipEpochOID: f.options.InitializationCompleteOID,
		FirstNode: c.Local.Name, Members: c.ChoreographyNodes(), NodeCapacity: map[string]int{c.Local.Name: c.Local.Capacity},
		Budgets: capacity, Tasks: f.options.Tasks, Templates: f.options.Templates, JoinPolicy: c.JoinPolicy,
		Persist: f.persist, OutcomePolicy: f.compiled.NewOutcomeEvaluator(),
	})
	require.NoError(t, err)
	ledger, err := broker.StartExecution(ctx)
	require.NoError(t, err)
	slots := filepath.Join(t.TempDir(), "physical-slots")
	authority, err := execution.OpenNodeSlotAuthority(ctx, slots, c.Local.Name, c.Local.Capacity)
	require.NoError(t, err)
	f.app.localNodeSlots = authority
	lostReply := errors.New("claim response was lost")
	receipt := execution.ChoreographyReceipt{Refused: true, Task: spec.Task, Node: c.Local.Name,
		GraphRootOID: c.GraphRootOID, FenceOID: ledger.OID, FenceSequence: ledger.Sequence,
		RefusalReason: execution.ChoreographyRefusalCapacity}
	for _, tc := range []struct {
		name      string
		claim     func(t *testing.T, exact execution.ChoreographyReceipt) error
		want      error
		message   string
		retained  bool
		cancelled bool
		offline   bool
	}{
		{name: "unknown decision", claim: func(*testing.T, execution.ChoreographyReceipt) error { return lostReply },
			want: lostReply, retained: true},
		{name: "foreign refusal", claim: func(_ *testing.T, exact execution.ChoreographyReceipt) error {
			exact.Node = "other-node"
			return &execution.ChoreographyClaimRefusedError{Receipt: exact}
		}, message: fmt.Sprintf(localClaimRefusalFenceErrorFormat, spec.Task), retained: true},
		{name: "authority temporarily offline", claim: func(_ *testing.T, exact execution.ChoreographyReceipt) error {
			return &execution.ChoreographyClaimRefusedError{Receipt: exact}
		}, want: os.ErrNotExist, retained: true, offline: true},
		{name: "stopping settles even after caller cancellation", claim: func(_ *testing.T, exact execution.ChoreographyReceipt) error {
			exact.RefusalReason = execution.ChoreographyRefusalStopping
			return &execution.ChoreographyClaimRefusedError{Receipt: exact}
		}, want: execution.ErrChoreographyRunStopping, cancelled: true},
		{name: "definitive busy refusal", claim: func(_ *testing.T, exact execution.ChoreographyReceipt) error {
			exact.RefusalReason = execution.ChoreographyRefusalBusy
			return &execution.ChoreographyClaimRefusedError{Receipt: exact}
		}, message: "was refused as", retained: false},
		{name: "capacity refusal with task still waiting on its predecessors", claim: func(_ *testing.T, exact execution.ChoreographyReceipt) error {
			return &execution.ChoreographyClaimRefusedError{Receipt: exact}
		}, message: "cannot wait for an eligible signed claim budget"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lease, acquired, err := authority.TryReserve(ctx, execution.NodeSlotIntent{Run: c.Run, Task: spec.Task, Attempt: 1, Weight: spec.Weight})
			require.NoError(t, err)
			require.True(t, acquired)
			f.app.localTaskLeases.Store(spec.Task, lease)
			claimCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			if tc.cancelled {
				cancel()
			}
			offline := slots + ".offline"
			if tc.offline {
				require.NoError(t, os.Rename(slots, offline))
				defer func() { require.NoError(t, os.Rename(offline, slots)) }()
			}
			calls := 0
			err = f.app.retryChoreographyLocalClaim(claimCtx, choreographyLocalClaimRetryOptions{
				Coordinator: c, Broker: broker, TaskID: spec.Task, Claim: func(got execution.NodeSlotLease) error {
					calls++
					require.Equal(t, lease, got)
					return tc.claim(t, receipt)
				},
			})
			if tc.want != nil {
				require.ErrorIs(t, err, tc.want)
			} else {
				require.ErrorContains(t, err, tc.message)
			}
			require.Equal(t, 1, calls, "a refusal never retries while the signed graph is unready")
			value, held := f.app.localTaskLeases.Load(spec.Task)
			require.Equal(t, tc.retained, held)
			if tc.retained {
				require.Equal(t, lease, value)
			}
			// This runs after the offline row restores the same authority.
			t.Cleanup(func() {
				leases, err := authority.Held(ctx)
				require.NoError(t, err)
				if tc.retained {
					require.Equal(t, []execution.NodeSlotLease{lease}, leases)
					require.NoError(t, authority.ReleaseSettled(ctx, lease.ID, receipt.FenceOID))
					f.app.localTaskLeases.Delete(spec.Task)
				} else {
					require.Empty(t, leases)
				}
			})
		})
	}
	head, err := f.persist.LedgerHead(ctx)
	require.NoError(t, err)
	require.Equal(t, ledger, head)
}
