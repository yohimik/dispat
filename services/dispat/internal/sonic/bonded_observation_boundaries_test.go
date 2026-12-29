//go:build !tinygo && !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package sonic

import (
	"context"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

type observationBoundaryRPC struct {
	logs    []types.Log
	headErr error
	logErr  error
}

func (r *observationBoundaryRPC) GetBlockByNumber(string, bool) (*types.Header, error) {
	if r.headErr != nil {
		return nil, r.headErr
	}
	return &types.Header{Number: big.NewInt(100), Difficulty: big.NewInt(1)}, nil
}

func (r *observationBoundaryRPC) GetLogs(map[string]any) ([]types.Log, error) {
	return r.logs, r.logErr
}

func newObservationBoundaryClient(t *testing.T, service *observationBoundaryRPC) *Client {
	t.Helper()
	server := rpc.NewServer()
	t.Cleanup(server.Stop)
	require.NoError(t, server.RegisterName("eth", service))
	client := ethclient.NewClient(rpc.DialInProc(server))
	t.Cleanup(client.Close)
	return &Client{
		cfg: Config{JournalDir: filepath.Join(t.TempDir(), "journal"), Log: zerolog.Nop()}, rpc: client, chainID: big.NewInt(146),
		stake: common.Address{0x21}, jury: common.Address{0x22}, vault: bindings.NewStake(), court: bindings.NewJury(),
	}
}

func TestBondedScansRejectMalformedEventsWithoutCommittingTheirPage(t *testing.T) {
	stake, err := bindings.StakeMetaData.ParseABI()
	require.NoError(t, err)
	jury, err := bindings.JuryMetaData.ParseABI()
	require.NoError(t, err)
	for _, tc := range []struct {
		name       string
		isPool     bool
		event      common.Hash
		eventBlock uint64
	}{
		{name: "confirmed stake change", isPool: true, event: stake.Events[bindings.StakeJurorBondedEventName].ID, eventBlock: 17},
		{name: "recent stake change", isPool: true, event: stake.Events[bindings.StakeJurorBondedEventName].ID, eventBlock: 99},
		{name: "confirmed seat", event: jury.Events[bindings.JuryJurorDrawnEventName].ID, eventBlock: 17},
		{name: "recent seat", event: jury.Events[bindings.JuryJurorDrawnEventName].ID, eventBlock: 99},
		{name: "confirmed vote", event: jury.Events[bindings.JuryVoteRevealedEventName].ID, eventBlock: 17},
		{name: "recent vote", event: jury.Events[bindings.JuryVoteRevealedEventName].ID, eventBlock: 99},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rpc := &observationBoundaryRPC{}
			client := newObservationBoundaryClient(t, rpc)
			address, suffix := client.jury, ".turnout"
			if tc.isPool {
				address, suffix = client.stake, ".pool"
			}
			path, err := client.journalPath(client.scanCursorName(address.Hex(), suffix))
			require.NoError(t, err)
			wallet := common.Address{0x42}.Hex()
			job := [32]byte{0xd2}
			var before []byte
			if tc.isPool {
				before = writeJournalBoundaryValue(t, path, jurorPool{Next: 12, IsStartKnown: true, Bonds: map[string]*big.Int{wallet: big.NewInt(90)}})
			} else {
				before = writeJournalBoundaryValue(t, path, turnoutCursor{
					Next: 12, IsStartKnown: true, Seated: map[string][]string{},
					Rounds: []RoundTurnout{{JobID: job, Round: 1, Seats: 5, Voted: 3, RevealEnd: 45}},
				})
			}
			rpc.logs = []types.Log{{Address: address, Topics: []common.Hash{tc.event}, BlockNumber: tc.eventBlock}}
			ctx := t.Context()
			if tc.isPool {
				pool, err := client.JurorPool(ctx)
				require.Error(t, err)
				require.Nil(t, pool)
			} else {
				rounds, err := client.Turnout(ctx)
				require.Error(t, err)
				require.Nil(t, rounds)
			}
			if tc.eventBlock < 36 {
				requireJournalBoundaryValue(t, path, before)
			}
			rpc.logs = nil
			if tc.isPool {
				pool, err := client.JurorPool(ctx)
				require.NoError(t, err)
				require.Equal(t, map[string]*big.Int{wallet: big.NewInt(90)}, pool)
			} else {
				rounds, err := client.Turnout(ctx)
				require.NoError(t, err)
				require.Equal(t, []RoundTurnout{{JobID: job, Round: 1, Seats: 5, Voted: 3, RevealEnd: 45}}, rounds)
			}
		})
	}
}

func TestBondedScansKeepTheirCursorOnUnavailableState(t *testing.T) {
	for _, stage := range []string{"directory", "cursor", "head", "events"} {
		t.Run(stage, func(t *testing.T) {
			endpointErr := errors.New("observation endpoint offline")
			service := &observationBoundaryRPC{}
			client := newObservationBoundaryClient(t, service)
			for _, scan := range []struct {
				address common.Address
				suffix  string
				run     func(context.Context) error
			}{
				{client.stake, ".pool", func(ctx context.Context) error {
					pool, err := client.JurorPool(ctx)
					require.Nil(t, pool)
					return err
				}},
				{client.jury, ".turnout", func(ctx context.Context) error {
					rounds, err := client.Turnout(ctx)
					require.Nil(t, rounds)
					return err
				}},
			} {
				path, err := client.journalPath(client.scanCursorName(scan.address.Hex(), scan.suffix))
				require.NoError(t, err)
				if stage == "directory" {
					original := client.cfg.JournalDir
					client.cfg.JournalDir = filepath.Join(original, "not-a-directory")
					require.NoError(t, os.WriteFile(client.cfg.JournalDir, nil, 0600))
					require.Error(t, scan.run(t.Context()))
					client.cfg.JournalDir = original
					require.NoError(t, os.Remove(filepath.Join(original, "not-a-directory")))
					require.NoFileExists(t, path)
					continue
				}
				if stage == "cursor" {
					bad := []byte("broken cursor")
					require.NoError(t, os.WriteFile(path, bad, 0600))
					require.ErrorContains(t, scan.run(t.Context()), cursorUnavailableError)
					requireJournalBoundaryValue(t, path, bad)
					continue
				}
				state := struct {
					Next         uint64
					IsStartKnown bool
					Seated       map[string][]string
					Bonds        map[string]*big.Int
				}{Next: 8, IsStartKnown: true, Seated: map[string][]string{}, Bonds: map[string]*big.Int{}}
				before := writeJournalBoundaryValue(t, path, state)
				if stage == "head" {
					service.headErr = endpointErr
				} else {
					service.logErr = endpointErr
				}
				require.ErrorContains(t, scan.run(t.Context()), endpointErr.Error())
				requireJournalBoundaryValue(t, path, before)
			}
		})
	}
}
