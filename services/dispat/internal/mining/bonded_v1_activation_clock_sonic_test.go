//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package mining

import (
	"context"

	"github.com/yohimik/dispat/services/dispat/internal/sonic"
)

// The original exchange fixture models a zero interval between the confirmed
// observation and its latest clock. Stale and invalid clocks have separate fixtures.
func (*v1ExchangeChainFixture) latestActivationHead(_ context.Context, proof v1Activation) (v1Checkpoint, error) {
	return proof.Head, nil
}

func (c v1SonicChain) latestActivationHead(ctx context.Context, proof v1Activation) (v1Checkpoint, error) {
	reader, ok := c.adapter.(interface {
		LatestActivationHead(context.Context, sonic.BondedV1Checkpoint) (sonic.BondedV1Checkpoint, error)
	})
	if !ok {
		return v1Checkpoint{}, errV1Unavailable
	}
	latest, err := reader.LatestActivationHead(ctx, sonic.BondedV1Checkpoint{
		BlockNumber: proof.Head.Number, BlockHash: proof.Head.Hash, Timestamp: proof.Head.Time,
	})
	return v1CheckpointFromSonic(latest), err
}

func (s v1LocalSonic) LatestActivationHead(ctx context.Context, at sonic.BondedV1Checkpoint) (sonic.BondedV1Checkpoint, error) {
	latest, err := s.chain.latestActivationHead(ctx, v1Activation{Head: v1CheckpointFromSonic(at)})
	return sonic.BondedV1Checkpoint{BlockNumber: latest.Number, BlockHash: latest.Hash, Timestamp: latest.Time}, err
}
