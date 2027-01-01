//go:build !tinygo && !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package sonic

import (
	"errors"
	"testing"

	"github.com/ethereum/go-ethereum/core/types"
	"github.com/stretchr/testify/require"
)

type v1BroadcastTestRPCError struct {
	code int
	text string
}

func (e v1BroadcastTestRPCError) Error() string  { return e.text }
func (e v1BroadcastTestRPCError) ErrorCode() int { return e.code }

const v1BroadcastRefusalText = "Sonic V1 endpoint rejected transaction broadcast"

func TestBondedV1ClaimSurfacesExplicitBroadcastRefusals(t *testing.T) {
	for _, fixture := range []struct {
		name    string
		answer  error
		refused bool
	}{
		{"invalid RPC parameters", v1BroadcastTestRPCError{-32602, bondedV1TestPrivateError}, true},
		{"unsupported RPC method", v1BroadcastTestRPCError{-32601, bondedV1TestPrivateError}, true},
		{"invalid sender", v1BroadcastTestRPCError{-32000, "invalid sender: " + bondedV1TestPrivateError}, true},
		{"invalid chain ID", v1BroadcastTestRPCError{-32000, "invalid chain id"}, true},
		{"unsupported transaction type", v1BroadcastTestRPCError{-32000, "transaction type not supported"}, true},
		{"lost transport response", errors.New(bondedV1TestPrivateError), false},
		{"unaffordable at current balance", v1BroadcastTestRPCError{-32000, "insufficient funds for gas * price + value"}, false},
		{"already known", v1BroadcastTestRPCError{-32000, "already known"}, false},
		{"nonce may already be used", v1BroadcastTestRPCError{-32000, "nonce too low"}, false},
		{"fee may change", v1BroadcastTestRPCError{-32000, "replacement transaction underpriced"}, false},
		{"unrecognized RPC refusal", v1BroadcastTestRPCError{-32000, bondedV1TestPrivateError}, false},
		{"another RPC error code with matching text", v1BroadcastTestRPCError{-32603, "invalid sender"}, false},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			node := newBondedV1EvidenceNode(t)
			node.broadcastErr = fixture.answer
			request := node.request(false)
			claim, err := node.Claim(t.Context(), request)
			require.Error(t, err)
			require.Len(t, node.sent, 1)
			require.Equal(t, node.sent[0].Hash(), claim.Request.TxHash)
			require.Contains(t, err.Error(), claim.Request.TxHash.Hex())
			require.NotContains(t, err.Error(), bondedV1TestPrivateError)
			if fixture.refused {
				require.ErrorContains(t, err, v1BroadcastRefusalText)
				require.EqualError(t, errors.Unwrap(err), v1BroadcastRefusalText)
				require.NotErrorIs(t, err, errBondedV1Unconfirmed)
			} else {
				require.ErrorIs(t, err, errBondedV1Unconfirmed)
				require.NotContains(t, err.Error(), v1BroadcastRefusalText)
			}
			path, journal := bondedV1IntentCoveragePaths(t, node, request)
			guard := readBondedV1SpendingTestFile(t, journal.activePath)
			budget := bondedV1IntentCoverageBudget(path, request.Job.JobID)
			debit := readBondedV1SpendingTestFile(t, budget)
			retry, retryErr := node.Claim(t.Context(), request)
			require.Error(t, retryErr)
			require.Equal(t, err.Error(), retryErr.Error())
			require.Equal(t, claim.Request.TxHash, retry.Request.TxHash)
			require.Equal(t, 1, node.signed)
			require.Len(t, node.sent, 2)
			require.Equal(t, node.sent[0].Hash(), node.sent[1].Hash())
			require.Equal(t, guard, readBondedV1SpendingTestFile(t, journal.activePath))
			require.Equal(t, debit, readBondedV1SpendingTestFile(t, budget))
		})
	}
}

func TestBondedV1NoncePassRetainsExplicitlyRejectedCandidate(t *testing.T) {
	fixture := newV1NonceTest(t)
	fixture.node.broadcastErr = v1BroadcastTestRPCError{-32602, bondedV1TestPrivateError}
	guard := readBondedV1SpendingTestFile(t, fixture.journal.activePath)
	result, err := fixture.node.advanceBondedV1Nonce(t.Context(), fixture.send, fixture.inputs)
	require.ErrorContains(t, err, v1BroadcastRefusalText)
	require.EqualError(t, errors.Unwrap(err), v1BroadcastRefusalText)
	require.NotErrorIs(t, err, errBondedV1Unconfirmed)
	require.Contains(t, err.Error(), fixture.next.Hash().Hex())
	require.NotContains(t, err.Error(), bondedV1TestPrivateError)
	require.Empty(t, result)
	state := fixture.state(t)
	require.Len(t, state.Candidates, 1)
	require.True(t, state.Candidates[0].Reserved)
	require.Equal(t, fixture.node.bondedDeploymentTestReaderV1.checkpoint, state.Candidates[0].AttemptHead)
	fixture.assertDebit(t)
	result, err = fixture.node.advanceBondedV1Nonce(t.Context(), fixture.send, fixture.inputs)
	require.ErrorIs(t, err, errBondedV1Unconfirmed)
	require.Empty(t, result)
	require.Equal(t, state, fixture.state(t))
	require.Len(t, fixture.node.sent, 2, "the latest checkpoint already has an attempted broadcast")
	require.Equal(t, guard, readBondedV1SpendingTestFile(t, fixture.journal.activePath))
	fixture.assertDebit(t)

	receipt := fixture.node.include(fixture.original, bondedV1TestConfirmed, types.ReceiptStatusSuccessful)
	result, err = fixture.node.advanceBondedV1Nonce(t.Context(), fixture.send, fixture.inputs)
	require.NoError(t, err)
	require.Equal(t, fixture.original.Hash(), result.Winner)
	require.Equal(t, &bondedV1ReceiptPosition{receipt.BlockHash, receipt.BlockNumber.Uint64(),
		receipt.TransactionIndex, types.ReceiptStatusSuccessful}, result.Receipt)
	require.Equal(t, result, fixture.state(t).Outcome)
	require.Len(t, fixture.node.sent, 2)
}
