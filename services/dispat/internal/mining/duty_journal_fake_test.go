//go:build !tinygo && !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
)

// TestAnAnnouncementKeepsTheDeliveryJournaledSinceTheSweepRead pins the lost update behind a miner that never
// appealed its conviction: the duty sweep read the job's record, the miner's assignment then journaled its held
// delivery, and the sweep's announcement wrote back the record it had read, without the delivery. With no
// delivery journaled the sweep never appealed the conviction, nor delivered after a final payout.
func TestAnAnnouncementKeepsTheDeliveryJournaledSinceTheSweepRead(t *testing.T) {
	f := newBondedFake(t)
	market, miner := f.minerMarket("MINER", false)
	id := common.HexToHash("0x0f")
	disputedJob(t, f, id, common.HexToAddress("0xc1"), miner, common.HexToAddress("0x02"))
	job := Work{JobID: id.Hex()}
	require.NoError(t, rememberBonded(t.Context(), market, job))
	read, err := market.BondedRecords(t.Context())
	require.NoError(t, err)
	box := &mailbox{source: "https://example.invalid/project.git", artifacts: "https://example.invalid/artifacts.git"}
	require.NoError(t, rememberDelivery(t.Context(), market, box, job, "ref", [32]byte{1}, []byte("sealed")))
	d := newDuty(market, minerCapacity{}, &models.MinerConfig{}, zerolog.Nop())
	d.announce(t.Context(), id.Hex(), read[id.Hex()], zerolog.New(zerolog.NewTestWriter(t)))
	records, err := market.BondedRecords(t.Context())
	require.NoError(t, err)
	require.NotNil(t, records[id.Hex()].Delivery, "the delivery journaled after the sweep's read survives its announcement")
	require.True(t, records[id.Hex()].Announced)
	require.NoError(t, rememberBonded(t.Context(), market, job))
	records, err = market.BondedRecords(t.Context())
	require.NoError(t, err)
	require.NotNil(t, records[id.Hex()].Delivery, "journaling the job's offer again keeps its delivery")
	require.True(t, records[id.Hex()].Announced)
}
