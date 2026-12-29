//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package sonic

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

func TestBestTicketsRefusesNonPositiveSeatLocks(t *testing.T) {
	m := newBondedMarket(t)
	ctx := t.Context()
	id := common.HexToHash("0x4a10")
	miners := []common.Address{common.HexToAddress("0x01"), common.HexToAddress("0x02")}
	for _, miner := range miners {
		m.node.Deposit(miner, sonictest.Wei(100))
	}
	m.node.AddJob(sonictest.JobOptions{
		ID: id, Client: m.clientAt, Miners: miners, Reward: (*hexutil.Big)(sonictest.Wei(10)),
		Status: sonictest.StatusChallengeable, Result: m.paid, DisclosedAgo: 60,
	})
	_, err := m.other.Challenge(ctx, id)
	require.NoError(t, err)
	m.node.Mine(6)
	_, err = m.juror.Draw(ctx, id)
	require.NoError(t, err)

	for _, tc := range []struct {
		name string
		lock *big.Int
	}{
		{name: "nil"},
		{name: "zero", lock: new(big.Int)},
		{name: "negative", lock: big.NewInt(-1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tickets, err := m.juror.BestTickets(t.Context(), id, 0, tc.lock, firstRoundSeats)
			require.ErrorContains(t, err, "seat lock must be positive")
			require.Empty(t, tickets)
		})
	}

	tickets, err := m.juror.BestTickets(ctx, id, 0, milli(5500), firstRoundSeats)
	require.NoError(t, err)
	require.Len(t, tickets, firstRoundSeats)
	_, err = m.juror.ClaimSeat(ctx, id, tickets[0])
	require.NoError(t, err)
	_, rounds := m.node.Case(id)
	require.Len(t, rounds[0], 1)
}
