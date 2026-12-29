// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !tinygo

package sonic

import (
	"encoding/json"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

func assertMarketplaceTokenRefusal[T any](t *testing.T, run func() (T, error)) {
	t.Helper()
	got, err := run()
	require.EqualError(t, err, invalidJobIDError)
	var zero T
	require.Equal(t, zero, got)
}

func TestMarketplaceJobTokensRefuseBeforeUsingTheClient(t *testing.T) {
	// No underlying Client is present. Every operation must reject the input
	// at the adapter boundary, before a journal or chain method is invoked.
	client := &runtimeClient{}
	ctx := t.Context()
	token := "not-a-job-id"
	for name, call := range map[string]func() (string, error){
		"accept":              func() (string, error) { return client.Accept(ctx, token, [32]byte{1}) },
		"announce inputs":     func() (string, error) { return client.AnnounceInputs(ctx, token, "location") },
		"appeal":              func() (string, error) { return client.Appeal(ctx, token) },
		"cancel":              func() (string, error) { return client.Cancel(ctx, token) },
		"challenge":           func() (string, error) { return client.Challenge(ctx, token) },
		"claim":               func() (string, error) { return client.Claim(ctx, token) },
		"claim seat":          func() (string, error) { return client.ClaimSeat(ctx, token, 1) },
		"close case":          func() (string, error) { return client.CloseCase(ctx, token) },
		"commit vote":         func() (string, error) { return client.CommitVote(ctx, token, 0, [32]byte{1}) },
		"confirm":             func() (string, error) { return client.Confirm(ctx, token, "miner") },
		"dispute":             func() (string, error) { return client.Dispute(ctx, token, "miner", [32]byte{1}) },
		"draw":                func() (string, error) { return client.Draw(ctx, token) },
		"escalate":            func() (string, error) { return client.Escalate(ctx, token) },
		"excuse failure":      func() (string, error) { return client.ExcuseFailure(ctx, token, "miner") },
		"expire":              func() (string, error) { return client.Expire(ctx, token) },
		"finalize":            func() (string, error) { return client.Finalize(ctx, token) },
		"record disagreement": func() (string, error) { return client.RecordDisagreement(ctx, token) },
		"report failure":      func() (string, error) { return client.ReportFailure(ctx, token, [32]byte{1}) },
		"resolve":             func() (string, error) { return client.Resolve(ctx, token) },
		"reveal vote":         func() (string, error) { return client.RevealVote(ctx, token) },
		"rule":                func() (string, error) { return client.Rule(ctx, token) },
		"seal":                func() (string, error) { return client.Seal(ctx, token) },
		"seat jury":           func() (string, error) { return client.SeatJury(ctx, token) },
		"timeout assignment":  func() (string, error) { return client.TimeoutAssignment(ctx, token, "miner") },
	} {
		t.Run(name, func(t *testing.T) { assertMarketplaceTokenRefusal(t, call) })
	}
	for name, call := range map[string]func() ([]string, error){
		"active miners":   func() ([]string, error) { return client.ActiveMiners(ctx, token) },
		"announcements":   func() ([]string, error) { return client.Announcements(ctx, token, 1, 2) },
		"matching miners": func() ([]string, error) { return client.MatchingMiners(ctx, token, [32]byte{1}) },
		"seats":           func() ([]string, error) { return client.Seats(ctx, token, 0) },
	} {
		t.Run(name, func(t *testing.T) { assertMarketplaceTokenRefusal(t, call) })
	}
	for name, call := range map[string]func() (uint64, error){
		"challenge end": func() (uint64, error) { return client.ChallengeEnd(ctx, token) },
		"created block": func() (uint64, error) { return client.CreatedBlock(ctx, token) },
		"fresh tickets": func() (uint64, error) { return client.FreshTickets(ctx, token, 0, "miner", big.NewInt(1)) },
	} {
		t.Run(name, func(t *testing.T) { assertMarketplaceTokenRefusal(t, call) })
	}
	for name, call := range map[string]func() (bool, error){
		"is acceptable":  func() (bool, error) { return client.IsAcceptable(ctx, token, [32]byte{1}) },
		"is disclosable": func() (bool, error) { return client.IsDisclosable(ctx, token) },
		"is funded":      func() (bool, error) { return client.IsFunded(ctx, token) },
	} {
		t.Run(name, func(t *testing.T) { assertMarketplaceTokenRefusal(t, call) })
	}
	for name, call := range map[string]func() error{
		"forget bonded":   func() error { return client.ForgetBonded(ctx, token) },
		"forget opened":   func() error { return client.ForgetOpened(ctx, token) },
		"forget reveal":   func() error { return client.ForgetReveal(ctx, token) },
		"forget vote":     func() error { return client.ForgetVote(ctx, token) },
		"remember bonded": func() error { return client.RememberBonded(ctx, token, json.RawMessage(`{}`)) },
	} {
		t.Run(name, func(t *testing.T) { require.EqualError(t, call(), invalidJobIDError) })
	}
	t.Run("update bonded", func(t *testing.T) {
		called := false
		err := client.UpdateBonded(ctx, token, func(json.RawMessage) (json.RawMessage, error) {
			called = true
			return nil, nil
		})
		require.EqualError(t, err, invalidJobIDError)
		require.False(t, called, "an invalid job token must not invoke its journal update")
	})
	t.Run("best tickets", func(t *testing.T) {
		assertMarketplaceTokenRefusal(t, func() ([]uint64, error) {
			return client.BestTickets(ctx, token, 0, big.NewInt(1), 1)
		})
	})
	t.Run("commitments", func(t *testing.T) {
		assertMarketplaceTokenRefusal(t, func() (int, error) { return client.Commitments(ctx, token) })
	})
	t.Run("contribution", func(t *testing.T) {
		assertMarketplaceTokenRefusal(t, func() (*big.Int, error) { return client.Contribution(ctx, token) })
	})
	t.Run("revealed votes", func(t *testing.T) {
		assertMarketplaceTokenRefusal(t, func() (map[uint8]map[string][32]byte, error) {
			return client.RevealedVotes(ctx, token, 1, 2)
		})
	})
}

func TestMarketplaceJobTokensReadTheSelectedJob(t *testing.T) {
	node, url := fakeChain(t)
	legacy, owner := fakeWallet(t, node, url, "TOKEN_READ")
	client := &runtimeClient{Client: legacy}
	ctx := t.Context()
	job, absent := common.HexToHash("0xa101"), common.HexToHash("0xa102")
	miners := []common.Address{common.HexToAddress("0xa201"), common.HexToAddress("0xa202")}
	node.AddJob(sonictest.JobOptions{ID: job, Client: owner, Miners: miners,
		Reward: (*hexutil.Big)(sonictest.Wei(2)), Status: sonictest.StatusOpen})

	active, err := client.ActiveMiners(ctx, job.Hex())
	require.NoError(t, err)
	require.Equal(t, []string{miners[0].Hex(), miners[1].Hex()}, active)
	active, err = client.ActiveMiners(ctx, absent.Hex())
	require.NoError(t, err)
	require.Empty(t, active)

	funded, err := client.IsFunded(ctx, job.Hex())
	require.NoError(t, err)
	require.True(t, funded)
	funded, err = client.IsFunded(ctx, absent.Hex())
	require.NoError(t, err)
	require.False(t, funded)
	require.Empty(t, node.Methods())
}

func TestMarketplaceJobTokensKeepEstimateRefusalsAndSuccessfulEffects(t *testing.T) {
	node, url := fakeChain(t)
	legacy, owner := fakeWallet(t, node, url, "TOKEN_EFFECT")
	client := &runtimeClient{Client: legacy}
	ctx := t.Context()
	open, held := common.HexToHash("0xa301"), common.HexToHash("0xa302")
	reward := (*hexutil.Big)(sonictest.Wei(2))
	node.AddJob(sonictest.JobOptions{ID: open, Client: owner, Reward: reward, Status: sonictest.StatusOpen})
	node.AddJob(sonictest.JobOptions{ID: held, Client: owner, Reward: reward, Status: sonictest.StatusSilenced, DisclosedAgo: 60})

	before, err := legacy.rpc.PendingNonceAt(ctx, owner)
	require.NoError(t, err)
	hash, err := client.Finalize(ctx, held.Hex())
	require.Empty(t, hash)
	require.ErrorIs(t, err, ErrRejectedEstimate)
	require.ErrorIs(t, err, marketplace.ErrRejectedEstimate)
	require.Equal(t, sonictest.StatusSilenced, node.Job(held).Status)
	hash, err = client.Cancel(ctx, held.Hex())
	require.Empty(t, hash)
	require.ErrorIs(t, err, ErrRejectedEstimate)
	require.ErrorIs(t, err, marketplace.ErrRejectedEstimate)
	require.Empty(t, node.Methods())
	after, err := legacy.rpc.PendingNonceAt(ctx, owner)
	require.NoError(t, err)
	require.Equal(t, before, after)

	hash, err = client.Cancel(ctx, open.Hex())
	require.NoError(t, err)
	require.NotEmpty(t, hash)
	require.Equal(t, sonictest.StatusCancelled, node.Job(open).Status)
	require.Equal(t, sonictest.StatusSilenced, node.Job(held).Status)

	node.Rewind(3601)
	hash, err = client.Finalize(ctx, held.Hex())
	require.NoError(t, err, "the challenge window has elapsed")
	require.NotEmpty(t, hash)
	require.Equal(t, sonictest.StatusExpired, node.Job(held).Status)
	require.Equal(t, []string{"market.cancel", "market.finalize"}, node.Methods())
}
