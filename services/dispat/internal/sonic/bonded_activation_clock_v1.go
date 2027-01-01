//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package sonic

import (
	"context"
	"fmt"

	"github.com/ethereum/go-ethereum/common"
)

// LatestActivationHead supplies a time bound for a separately confirmed
// activation. It does not authenticate any assignment state at the head.
func (a *BondedV1Adapter) LatestActivationHead(ctx context.Context, confirmed BondedV1Checkpoint) (BondedV1Checkpoint, error) {
	if confirmed.BlockHash == (common.Hash{}) {
		return BondedV1Checkpoint{}, fmt.Errorf("%w: activation clock needs a confirmed block", errBondedDeploymentCanonicalV1)
	}
	number, err := a.backend.BlockNumber(ctx)
	if err != nil {
		return BondedV1Checkpoint{}, bondedDeploymentReadErrorV1("activation clock head", err)
	}
	if number < confirmed.BlockNumber {
		return BondedV1Checkpoint{}, fmt.Errorf("%w: activation clock head precedes the confirmed block", errBondedDeploymentCanonicalV1)
	}
	head, err := readBondedHeaderV1(ctx, a.backend, number)
	if err != nil {
		return BondedV1Checkpoint{}, err
	}
	checkpoint, err := a.checkpointHeader(ctx, confirmed)
	if err != nil {
		return BondedV1Checkpoint{}, err
	}
	if checkpoint.Time != confirmed.Timestamp || head.Time < checkpoint.Time {
		return BondedV1Checkpoint{}, fmt.Errorf("%w: activation clock timestamps are inconsistent", errBondedDeploymentCanonicalV1)
	}
	latest := BondedV1Checkpoint{BlockNumber: number, BlockHash: head.Hash(), Timestamp: head.Time}
	if _, err := a.checkpointHeader(ctx, latest); err != nil {
		return BondedV1Checkpoint{}, err
	}
	return latest, nil
}
