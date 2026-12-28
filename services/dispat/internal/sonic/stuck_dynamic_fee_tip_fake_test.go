//go:build !tinygo && !windows

package sonic

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

const dynamicSpikedTipWei = 15

func TestUnderpricedDynamicDepositIsReplacedWhenOnlyTipIsTooLow(t *testing.T) {
	s := newStuckSigner(t)
	c := s.machine(stuckFaultyEnv, big.NewInt(dynamicRepricedGasCeilingWei))
	old := queueDynamicDeposit(t, s, c)
	ctx := WithBudget(t.Context(), dynamicBudgetScope, sonictest.Wei(dynamicBudgetTokens))

	s.node.SetDynamicFees(big.NewInt(dynamicInitialBaseFeeWei), big.NewInt(dynamicSpikedTipWei))
	require.Positive(t, old.GasFeeCap().Cmp(big.NewInt(dynamicInitialBaseFeeWei+dynamicSpikedTipWei)))
	require.Negative(t, old.GasTipCap().Cmp(big.NewInt(dynamicSpikedTipWei)))
	seen, err := s.node.Submit(old)
	require.NoError(t, err)
	require.Equal(t, old.Hash(), seen)
	_, err = c.rpc.TransactionReceipt(ctx, seen)
	require.ErrorIs(t, err, ethereum.NotFound)

	hash, err := c.DepositStake(shortContext(t, ctx), sonictest.Wei(dynamicDepositTokens))
	require.NoError(t, err)
	require.NotEqual(t, old.Hash().Hex(), hash)
	next, _, err := c.rpc.TransactionByHash(ctx, common.HexToHash(hash))
	require.NoError(t, err)
	require.EqualValues(t, types.DynamicFeeTxType, next.Type())
	require.Equal(t, old.Nonce(), next.Nonce())
	require.Equal(t, big.NewInt(dynamicSpikedTipWei), next.GasTipCap())
	require.Equal(t, []string{dynamicDepositMethod}, s.node.Methods())
	require.Empty(t, journal(t, c))
}
