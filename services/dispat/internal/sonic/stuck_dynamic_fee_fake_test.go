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

const (
	dynamicInitialBaseFeeWei     = 10
	dynamicSpikedBaseFeeWei      = 25
	dynamicMarketTipWei          = 10
	dynamicInitialFeeCapWei      = 30
	dynamicReplacementFeeCapWei  = 60
	dynamicReplacementTipWei     = 12
	dynamicDepositTokens         = 2
	dynamicBudgetTokens          = 3
	dynamicDepositMethod         = "stake.deposit"
	dynamicBudgetScope           = "dynamic-deposit"
	dynamicInitialGasCeilingWei  = stuckGasLimit * dynamicInitialFeeCapWei
	dynamicRepricedGasCeilingWei = stuckGasLimit * dynamicReplacementFeeCapWei
)

func TestUnderpricedDynamicDepositIsReplacedAndChargedOnce(t *testing.T) {
	s := newStuckSigner(t)
	c := s.machine(stuckFaultyEnv, big.NewInt(dynamicRepricedGasCeilingWei))
	old := queueDynamicDeposit(t, s, c)
	ctx := WithBudget(t.Context(), dynamicBudgetScope, sonictest.Wei(dynamicBudgetTokens))

	hash, err := c.DepositStake(ctx, sonictest.Wei(dynamicDepositTokens))
	require.NoError(t, err)
	require.NotEqual(t, old.Hash().Hex(), hash)

	next, _, err := c.rpc.TransactionByHash(ctx, common.HexToHash(hash))
	require.NoError(t, err)
	require.EqualValues(t, types.DynamicFeeTxType, next.Type())
	require.Equal(t, old.ChainId(), next.ChainId())
	require.Equal(t, old.Nonce(), next.Nonce())
	require.Equal(t, old.To(), next.To())
	require.Equal(t, old.Value(), next.Value())
	require.Equal(t, old.Data(), next.Data())
	require.Equal(t, old.Gas(), next.Gas())
	require.Equal(t, big.NewInt(dynamicReplacementFeeCapWei), next.GasFeeCap())
	require.Equal(t, big.NewInt(dynamicReplacementTipWei), next.GasTipCap())

	receipt, err := c.rpc.TransactionReceipt(ctx, next.Hash())
	require.NoError(t, err)
	require.Equal(t, next.Hash(), receipt.TxHash)
	require.EqualValues(t, types.ReceiptStatusSuccessful, receipt.Status)
	_, err = c.rpc.TransactionReceipt(ctx, old.Hash())
	require.ErrorIs(t, err, ethereum.NotFound)
	_, _, err = c.rpc.TransactionByHash(ctx, old.Hash())
	require.ErrorIs(t, err, ethereum.NotFound)
	_, err = s.node.Submit(old)
	require.ErrorContains(t, err, "nonce too low")
	require.Equal(t, []string{dynamicDepositMethod}, s.node.Methods())
	require.Equal(t, sonictest.Wei(dynamicDepositTokens), (*big.Int)(s.node.Stake(s.address).Free))
	require.Empty(t, journal(t, c))

	spent, err := c.RewardSpent(dynamicBudgetScope)
	require.NoError(t, err)
	require.Equal(t, sonictest.Wei(dynamicDepositTokens), spent)
	require.Equal(t, big.NewInt(dynamicRepricedGasCeilingWei), budgetGas(t, c))
}

func TestUnderpricedDynamicDepositStaysPendingWhenGasCeilingPreventsBump(t *testing.T) {
	s := newStuckSigner(t)
	c := s.machine(stuckFaultyEnv, big.NewInt(dynamicInitialGasCeilingWei))
	old := queueDynamicDeposit(t, s, c)
	ctx := WithBudget(t.Context(), dynamicBudgetScope, sonictest.Wei(dynamicBudgetTokens))
	broadcasts := s.faults.Calls(sendRawMethod)
	log := logTo(c)

	hash, err := c.SetJurorBond(ctx, sonictest.Wei(dynamicDepositTokens))
	require.ErrorIs(t, err, ErrPendingTransaction)
	require.Empty(t, hash)
	require.Contains(t, log.String(), unaffordableMessage)
	require.Equal(t, broadcasts, s.faults.Calls(sendRawMethod))
	require.Equal(t, old.Hash(), readTransaction(t, pendingFile(t, c)).Hash())
	require.Len(t, journal(t, c), 1)
	require.Empty(t, s.node.Methods())
	require.Equal(t, big.NewInt(dynamicInitialGasCeilingWei), budgetGas(t, c))
}

// queueDynamicDeposit signs through the client, drops the broadcast and puts the signed bytes in the fake's pool
// after the base fee spikes. The dropped RPC ends the first call without waiting for a receipt deadline.
func queueDynamicDeposit(t *testing.T, s *stuckSigner, c *Client) *types.Transaction {
	t.Helper()
	ctx := WithBudget(t.Context(), dynamicBudgetScope, sonictest.Wei(dynamicBudgetTokens))
	s.node.CheckNonces()
	s.node.SetDynamicFees(big.NewInt(dynamicInitialBaseFeeWei), big.NewInt(dynamicMarketTipWei))
	s.faults.Fail(sendRawMethod, 0)
	hash, err := c.DepositStake(ctx, sonictest.Wei(dynamicDepositTokens))
	require.ErrorContains(t, err, "unresolved")
	require.True(t, s.faults.IsFired())
	old := readTransaction(t, pendingFile(t, c))
	require.Equal(t, old.Hash().Hex(), hash)
	require.EqualValues(t, types.DynamicFeeTxType, old.Type())
	require.Equal(t, big.NewInt(dynamicInitialFeeCapWei), old.GasFeeCap())
	require.Equal(t, big.NewInt(dynamicMarketTipWei), old.GasTipCap())

	s.node.SetDynamicFees(big.NewInt(dynamicSpikedBaseFeeWei), big.NewInt(dynamicMarketTipWei))
	seen, err := s.node.Submit(old)
	require.NoError(t, err)
	require.Equal(t, old.Hash(), seen)
	_, err = c.rpc.TransactionReceipt(ctx, seen)
	require.ErrorIs(t, err, ethereum.NotFound)
	require.Empty(t, s.node.Methods())
	return old
}
