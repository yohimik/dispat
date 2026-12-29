// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !tinygo

package sonic

import (
	"context"

	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

func (client *runtimeClient) CommissionTerms(ctx context.Context) (marketplace.CommissionTerms, error) {
	value, err := client.Client.CommissionBasisPoints(ctx)
	if err != nil {
		return marketplace.CommissionTerms{}, err
	}
	// The legacy escrow's COMMISSION_BPS is a share of the total.
	return marketplace.CommissionTerms{Kind: marketplace.CommissionPercentOfTotal, Value: value}, nil
}
