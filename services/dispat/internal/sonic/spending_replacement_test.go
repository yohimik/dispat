//go:build !tinygo && !windows

package sonic

import (
	"encoding/json"
	"math/big"
	"os"
	"testing"

	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

func TestOlderSonicNonceWinnerKeepsGasAndRewardReserved(t *testing.T) {
	s := newStuckSigner(t)
	s.node.CheckNonces()
	s.node.Deposit(s.address, sonictest.Wei(5))
	c := s.machine(stuckFaultyEnv, sonictest.Wei(1))
	ctx := WithBudget(t.Context(), stuckBudgetName, sonictest.Wei(3))
	path := pendingFile(t, c)

	s.node.SetGasPrice(big.NewInt(spikedPriceWei))
	s.faults.Fail(sendRawMethod, 0)
	_, err := c.DepositStake(ctx, sonictest.Wei(2))
	require.ErrorContains(t, err, "unresolved")
	older := readTransaction(t, path)

	s.node.SetGasPrice(big.NewInt(stuckPriceWei))
	s.faults.Fail(sendRawMethod, 0)
	_, err = c.SetJurorBond(ctx, sonictest.Wei(2))
	require.ErrorContains(t, err, "unresolved")
	newer := readTransaction(t, path)
	require.Equal(t, older.Nonce(), newer.Nonce())
	require.Negative(t, gasCeiling(newer).Cmp(gasCeiling(older)))
	require.Zero(t, newer.Value().Sign())
	require.Equal(t, gasCeiling(older).String(), budgetGas(t, c).String())

	_, err = s.node.Submit(older)
	require.NoError(t, err)
	_, err = c.SetJurorBond(ctx, sonictest.Wei(2))
	require.ErrorIs(t, err, ErrTransactionDropped)
	spent, err := c.RewardSpent(stuckBudgetName)
	require.NoError(t, err)
	require.Equal(t, older.Value().String(), spent.String())
	_, err = c.DepositStake(ctx, sonictest.Wei(3))
	require.ErrorContains(t, err, fundingAboveBudgetError)
	require.Equal(t, []string{"stake.deposit"}, s.node.Methods())
}

func sonicBudgetCandidate(nonce uint64, gasPrice, value int64) *types.Transaction {
	return types.NewTx(&types.LegacyTx{
		Nonce: nonce, Gas: stuckGasLimit, GasPrice: big.NewInt(gasPrice), Value: big.NewInt(value),
	})
}

func assertSonicBudget(t *testing.T, path, scope string, gas, reward int64) {
	t.Helper()
	raw, err := os.ReadFile(path + "." + crypto.Keccak256Hash([]byte(scope)).Hex() + ".budget")
	require.NoError(t, err)
	var total expenditure
	require.NoError(t, json.Unmarshal(raw, &total))
	require.Equal(t, big.NewInt(stuckGasLimit*gas).String(), total.Gas.String())
	require.Equal(t, big.NewInt(reward).String(), total.Reward.String())
}

func TestSonicNonceReservationSurvivesCrashBeforeJournal(t *testing.T) {
	c := newStuckSigner(t).machine(stuckDirectEnv, sonictest.Wei(1))
	path := pendingFile(t, c)
	ctx := WithBudget(t.Context(), stuckBudgetName, big.NewInt(9))
	older := sonicBudgetCandidate(2, 20, 7)
	bump := sonicBudgetCandidate(2, 30, 2)
	cheaper := sonicBudgetCandidate(2, 10, 4)
	higher := sonicBudgetCandidate(2, 40, 4)

	require.NoError(t, c.reserve(ctx, path, transactionCharge(older), nil))
	record := &pendingRecord{path: path, current: journaledTransaction{path: path, tx: older}}
	require.NoError(t, c.reserve(ctx, path, transactionCharge(bump), record))
	// The budget write survived, but neither pending journal write took place.
	require.NoError(t, c.reserve(ctx, path, transactionCharge(cheaper), record))
	assertSonicBudget(t, path, stuckBudgetName, 30, 7)

	record.replaced = append(record.replaced, record.current)
	record.current.tx = cheaper
	require.NoError(t, c.reserve(ctx, path, transactionCharge(higher), record))
	assertSonicBudget(t, path, stuckBudgetName, 40, 7)
	require.NoError(t, c.reserve(ctx, path, transactionCharge(higher), record))
	assertSonicBudget(t, path, stuckBudgetName, 40, 7)
	capped := WithBudget(t.Context(), stuckBudgetName, big.NewInt(7))
	require.ErrorContains(t, c.reserve(capped, path, transactionCharge(sonicBudgetCandidate(3, 10, 1)), nil), fundingAboveBudgetError)
}

func TestSonicNonceReservationsRespectScopeAndPendingHistory(t *testing.T) {
	const otherScope = "other run"
	c := newStuckSigner(t).machine(stuckDirectEnv, sonictest.Wei(1))
	path := pendingFile(t, c)
	first := WithBudget(t.Context(), stuckBudgetName, big.NewInt(15))
	second := WithBudget(t.Context(), otherScope, big.NewInt(15))
	older := sonicBudgetCandidate(2, 20, 7)
	other := sonicBudgetCandidate(2, 30, 2)
	cheaper := sonicBudgetCandidate(2, 10, 4)

	require.NoError(t, c.reserve(first, path, transactionCharge(older), nil))
	record := &pendingRecord{path: path, current: journaledTransaction{path: path, tx: older}}
	require.NoError(t, c.reserve(second, path, transactionCharge(other), record))
	assertSonicBudget(t, path, otherScope, 30, 2)
	record.replaced = append(record.replaced, record.current)
	record.current.tx = other
	require.NoError(t, c.reserve(first, path, transactionCharge(cheaper), record))
	assertSonicBudget(t, path, stuckBudgetName, 20, 7)
	assertSonicBudget(t, path, otherScope, 30, 2)

	// A stale nonce read alone cannot merge an independent reservation.
	unrelated := &pendingRecord{path: path, current: journaledTransaction{path: path, tx: sonicBudgetCandidate(2, 15, 3)}}
	require.NoError(t, c.reserve(first, path, transactionCharge(sonicBudgetCandidate(2, 25, 1)), unrelated))
	assertSonicBudget(t, path, stuckBudgetName, 45, 8)
}

func TestLegacySonicBudgetFindsItsLastChargeAmongReplacedCandidates(t *testing.T) {
	c := newStuckSigner(t).machine(stuckDirectEnv, sonictest.Wei(1))
	ctx := WithBudget(t.Context(), stuckBudgetName, big.NewInt(15))
	path := pendingFile(t, c)
	older := sonicBudgetCandidate(2, 20, 7)
	newer := sonicBudgetCandidate(2, 10, 4)
	legacy := transactionCharge(older)
	legacy.LastNonce = nil
	require.NoError(t, c.reserve(ctx, path, legacy, nil))

	record := &pendingRecord{
		path: path, current: journaledTransaction{path: path, tx: newer},
		replaced: []journaledTransaction{{tx: older}},
	}
	require.NoError(t, c.reserve(ctx, path, transactionCharge(sonicBudgetCandidate(2, 30, 1)), record))
	assertSonicBudget(t, path, stuckBudgetName, 30, 7)
}
