// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !tinygo

package sonic

import (
	"context"
	"errors"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

var errCommissionFixtureRead = errors.New("commission fixture is unavailable")

type legacyCommissionRPC struct {
	escrow   common.Address
	selector string
	value    *big.Int
}

func (fixture legacyCommissionRPC) Call(_ context.Context, args map[string]any, _ string) (hexutil.Bytes, error) {
	if args["to"] != fixture.escrow.Hex() || args["input"] != fixture.selector {
		return nil, errors.New("wrong escrow or legacy commission selector")
	}
	if fixture.value == nil {
		return nil, errCommissionFixtureRead
	}
	return common.LeftPadBytes(fixture.value.Bytes(), common.HashLength), nil
}

func TestMarketplaceCommissionTermsPreserveTheLegacyEscrowRead(t *testing.T) {
	const (
		baseUnitRadix              = 10
		legacyDeductionBasisPoints = 3500
		maximumAbsoluteFee         = "340282366920938463463374607431768211455"
	)
	maximum, ok := new(big.Int).SetString(maximumAbsoluteFee, baseUnitRadix)
	require.True(t, ok)
	for _, test := range []struct {
		name  string
		value *big.Int
	}{
		{name: "zero", value: new(big.Int)},
		{name: "deduction", value: big.NewInt(legacyDeductionBasisPoints)},
		{name: "full ABI precision", value: maximum},
		{name: "read error"},
	} {
		t.Run(test.name, func(t *testing.T) {
			escrow := common.Address{1}
			rewards := bindings.NewEscrow()
			fixture := legacyCommissionRPC{
				escrow: escrow, selector: hexutil.Encode(rewards.PackCOMMISSIONBPS()), value: test.value,
			}
			server := rpc.NewServer()
			t.Cleanup(server.Stop)
			require.NoError(t, server.RegisterName("eth", fixture))
			endpoint := ethclient.NewClient(rpc.DialInProc(server))
			t.Cleanup(endpoint.Close)
			client := &runtimeClient{Client: &Client{rpc: endpoint, escrow: escrow, rewards: rewards}}
			legacy, legacyErr := client.CommissionBasisPoints(t.Context())
			terms, err := client.CommissionTerms(t.Context())
			if test.value == nil {
				require.ErrorContains(t, legacyErr, errCommissionFixtureRead.Error())
				require.EqualError(t, err, legacyErr.Error())
				require.Equal(t, marketplace.CommissionTerms{}, terms)
				return
			}
			require.NoError(t, legacyErr)
			require.NoError(t, err)
			require.Equal(t, marketplace.CommissionPercentOfTotal, terms.Kind)
			require.NotNil(t, legacy)
			require.NotNil(t, terms.Value)
			require.NotSame(t, legacy, terms.Value)
			require.Zero(t, test.value.Cmp(terms.Value))
			require.Zero(t, legacy.Cmp(terms.Value))
		})
	}
}
