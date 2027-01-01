//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package sonic

import (
	"context"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/core/types"
	"github.com/stretchr/testify/require"
)

// Record reads of the latest header without changing confirmed receipt evidence.
type v1ActivationClockReader struct {
	*bondedV1EvidenceNode
	observedLatest bool
	changeLatest   bool
}

func (r *v1ActivationClockReader) HeaderByNumber(ctx context.Context, number *big.Int) (*types.Header, error) {
	if number == nil {
		number = new(big.Int).SetUint64(r.head)
	}
	if number.IsUint64() && number.Uint64() == r.head {
		if r.observedLatest && r.changeLatest {
			header := types.CopyHeader(r.headers[r.head])
			header.Time++
			return header, nil
		}
		r.observedLatest = true
	}
	return r.bondedV1EvidenceNode.HeaderByNumber(ctx, number)
}

type v1ActivationClockSource interface {
	LatestActivationHead(context.Context, BondedV1Checkpoint) (BondedV1Checkpoint, error)
}

func prepareV1ActivationClock(t *testing.T) (*bondedV1EvidenceNode, BondedV1Activation, *v1ActivationClockReader) {
	t.Helper()
	node := newBondedV1EvidenceNode(t)
	claim := node.request(false)
	claim = node.reserveClaim(claim, node.sign(node.miner, 1, node.market.PackClaimBonded(node.job.JobID, claim.Proposal, false)))
	ready := node.provisionalReadiness(claim)
	activation := node.sign(node.miner, 2, node.market.PackActivateBonded(node.job.JobID, ready.contractTuple(), ready.Signature))
	node.includeActivation(activation)
	const commitmentSeconds = 5
	latest := node.phase.Deadline - node.jobData.Spec.Timeout - commitmentSeconds
	node.headers[node.head] = &types.Header{Number: new(big.Int).SetUint64(node.head), Time: latest}
	reader := &v1ActivationClockReader{bondedV1EvidenceNode: node}
	node.backend = reader

	proof, err := node.VerifyActivation(t.Context(), ready, activation.Hash())
	require.NoError(t, err)
	return node, proof, reader
}

func TestBondedV1ActivationProofObservesCurrentChainClockSeparately(t *testing.T) {
	node, proof, reader := prepareV1ActivationClock(t)
	const commitmentSeconds = 5
	latest := node.headers[node.head].Time
	require.Equal(t, uint64(bondedV1EvidenceTime), proof.Checkpoint.Timestamp)
	require.Equal(t, uint64(commitmentSeconds), proof.Admission.CommitmentSeconds)
	require.Greater(t, latest, proof.Checkpoint.Timestamp)
	require.Equal(t, proof.Admission.TimeoutSeconds+proof.Admission.CommitmentSeconds, proof.Deadline-latest)
	if clock, ok := any(node.BondedV1Adapter).(v1ActivationClockSource); ok {
		observation, err := clock.LatestActivationHead(t.Context(), proof.Checkpoint)
		require.NoError(t, err)
		require.Equal(t, uint64(node.head), observation.BlockNumber)
		require.Equal(t, node.headers[node.head].Hash(), observation.BlockHash)
		require.Equal(t, latest, observation.Timestamp)
	}
	require.True(t, reader.observedLatest, "reading the head number alone provides no timestamp for the command budget")
	require.Empty(t, node.sent)
}

func TestBondedV1ActivationClockRefusesUnreliableHeads(t *testing.T) {
	for _, fixture := range []struct {
		name   string
		change func(*v1ActivationClockReader, BondedV1Checkpoint)
	}{
		{"missing latest header", func(r *v1ActivationClockReader, _ BondedV1Checkpoint) { delete(r.headers, r.head) }},
		{"latest number below checkpoint", func(r *v1ActivationClockReader, at BondedV1Checkpoint) { r.head = at.BlockNumber - 1 }},
		{"latest timestamp below checkpoint", func(r *v1ActivationClockReader, at BondedV1Checkpoint) { r.headers[r.head].Time = at.Timestamp - 1 }},
		{"confirmed checkpoint changed", func(r *v1ActivationClockReader, at BondedV1Checkpoint) { r.headers[at.BlockNumber].Time++ }},
		{"latest header changed", func(r *v1ActivationClockReader, _ BondedV1Checkpoint) { r.changeLatest = true }},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			node, proof, reader := prepareV1ActivationClock(t)
			fixture.change(reader, proof.Checkpoint)
			clock, ok := any(node.BondedV1Adapter).(v1ActivationClockSource)
			require.True(t, ok)
			observation, err := clock.LatestActivationHead(t.Context(), proof.Checkpoint)
			require.ErrorIs(t, err, errBondedDeploymentCanonicalV1)
			require.Empty(t, observation)
			require.Empty(t, node.sent)
		})
	}
}
