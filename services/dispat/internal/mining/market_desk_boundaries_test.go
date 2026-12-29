//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

type deskBoundaryRuntime struct {
	marketapi.Runtimex
	t           *testing.T
	job         marketapi.JobView
	current     marketapi.CaseView
	round       marketapi.RoundView
	wallet      string
	end         uint64
	failStep    string
	fault       error
	tickets     []uint64
	attempted   []uint64
	seated      []uint64
	reject      map[uint64]error
	records     map[string]json.RawMessage
	challenges  []string
	rewardScope string
	rewardLimit *big.Int
}

type deskBoundaryBudgetKey struct{}

func (r *deskBoundaryRuntime) Job(_ context.Context, id string) (marketapi.JobView, error) {
	r.t.Helper()
	require.Equal(r.t, r.job.ID, id)
	return r.job, r.failure("job")
}

func (r *deskBoundaryRuntime) ChallengeEnd(_ context.Context, id string) (uint64, error) {
	r.t.Helper()
	require.Equal(r.t, r.job.ID, id)
	return r.end, r.failure("challenge end")
}

func (r *deskBoundaryRuntime) Head(context.Context) (uint64, error) { return 17, r.failure("head") }

func (r *deskBoundaryRuntime) Case(_ context.Context, id string) (marketapi.CaseView, error) {
	r.t.Helper()
	require.Equal(r.t, r.job.ID, id)
	return r.current, r.failure("case")
}

func (r *deskBoundaryRuntime) JuryRound(_ context.Context, id string, round uint8) (marketapi.RoundView, error) {
	r.t.Helper()
	require.Equal(r.t, r.job.ID, id)
	require.Equal(r.t, r.current.Round, round)
	return r.round, r.failure("round")
}

func (r *deskBoundaryRuntime) Seats(_ context.Context, id string, round uint8) ([]string, error) {
	r.t.Helper()
	require.Equal(r.t, r.job.ID, id)
	require.Equal(r.t, r.current.Round, round)
	return nil, r.failure("seats")
}

func (r *deskBoundaryRuntime) Address() (string, error) { return r.wallet, r.failure("wallet") }

func (r *deskBoundaryRuntime) WithBudget(ctx context.Context, scope string, limit *big.Int) context.Context {
	r.rewardScope, r.rewardLimit = scope, limit
	return context.WithValue(ctx, deskBoundaryBudgetKey{}, scope)
}

func (r *deskBoundaryRuntime) BestTickets(ctx context.Context, id string, round uint8, lock *big.Int, seats int) ([]uint64, error) {
	r.t.Helper()
	require.Equal(r.t, r.job.ID, id)
	require.Equal(r.t, r.job.ID, ctx.Value(deskBoundaryBudgetKey{}))
	require.Equal(r.t, r.current.Round, round)
	require.Equal(r.t, big.NewInt(220), lock)
	want := jurySize
	if round == 1 {
		want = appealSize
	}
	require.Equal(r.t, want, seats)
	return r.tickets, r.failure("tickets")
}

func (r *deskBoundaryRuntime) ClaimSeat(ctx context.Context, id string, ticket uint64) (string, error) {
	r.t.Helper()
	require.Equal(r.t, r.job.ID, id)
	require.Equal(r.t, id, ctx.Value(deskBoundaryBudgetKey{}))
	r.attempted = append(r.attempted, ticket)
	if err := r.reject[ticket]; err != nil {
		return "", err
	}
	r.seated = append(r.seated, ticket)
	return "test/seat", nil
}

func (r *deskBoundaryRuntime) RememberBonded(_ context.Context, id string, record json.RawMessage) error {
	r.t.Helper()
	require.Equal(r.t, r.job.ID, id)
	if err := r.failure("save journal"); err != nil {
		return err
	}
	r.records[id] = bytes.Clone(record)
	return nil
}

func (r *deskBoundaryRuntime) BondedJobs(context.Context) (map[string]json.RawMessage, error) {
	return r.records, r.failure("read journal")
}

func (r *deskBoundaryRuntime) RewardSpent(scope string) (*big.Int, error) {
	r.t.Helper()
	require.Equal(r.t, r.job.Run, scope)
	return new(big.Int), r.failure("spent")
}

func (r *deskBoundaryRuntime) Balance(context.Context) (*big.Int, error) {
	return big.NewInt(8_000_000_000_000_000_000), r.failure("balance")
}

func (r *deskBoundaryRuntime) Challenge(ctx context.Context, id string) (string, error) {
	r.t.Helper()
	require.Equal(r.t, r.job.ID, id)
	require.Equal(r.t, r.job.Run, ctx.Value(deskBoundaryBudgetKey{}))
	require.Contains(r.t, r.records, id, "the originating digest must be recoverable before sending the challenge")
	r.challenges = append(r.challenges, id)
	return "test/challenge", r.failure("send")
}

func (r *deskBoundaryRuntime) failure(step string) error {
	if r.failStep == step {
		return r.fault
	}
	return nil
}

func newDeskBoundaryRuntime(t *testing.T, status string) *deskBoundaryRuntime {
	t.Helper()
	later := uint64(time.Now().Add(time.Hour).Unix())
	return &deskBoundaryRuntime{
		t: t, job: marketapi.JobView{ID: memoryMiningJob, Run: "test/run", Status: status, RewardWei: big.NewInt(400), ExpiresAt: later},
		current: marketapi.CaseView{Fee: big.NewInt(20)}, round: marketapi.RoundView{ClaimEnd: later}, end: later,
		wallet: "juror/iris", fault: errors.New("marketplace fixture lost its read"),
		records: map[string]json.RawMessage{},
	}
}

