// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !tinygo && !windows

package mining

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

const revealRestartEndpointEnv = "FAKE_SONIC_REVEAL_RESTART_RPC"

type revealRestartFixture struct {
	job             *raceJob
	config          *models.MinerConfig
	miner           *marketplace
	wallet          common.Address
	dropCommit      atomic.Bool
	changeOnReread  atomic.Bool
	assignmentReads atomic.Int32
	captured        chan *types.Transaction
}

func newRevealRestartFixture(t *testing.T) *revealRestartFixture {
	t.Helper()
	job := newRaceJob(t, 1)
	config, wallet := job.f.minerConfig("REVEAL_RESTART")
	fixture := &revealRestartFixture{job: job, config: config, wallet: wallet, captured: make(chan *types.Transaction, 1)}
	handler, err := job.f.node.Handler()
	require.NoError(t, err)
	metadata, err := bindings.MarketplaceMetaData.ParseABI()
	require.NoError(t, err)
	commit := metadata.Methods["commitResult"].ID
	assignment := metadata.Methods["getAssignment"].ID
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		raw, err := io.ReadAll(request.Body)
		if err != nil {
			http.Error(response, "cannot read fixture request", http.StatusBadRequest)
			return
		}
		var call struct {
			Method string
			Params []json.RawMessage
		}
		if json.Unmarshal(raw, &call) == nil && len(call.Params) != 0 {
			switch call.Method {
			case sendRawTransactionMethod:
				from, data, ok := decodeTransactionCall(call.Method, call.Params)
				if ok && from == wallet && bytes.HasPrefix(data, commit) && fixture.dropCommit.Swap(false) {
					var encoded hexutil.Bytes
					tx := new(types.Transaction)
					if json.Unmarshal(call.Params[0], &encoded) != nil || tx.UnmarshalBinary(encoded) != nil {
						http.Error(response, "invalid signed fixture transaction", http.StatusBadRequest)
						return
					}
					fixture.captured <- tx
					http.Error(response, "commit broadcast interrupted", http.StatusBadGateway)
					return
				}
			case "eth_call":
				var args struct{ Input, Data hexutil.Bytes }
				if json.Unmarshal(call.Params[0], &args) == nil &&
					(bytes.HasPrefix(args.Input, assignment) || bytes.HasPrefix(args.Data, assignment)) {
					if fixture.assignmentReads.Add(1) == 2 && fixture.changeOnReread.Load() {
						job.f.node.Answer(sonictest.MarketAddress, "getAssignment",
							bindings.DispatVerificationAssignment{Phase: uint8(sonic.PhaseCommitted), Commitment: [32]byte{1}})
					}
				}
			}
		}
		request.Body = io.NopCloser(bytes.NewReader(raw))
		handler.ServeHTTP(response, request)
	}))
	t.Cleanup(server.Close)
	t.Setenv(revealRestartEndpointEnv, server.URL)
	config.Sonic.RPCEnv = revealRestartEndpointEnv
	chain, err := MinerChain(t.Context(), config, zerolog.Nop(), sonic.MarketplaceFactory{})
	require.NoError(t, err)
	t.Cleanup(chain.Close)
	fixture.miner = chain.(*marketplace)
	require.NoError(t, fixture.miner.Claim(t.Context(), job.id.Hex()))
	require.NoError(t, job.client.Confirm(t.Context(), job.id.Hex(), wallet.Hex()))
	return fixture
}

func TestComposedSonicStartupPreservesSignedAndCanonicalReveal(t *testing.T) {
	fixture := newRevealRestartFixture(t)
	ctx := t.Context()
	id := fixture.job.id.Hex()
	original := marketapi.PendingResult{JobID: id, Digest: common.HexToHash("0xa601"), Salt: common.HexToHash("0xa602")}
	fixture.dropCommit.Store(true)
	hash, err := fixture.miner.client.CommitResult(ctx, original)
	require.ErrorContains(t, err, "unresolved")
	require.Len(t, fixture.captured, 1)
	signed := <-fixture.captured
	require.Equal(t, signed.Hash().Hex(), hash)

	fixture.assignmentReads.Store(0)
	require.NoError(t, resumeReveals(ctx, fixture.config, zerolog.Nop(), sonic.MarketplaceFactory{}))
	require.EqualValues(t, 1, fixture.assignmentReads.Load(), "pending work stops before a second assignment read")
	waiting, err := fixture.miner.client.PendingReveals(ctx)
	require.NoError(t, err)
	require.Equal(t, []marketapi.PendingResult{original}, waiting)

	_, err = fixture.job.f.node.Submit(signed)
	require.NoError(t, err)
	later := marketapi.PendingResult{JobID: id, Digest: common.HexToHash("0xa603"), Salt: common.HexToHash("0xa604")}
	_, err = fixture.miner.client.CommitResult(ctx, later)
	require.ErrorIs(t, err, marketapi.ErrRejectedEstimate)
	require.NoError(t, resumeReveals(ctx, fixture.config, zerolog.Nop(), sonic.MarketplaceFactory{}))
	assignment, err := fixture.miner.client.Assignment(ctx, id, fixture.wallet.Hex())
	require.NoError(t, err)
	require.Equal(t, marketapi.PhaseRevealed, assignment.Phase)
	require.Equal(t, original.Digest, assignment.Digest, "startup discloses the older opening whose commitment landed")
	waiting, err = fixture.miner.client.PendingReveals(ctx)
	require.NoError(t, err)
	require.Empty(t, waiting)
}

func TestComposedSonicStartupChecksTheAssignmentAgainBeforeDiscarding(t *testing.T) {
	for _, test := range []struct {
		name      string
		isChanged bool
	}{
		{name: "assignment changes under cleanup", isChanged: true},
		{name: "assignment remains executing"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newRevealRestartFixture(t)
			ctx := t.Context()
			id := fixture.job.id.Hex()
			opening := marketapi.PendingResult{JobID: id, Digest: common.HexToHash("0xa605"), Salt: common.HexToHash("0xa606")}
			fixture.job.f.node.Fail("market.commitResult")
			hash, err := fixture.miner.client.CommitResult(ctx, opening)
			require.ErrorIs(t, err, marketapi.ErrRejectedEstimate)
			require.Empty(t, hash)
			fixture.job.f.node.Fail("")
			before, err := fixture.miner.client.PendingReveals(ctx)
			require.NoError(t, err)
			require.Equal(t, []marketapi.PendingResult{opening}, before)

			fixture.assignmentReads.Store(0)
			fixture.changeOnReread.Store(test.isChanged)
			require.NoError(t, resumeReveals(ctx, fixture.config, zerolog.Nop(), sonic.MarketplaceFactory{}))
			require.EqualValues(t, 2, fixture.assignmentReads.Load(), "cleanup must read the assignment again while holding the preparation lock")
			after, err := fixture.miner.client.PendingReveals(ctx)
			require.NoError(t, err)
			if test.isChanged {
				require.Equal(t, []marketapi.PendingResult{opening}, after)
			} else {
				require.Empty(t, after)
			}
		})
	}
}
