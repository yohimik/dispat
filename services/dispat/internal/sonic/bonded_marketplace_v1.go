// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !tinygo

package sonic

import (
	"context"
	"fmt"
	"math/big"

	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

type bondedV1Factory struct {
	MarketplaceFactory
	backend    bondedV1Backend
	client     *Client
	registry   BondedV1Registry
	deployment marketplace.DeploymentRef
}

var _ marketplace.Factoryx = bondedV1Factory{}
var _ marketplace.BondedV1Factoryx = bondedV1Factory{}
var _ marketplace.BondedV1x = (*BondedV1Adapter)(nil)

func (f bondedV1Factory) ConnectBondedV1(ctx context.Context, deployment marketplace.DeploymentRef) (marketplace.BondedV1x, error) {
	if deployment != f.deployment || f.client == nil || f.client.chainID == nil ||
		deployment.Network != (marketplace.NetworkRef{Backend: "sonic", Token: f.client.chainID.String()}) ||
		deployment.Token != f.client.market.Hex() {
		return nil, fmt.Errorf("%w: V1 factory refused deployment %v", errBondedV1Selection, deployment)
	}
	var adapter *BondedV1Adapter
	var err error
	if f.backend != nil {
		adapter, err = newBondedV1Adapter(ctx, f.client, f.registry, f.backend)
	} else {
		adapter, err = NewBondedV1Adapter(ctx, f.client, f.registry)
	}
	if err != nil {
		return nil, err
	}
	return adapter, nil
}

func (a *BondedV1Adapter) CommissionTerms(ctx context.Context) (marketplace.CommissionTerms, error) {
	if _, err := a.checkpoint(ctx); err != nil {
		return marketplace.CommissionTerms{}, err
	}
	return bondedV1CommissionTerms(a.approved.terms.commissionKind, a.approved.terms.commissionValue)
}

const (
	bondedV1ShareBasisPoints           = 10_000
	bondedV1MaximumRelativeBasisPoints = 100_000
	bondedV1AbsoluteBits               = 128
)

func bondedV1CommissionTerms(kind uint8, value *big.Int) (marketplace.CommissionTerms, error) {
	var terms marketplace.CommissionTerms
	switch kind {
	case 0:
		if value == nil || value.Sign() < 0 || value.Cmp(big.NewInt(bondedV1ShareBasisPoints)) > 0 {
			return marketplace.CommissionTerms{}, fmt.Errorf("Sonic escrow commission of %s basis points is outside 0 to 10000, the whole reward", fmt.Sprint(value))
		}
		terms.Kind = marketplace.CommissionPercentOfTotal
	case 1:
		if value == nil || value.Sign() <= 0 || value.Cmp(big.NewInt(bondedV1MaximumRelativeBasisPoints)) > 0 {
			return marketplace.CommissionTerms{}, fmt.Errorf("Sonic escrow's relative commission of %s basis points is outside 1 to 100000", fmt.Sprint(value))
		}
		terms.Kind = marketplace.CommissionExtraRelative
	case 2:
		if value == nil || value.Sign() <= 0 || value.BitLen() > bondedV1AbsoluteBits {
			return marketplace.CommissionTerms{}, fmt.Errorf("Sonic escrow's absolute commission of %s wei is outside 1 wei to 2^128 - 1", fmt.Sprint(value))
		}
		terms.Kind = marketplace.CommissionExtraAbsolute
	default:
		return marketplace.CommissionTerms{}, fmt.Errorf("Sonic escrow charges commission kind %d, which this build does not compute with", kind)
	}
	terms.Value = new(big.Int).Set(value)
	return terms, nil
}