func TestDeskClaimsOnlySeatedTickets(t *testing.T) {
	losing := errors.New("the competing ticket ranks higher")
	for _, tc := range []struct {
		name      string
		round     uint8
		refused   map[uint64]error
		want      []uint64
		wantError error
	}{
		{name: "seated after a refusal", refused: map[uint64]error{9: losing}, want: []uint64{3}},
		{name: "nothing seated", refused: map[uint64]error{9: losing, 3: losing}, wantError: losing},
		{name: "fresh appeal tickets", round: 1, want: []uint64{9, 3}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newDeskBoundaryRuntime(t, jobStatusDisputed)
			r.current.Phase, r.current.Round = marketapi.CaseClaiming, tc.round
			r.tickets, r.reject = []uint64{9, 3}, tc.refused
			var log bytes.Buffer
			d := &Desk{market: &marketplace{client: r}}
			seated, err := d.ClaimSeats(t.Context(), r.job.ID, zerolog.New(&log))
			if tc.wantError != nil {
				require.ErrorIs(t, err, tc.wantError)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tc.want, seated)
			require.Equal(t, tc.want, r.seated)
			require.Equal(t, r.tickets, r.attempted)
			if tc.refused != nil {
				require.Contains(t, log.String(), "ticket not seated")
				require.Contains(t, log.String(), losing.Error())
			}
		})
	}
}

func TestDeskClaimPreflightLeavesTicketsUntouched(t *testing.T) {
	for _, tc := range []struct {
		name           string
		failStep       string
		change         func(*deskBoundaryRuntime)
		wantDiagnostic string
	}{
		{name: "challenge read", failStep: "challenge end"},
		{name: "head read", failStep: "head"},
		{name: "case read", failStep: "case"},
		{name: "round read", failStep: "round"},
		{name: "seat read", failStep: "seats"},
		{name: "wallet read", failStep: "wallet"},
		{name: "ticket read", failStep: "tickets"},
		{name: "claim window closed", change: func(r *deskBoundaryRuntime) { r.round.ClaimEnd = 1 }, wantDiagnostic: "closed this step"},
		{name: "appellant excluded", change: func(r *deskBoundaryRuntime) {
			r.current.Round, r.current.Appellant = 1, "Juror/Iris"
		}, wantDiagnostic: appealBarredError},
		{name: "no winning tickets", change: func(r *deskBoundaryRuntime) { r.tickets = nil }, wantDiagnostic: noTicketsError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newDeskBoundaryRuntime(t, jobStatusDisputed)
			r.current.Phase, r.failStep, r.tickets = marketapi.CaseClaiming, tc.failStep, []uint64{9}
			if tc.change != nil {
				tc.change(r)
			}
			d := &Desk{market: &marketplace{client: r}}
			seated, err := d.ClaimSeats(t.Context(), r.job.ID, zerolog.Nop())
			if tc.wantDiagnostic != "" {
				require.ErrorContains(t, err, tc.wantDiagnostic)
			} else {
				require.ErrorIs(t, err, r.fault)
			}
			require.Nil(t, seated)
			require.Empty(t, r.attempted)
			require.Empty(t, r.seated)
		})
	}
}

func TestClientChallengeRequiresDurableEvidence(t *testing.T) {
	digest := [32]byte{0xa9}
	for _, tc := range []struct {
		name     string
		failStep string
		invalid  bool
		expired  bool
		wantSend bool
	}{
		{name: "journal unavailable", failStep: "read journal"},
		{name: "evidence cannot be saved", failStep: "save journal"},
		{name: "run spending unknown", failStep: "spent"},
		{name: "wallet balance unknown", failStep: "balance"},
		{name: "unverified send", failStep: "send", wantSend: true},
		{name: "bad digest", invalid: true},
		{name: "challenge ended", expired: true},
		{name: "saved and sent", wantSend: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newDeskBoundaryRuntime(t, jobStatusChallengeable)
			r.failStep = tc.failStep
			value := wireDigest(digest)
			if tc.invalid {
				value = "unparseable"
			}
			if tc.expired {
				r.end = 1
			}
			limit := big.NewInt(8_000_000_000_000_000_000)
			d := &Desk{market: &marketplace{client: r, rewardBudget: limit}}
			tx, err := d.Challenge(t.Context(), r.job.ID, value)
			switch {
			case tc.invalid:
				require.ErrorContains(t, err, "must be 32 bytes")
			case tc.expired:
				require.ErrorContains(t, err, r.job.ID)
			case tc.failStep != "":
				require.ErrorIs(t, err, r.fault)
			default:
				require.NoError(t, err)
				require.Equal(t, "test/challenge", tx)
			}
			if tc.invalid || tc.expired || tc.failStep == "read journal" || tc.failStep == "save journal" {
				require.Empty(t, r.records)
			} else {
				var record bondedRecord
				require.NoError(t, json.Unmarshal(r.records[r.job.ID], &record))
				require.NotNil(t, record.Challenged)
				require.Equal(t, digest, *record.Challenged)
			}
			if tc.wantSend {
				require.Equal(t, []string{r.job.ID}, r.challenges)
				require.Equal(t, r.job.Run, r.rewardScope)
				require.Equal(t, limit, r.rewardLimit)
			} else {
				require.Empty(t, r.challenges)
				require.Empty(t, tx)
			}
		})
	}
}
