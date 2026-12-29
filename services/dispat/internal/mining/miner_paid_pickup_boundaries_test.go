//go:build !tinygo && !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
	boxkeys "golang.org/x/crypto/nacl/box"
)

type pickupBoundaryRuntime struct {
	*memoryMiningRuntime
	fault         error
	fail          string
	assignmentDue uint64
	events        []string
	evidence      [32]byte
}

func (r *pickupBoundaryRuntime) Inspect(ctx context.Context, ref marketapi.JobRef) (marketapi.Job, error) {
	r.events = append(r.events, "inspect")
	if r.fail == "inspect" {
		return marketapi.Job{}, r.fault
	}
	return r.memoryMiningRuntime.Inspect(ctx, ref)
}

func (r *pickupBoundaryRuntime) SignProposal(offer, name, identity string) (string, error) {
	r.events = append(r.events, "proposal")
	if offer == "" || name == "" || identity == "" {
		return "", errors.New("unbound test proposal")
	}
	if r.fail == "proposal" {
		return "", r.fault
	}
	return "test/wallet-proof", nil
}

func (r *pickupBoundaryRuntime) Claim(ctx context.Context, id string) (string, error) {
	r.events = append(r.events, "claim")
	if r.fail == "claim" {
		return "", r.fault
	}
	return r.memoryMiningRuntime.Claim(ctx, id)
}

func (r *pickupBoundaryRuntime) Assignment(_ context.Context, id, wallet string) (marketapi.AssignmentView, error) {
	r.events = append(r.events, "assignment")
	if id != r.view.ID || wallet != "worker/iris" {
		return marketapi.AssignmentView{}, errors.New("unbound test assignment")
	}
	if r.fail == "assignment" {
		return marketapi.AssignmentView{}, r.fault
	}
	if r.fail == "unconfirmed" {
		return marketapi.AssignmentView{Phase: marketapi.PhaseReserved, Deadline: r.assignmentDue}, nil
	}
	return marketapi.AssignmentView{Phase: marketapi.PhaseExecuting, Deadline: r.assignmentDue}, nil
}

func (r *pickupBoundaryRuntime) ReportFailure(ctx context.Context, id string, evidence [32]byte) (string, error) {
	r.events = append(r.events, "report")
	if id != r.view.ID || ctx.Value(memoryMiningBudget{}) != id {
		return "", errors.New("unbound test failure")
	}
	r.evidence = evidence
	return "", r.fault
}

func paidPickupBoundaryFixture(t *testing.T, faultStage string) (*miner, *mailbox, Work, *pickupBoundaryRuntime) {
	t.Helper()
	m, box, work := pickupFixture(t)
	runtime, template := newMemoryMiningRuntime(t)
	work.Run, work.JobID = template.Run, template.JobID
	work.Terms.Reward, work.Terms.TimeoutSeconds = "1 S", 300
	work.ExpiresAt = time.Now().Add(10 * time.Minute).Unix()
	public, _, err := boxkeys.GenerateKey(rand.Reader)
	require.NoError(t, err)
	work.Recipient = *public
	spec, err := jobSpec(work)
	require.NoError(t, err)
	runtime.job.Spec.Recipe = spec.Recipe
	runtime.job.Spec.Work.Policy = spec.Policy
	runtime.job.Spec.Work.Task = spec.Task
	runtime.job.Spec.ExpiresAt = time.Unix(work.ExpiresAt, 0)
	runtime.job.Spec.ExecutionTimeout = 300 * time.Second
	r := &pickupBoundaryRuntime{memoryMiningRuntime: runtime, fail: faultStage, fault: errors.New("marketplace stage unavailable"),
		assignmentDue: uint64(time.Now().Add(5 * time.Minute).Unix())}
	m.cfg.Sonic = &models.SonicConfig{ChainID: 73, Marketplace: "auction/night"}
	m.cfg.Economics = &models.MinerEconomics{MaximumGasPerAttempt: "2.125 pebble"}
	m.factory = journalResumeFactory{runtime: r}
	return m, box, work, r
}

func requireNoPublishedPickupResult(t *testing.T, box *mailbox, work Work) {
	t.Helper()
	refs, err := box.list(t.Context(), box.artifacts, work.ID+"/outcome/*", work.ID+claimInfix+"*", "probes/*")
	require.NoError(t, err)
	require.Empty(t, refs)
}

func TestPaidPickupStopsBeforePublishingAnUnverifiedProposal(t *testing.T) {
	if os.Getuid() <= 0 {
		t.Skip("requires the non-root miner runtime")
	}
	for _, tc := range []struct {
		stage string
		want  []string
	}{
		{stage: "inspect", want: []string{"inspect"}},
		{stage: "proposal", want: []string{"inspect", "proposal"}},
		{stage: "claim", want: []string{"inspect", "proposal", "claim"}},
	} {
		t.Run(tc.stage, func(t *testing.T) {
			m, box, work, r := paidPickupBoundaryFixture(t, tc.stage)
			err := m.pick(t.Context(), postPickup(t, box, m, work))
			require.ErrorIs(t, err, r.fault)
			require.Equal(t, tc.want, r.events)
			require.True(t, r.closed)
			require.Empty(t, r.phase)
			require.Empty(t, r.committed)
			refs, err := box.list(t.Context(), box.artifacts, work.ID+"/pending/*")
			require.NoError(t, err)
			require.Empty(t, refs)
			requireNoPublishedPickupResult(t, box, work)
		})
	}
}

func TestPaidPickupChecksConfirmedAssignmentBeforePublishingResult(t *testing.T) {
	if os.Getuid() <= 0 {
		t.Skip("requires the non-root miner runtime")
	}
	for _, stage := range []string{"assignment", "unconfirmed", "report"} {
		t.Run(stage, func(t *testing.T) {
			m, box, work, r := paidPickupBoundaryFixture(t, stage)
			posted := postPickup(t, box, m, work)
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			done := make(chan struct{})
			var picked error
			go func() {
				defer close(done)
				picked = m.pick(ctx, posted)
			}()
			defer func() { cancel(); <-done }()
			var pending string
			require.Eventually(t, func() bool {
				refs, err := box.list(ctx, box.artifacts, work.ID+"/pending/*")
				if err != nil {
					return false
				}
				for _, id := range refs {
					pending = id
					return true
				}
				return false
			}, 8*time.Second, 50*time.Millisecond)
			_, err := box.publish(ctx, box.source, work.ID+"/assigned/"+pending, approval{
				Pending: pending, Deadline: time.Now().Add(4 * time.Minute).Unix(),
			})
			require.NoError(t, err)
			<-done
			want := []string{"inspect", "proposal", "claim", "assignment"}
			switch stage {
			case "unconfirmed":
				require.ErrorContains(t, picked, unconfirmedAssignmentError)
			case "report":
				want = append(want, "report")
				require.ErrorIs(t, picked, r.fault)
				require.NotZero(t, r.evidence)
			default:
				require.ErrorIs(t, picked, r.fault)
			}
			require.Equal(t, want, r.events)
			require.True(t, r.closed)
			require.Empty(t, r.committed)
			requireNoPublishedPickupResult(t, box, work)
		})
	}
}
