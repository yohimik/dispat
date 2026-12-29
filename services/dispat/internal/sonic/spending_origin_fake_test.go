//go:build !tinygo && !windows

package sonic

import (
	"context"
	"encoding/json"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

const (
	originalClaimGasWei        = stuckGasLimit * stuckPriceWei
	repricedClaimGasWei        = stuckGasLimit * spikedPriceWei
	aggregateClaimLimitWei     = 1500000
	middleClaimPriceWei        = 15
	claimRewardTokens          = 10
	claimOpenBudgetTokens      = 50
	replacementTestStakeTokens = 2
	ambiguousClaimScope        = "another miner budget"
	depositOriginScope         = "deposit run"
	claimMethod                = "market.claim"
	openClaimJobMethod         = "market.openJob"
	replacementDepositMethod   = "stake.deposit"
	sameClaimScope             = "same scope"
	otherClaimScope            = "different scope"
	noClaimScope               = "without scope"
	legacyCurrentHash          = "current hash"
	legacyPredecessorHash      = "predecessor hash"
	legacyNoReservation        = "no reservation"
	legacyAmbiguousBudget      = "ambiguous reservation"
	legacyAmbiguityWarning     = "Sonic pending transaction has ambiguous spending reservations"
	unbudgetedClaimWarning     = "Repriced a Sonic transaction without a spending budget"
	chargeWrittenCut           = "charge written"
	legacyChargeWrittenCut     = "legacy charge written"
	replacementOriginPrefix    = ".spending-"
	historyCopiedCut           = "history copied"
	broadcastLostCut           = "replacement broadcast lost"
)

// replacementJobs uses one miner's durable journal and a different wallet to open the two funded jobs.
type replacementJobs struct {
	signer *stuckSigner
	miner  *Client
	first  common.Hash
	second common.Hash
}

func openReplacementJobs(t *testing.T, gasCap *big.Int) replacementJobs {
	t.Helper()
	signer := newStuckSigner(t)
	signer.node.CheckNonces()
	clientKey, err := crypto.GenerateKey()
	require.NoError(t, err)
	t.Setenv(stuckClientEnv, hexutil.Encode(crypto.FromECDSA(clientKey)))
	signer.node.Fund(crypto.PubkeyToAddress(clientKey.PublicKey), sonictest.Wei(100))
	client := signer.machineAs(stuckDirectEnv, stuckClientEnv, sonictest.Wei(1))
	firstSpec := pinnedSpec(sonictest.Wei(claimRewardTokens), 2, 2, 0, 1)
	secondSpec := firstSpec
	secondSpec.Partition++
	ctx := WithBudget(t.Context(), common.Hash(firstSpec.Run).Hex(), sonictest.Wei(claimOpenBudgetTokens))
	first, _, err := client.OpenJob(ctx, firstSpec)
	require.NoError(t, err)
	second, _, err := client.OpenJob(ctx, secondSpec)
	require.NoError(t, err)
	require.NotEqual(t, first, second)
	return replacementJobs{signer: signer, miner: signer.machine(stuckFaultyEnv, gasCap),
		first: common.HexToHash(first), second: common.HexToHash(second)}
}

func reconnectReplacementSigner(t *testing.T, previous *Client, gasCap *big.Int) *Client {
	t.Helper()
	previous.Close()
	cfg := previous.cfg
	cfg.MaximumGasWei = gasCap
	client, err := NewClient(t.Context(), cfg)
	require.NoError(t, err)
	t.Cleanup(client.Close)
	require.Equal(t, pendingFile(t, previous), pendingFile(t, client))
	return client
}

func (jobs replacementJobs) signWithoutBroadcast(ctx context.Context, job common.Hash) *types.Transaction {
	t := jobs.signer.t
	t.Helper()
	jobs.signer.faults.Fail(sendRawMethod, 0)
	hash, err := jobs.miner.Claim(ctx, job)
	require.ErrorContains(t, err, "unresolved")
	require.True(t, jobs.signer.faults.IsFired())
	signed := readTransaction(t, pendingFile(t, jobs.miner))
	require.Equal(t, signed.Hash().Hex(), hash)
	require.Zero(t, signed.Value().Sign())
	return signed
}

func (jobs replacementJobs) queueBelowMarket(tx *types.Transaction) {
	t := jobs.signer.t
	t.Helper()
	jobs.signer.node.SetInclusionPrice(big.NewInt(spikedPriceWei))
	hash, err := jobs.signer.node.Submit(tx)
	require.NoError(t, err)
	require.Equal(t, tx.Hash(), hash)
	_, err = jobs.miner.rpc.TransactionReceipt(t.Context(), hash)
	require.ErrorIs(t, err, ethereum.NotFound)
	jobs.signer.node.SetGasPrice(big.NewInt(spikedPriceWei))
}

func (jobs replacementJobs) requireLatestClaim(hash common.Hash, job common.Hash) {
	t := jobs.signer.t
	t.Helper()
	mined := jobs.signer.node.Transactions()
	require.NotEmpty(t, mined)
	claim := mined[len(mined)-1]
	require.Equal(t, claimMethod, claim.Method)
	require.Equal(t, hash, claim.Hash)
	require.Equal(t, jobs.signer.address, claim.From)
	require.Equal(t, []common.Hash{job}, claim.Jobs)
	require.False(t, claim.IsReverted)
}

func replacementBudgetFile(pending, scope string) string {
	return pending + "." + crypto.Keccak256Hash([]byte(scope)).Hex() + ".budget"
}

func readReplacementBudget(t *testing.T, pending, scope string) expenditure {
	t.Helper()
	raw, err := os.ReadFile(replacementBudgetFile(pending, scope))
	require.NoError(t, err)
	var total expenditure
	require.NoError(t, json.Unmarshal(raw, &total))
	require.True(t, total.hasValidTotals())
	return total
}

func requireSameOperationAtHigherFee(t *testing.T, old, next *types.Transaction) {
	t.Helper()
	require.NotEqual(t, old.Hash(), next.Hash())
	require.Equal(t, old.Nonce(), next.Nonce())
	require.Equal(t, old.Gas(), next.Gas())
	require.Equal(t, old.To(), next.To())
	require.Equal(t, old.Data(), next.Data())
	require.Equal(t, old.Value(), next.Value())
	require.Positive(t, next.GasPrice().Cmp(old.GasPrice()))
}

func TestReplacementChargesTheOriginalJob(t *testing.T) {
	for _, wake := range []string{sameClaimScope, otherClaimScope, noClaimScope} {
		t.Run(wake, func(t *testing.T) {
			jobs := openReplacementJobs(t, big.NewInt(repricedClaimGasWei))
			firstScope, secondScope := jobs.first.Hex(), jobs.second.Hex()
			firstBudget := WithBudget(t.Context(), firstScope, nil)
			secondBudget := WithBudget(t.Context(), secondScope, nil)
			old := jobs.signWithoutBroadcast(firstBudget, jobs.first)
			path := pendingFile(t, jobs.miner)
			before := readReplacementBudget(t, path, firstScope)
			require.Equal(t, big.NewInt(originalClaimGasWei), before.Gas)
			require.Equal(t, old.Hash(), before.LastTransaction)
			require.Zero(t, before.Reward.Sign())
			jobs.queueBelowMarket(old)
			require.Equal(t, []string{openClaimJobMethod, openClaimJobMethod}, jobs.signer.node.Methods())

			jobs.miner = reconnectReplacementSigner(t, jobs.miner, big.NewInt(repricedClaimGasWei))
			wakeBudget := claimWakeContext(t.Context(), jobs, wake)
			hash, err := jobs.miner.Claim(wakeBudget, jobs.second)
			require.ErrorIs(t, err, ErrPendingTransaction)
			require.Empty(t, hash)
			next := readTransaction(t, path)
			requireSameOperationAtHigherFee(t, old, next)
			jobs.requireLatestClaim(next.Hash(), jobs.first)
			mined := jobs.signer.node.Transactions()
			require.Len(t, mined, 3)

			after := readReplacementBudget(t, path, firstScope)
			require.Equal(t, big.NewInt(repricedClaimGasWei), after.Gas)
			require.Zero(t, after.Reward.Sign())
			require.Equal(t, next.Hash(), after.LastTransaction)
			require.NotNil(t, after.LastNonce)
			require.Equal(t, old.Nonce(), after.LastNonce.Nonce)
			require.Equal(t, old.Hash(), after.LastNonce.Anchor)
			require.Equal(t, after.Gas, after.LastNonce.Gas)
			require.Zero(t, after.LastNonce.Reward.Sign())
			require.NoFileExists(t, replacementBudgetFile(path, secondScope))

			resolved, err := jobs.miner.Claim(firstBudget, jobs.first)
			require.NoError(t, err)
			require.Equal(t, next.Hash().Hex(), resolved)
			require.Empty(t, journal(t, jobs.miner))
			require.Equal(t, mined, jobs.signer.node.Transactions())
			require.Equal(t, after, readReplacementBudget(t, path, firstScope))
			require.NoFileExists(t, replacementBudgetFile(path, secondScope))

			second, err := jobs.miner.Claim(secondBudget, jobs.second)
			require.NoError(t, err, "the second job still has its entire budget for its first claim")
			require.Len(t, jobs.signer.node.Transactions(), len(mined)+1)
			jobs.requireLatestClaim(common.HexToHash(second), jobs.second)
			charged := readReplacementBudget(t, path, secondScope)
			require.Equal(t, big.NewInt(repricedClaimGasWei), charged.Gas)
			require.Equal(t, common.HexToHash(second), charged.LastTransaction)
			require.Equal(t, after, readReplacementBudget(t, path, firstScope))
		})
	}
}

func claimWakeContext(ctx context.Context, jobs replacementJobs, wake string) context.Context {
	switch wake {
	case sameClaimScope:
		return WithBudget(ctx, jobs.first.Hex(), nil)
	case otherClaimScope:
		return WithBudget(ctx, jobs.second.Hex(), nil)
	default:
		return ctx
	}
}

func TestReplacementRespectsTheOriginalAggregateGasCap(t *testing.T) {
	for _, test := range []struct {
		name       string
		wake       string
		wakeCapWei int64
	}{
		{name: sameClaimScope, wake: sameClaimScope, wakeCapWei: aggregateClaimLimitWei},
		{name: otherClaimScope, wake: otherClaimScope, wakeCapWei: aggregateClaimLimitWei},
		{name: noClaimScope, wake: noClaimScope, wakeCapWei: aggregateClaimLimitWei},
		{name: "after restart with higher limit", wake: otherClaimScope, wakeCapWei: 2 * repricedClaimGasWei},
	} {
		t.Run(test.name, func(t *testing.T) {
			jobs := openReplacementJobs(t, big.NewInt(aggregateClaimLimitWei))
			firstScope, secondScope := jobs.first.Hex(), jobs.second.Hex()
			firstBudget := WithBudget(t.Context(), firstScope, nil)
			priorBond := sonictest.Wei(replacementTestStakeTokens)
			jobs.signer.node.Deposit(jobs.signer.address, priorBond)
			_, err := jobs.miner.SetJurorBond(firstBudget, priorBond)
			require.NoError(t, err)
			old := jobs.signWithoutBroadcast(firstBudget, jobs.first)
			path := pendingFile(t, jobs.miner)
			before := readReplacementBudget(t, path, firstScope)
			require.Equal(t, big.NewInt(2*originalClaimGasWei), before.Gas)
			jobs.queueBelowMarket(old)
			mined := jobs.signer.node.Transactions()
			require.Len(t, mined, 3)

			jobs.miner = reconnectReplacementSigner(t, jobs.miner, big.NewInt(test.wakeCapWei))
			wakeBudget := claimWakeContext(t.Context(), jobs, test.wake)
			log := logTo(jobs.miner)
			sends := jobs.signer.faults.Calls(sendRawMethod)
			hash, err := jobs.miner.Claim(wakeBudget, jobs.second)
			require.ErrorIs(t, err, ErrPendingTransaction)
			require.Empty(t, hash)
			require.Contains(t, log.String(), gasCapError)
			require.Equal(t, sends, jobs.signer.faults.Calls(sendRawMethod))
			require.Equal(t, old.Hash(), readTransaction(t, path).Hash())
			require.Len(t, journal(t, jobs.miner), 1)
			require.Equal(t, mined, jobs.signer.node.Transactions())
			require.Equal(t, before, readReplacementBudget(t, path, firstScope))
			require.NoFileExists(t, replacementBudgetFile(path, secondScope))
		})
	}
}

func TestReplacementFindsLegacySpendingByTransactionHash(t *testing.T) {
	for _, legacy := range []string{legacyCurrentHash, legacyPredecessorHash, legacyNoReservation, legacyAmbiguousBudget} {
		t.Run(legacy, func(t *testing.T) {
			jobs := openReplacementJobs(t, big.NewInt(repricedClaimGasWei))
			firstScope, secondScope := jobs.first.Hex(), jobs.second.Hex()
			old := jobs.signWithoutBroadcast(t.Context(), jobs.first)
			path := pendingFile(t, jobs.miner)
			current := old
			if legacy == legacyPredecessorHash {
				var err error
				current, err = types.SignNewTx(mustSigner(t, jobs.miner), types.LatestSignerForChainID(old.ChainId()), &types.LegacyTx{
					Nonce: old.Nonce(), GasPrice: big.NewInt(middleClaimPriceWei), Gas: old.Gas(),
					To: old.To(), Value: old.Value(), Data: old.Data(),
				})
				require.NoError(t, err)
				require.NotNil(t, current)
				writeLegacyReplacementTransaction(t, path+replacedRecordMarker+old.Hash().Hex(), old)
				writeLegacyReplacementTransaction(t, path, current)
			}
			if legacy != legacyNoReservation {
				writeLegacyReplacementBudget(t, replacementBudgetFile(path, firstScope), old)
			}
			if legacy == legacyAmbiguousBudget {
				writeLegacyReplacementBudget(t, replacementBudgetFile(path, ambiguousClaimScope), old)
			}
			jobs.queueBelowMarket(current)
			jobs.miner = reconnectReplacementSigner(t, jobs.miner, big.NewInt(repricedClaimGasWei))
			log := logTo(jobs.miner)
			mined := jobs.signer.node.Transactions()
			sends := jobs.signer.faults.Calls(sendRawMethod)
			hash, err := jobs.miner.Claim(WithBudget(t.Context(), secondScope, nil), jobs.second)
			require.ErrorIs(t, err, ErrPendingTransaction)
			require.Empty(t, hash)
			require.NoFileExists(t, replacementBudgetFile(path, secondScope))
			next := readTransaction(t, path)
			if legacy == legacyAmbiguousBudget {
				requireReplacementWarning(t, log.String(), legacyAmbiguityWarning, current.Hash())
				require.Equal(t, sends, jobs.signer.faults.Calls(sendRawMethod))
				require.Equal(t, current.Hash(), next.Hash())
				require.Equal(t, mined, jobs.signer.node.Transactions())
				for _, scope := range []string{firstScope, ambiguousClaimScope} {
					total := readReplacementBudget(t, path, scope)
					require.Equal(t, gasCeiling(old), total.Gas)
					require.Equal(t, old.Hash(), total.LastTransaction)
					require.Nil(t, total.LastNonce)
				}
				return
			}

			requireSameOperationAtHigherFee(t, current, next)
			require.Len(t, jobs.signer.node.Transactions(), len(mined)+1)
			jobs.requireLatestClaim(next.Hash(), jobs.first)
			if legacy == legacyNoReservation {
				requireReplacementWarning(t, log.String(), unbudgetedClaimWarning, current.Hash())
				require.NoFileExists(t, replacementBudgetFile(path, firstScope))
				return
			}
			total := readReplacementBudget(t, path, firstScope)
			require.Equal(t, gasCeiling(next), total.Gas)
			require.Equal(t, next.Hash(), total.LastTransaction)
			require.Zero(t, total.Reward.Sign())
			require.NotContains(t, log.String(), unbudgetedClaimWarning)
		})
	}
}

func writeLegacyReplacementBudget(t *testing.T, path string, tx *types.Transaction) {
	t.Helper()
	total := expenditure{Gas: gasCeiling(tx), Reward: tx.Value(), LastTransaction: tx.Hash()}
	raw, err := json.Marshal(total)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, raw, journalTestRecordMode))
}

func writeLegacyReplacementTransaction(t *testing.T, path string, tx *types.Transaction) {
	t.Helper()
	raw, err := tx.MarshalBinary()
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, raw, journalTestRecordMode))
}

func requireReplacementWarning(t *testing.T, log, message string, hash common.Hash) {
	t.Helper()
	for line := range strings.SplitSeq(log, "\n") {
		if strings.Contains(line, `"level":"warn"`) && strings.Contains(line, message) &&
			strings.Contains(line, `"transaction":"`+hash.Hex()+`"`) {
			return
		}
	}
	t.Fatalf("no warning for %s containing %q in %s", hash.Hex(), message, log)
}

func TestReplacementUsesTheScopeOfADifferentOperationAtTheSameNonce(t *testing.T) {
	jobs := openReplacementJobs(t, big.NewInt(repricedClaimGasWei))
	firstScope, secondScope := jobs.first.Hex(), jobs.second.Hex()
	firstBudget := WithBudget(t.Context(), firstScope, nil)
	secondBudget := WithBudget(t.Context(), secondScope, nil)
	first := jobs.signWithoutBroadcast(firstBudget, jobs.first)
	path := pendingFile(t, jobs.miner)
	firstTotal := readReplacementBudget(t, path, firstScope)
	second := jobs.signWithoutBroadcast(secondBudget, jobs.second)
	require.Equal(t, first.Nonce(), second.Nonce())
	require.NotEqual(t, first.Data(), second.Data())
	require.Equal(t, first.Hash(), readTransaction(t, path+replacedRecordMarker+first.Hash().Hex()).Hash())
	require.Equal(t, second.Hash(), readReplacementBudget(t, path, secondScope).LastTransaction)
	jobs.queueBelowMarket(second)

	jobs.miner = reconnectReplacementSigner(t, jobs.miner, big.NewInt(repricedClaimGasWei))
	// Release is distinct from either signed claim, so it only wakes recovery.
	hash, err := jobs.miner.ReleaseClaim(firstBudget, jobs.first)
	require.ErrorIs(t, err, ErrPendingTransaction)
	require.Empty(t, hash)
	next := readTransaction(t, path)
	requireSameOperationAtHigherFee(t, second, next)
	require.Equal(t, firstTotal, readReplacementBudget(t, path, firstScope))
	secondTotal := readReplacementBudget(t, path, secondScope)
	require.Equal(t, gasCeiling(next), secondTotal.Gas)
	require.Equal(t, next.Hash(), secondTotal.LastTransaction)

	resolved, err := jobs.miner.Claim(secondBudget, jobs.second)
	require.NoError(t, err)
	require.Equal(t, next.Hash().Hex(), resolved)
	jobs.requireLatestClaim(next.Hash(), jobs.second)
	require.Len(t, jobs.signer.node.Transactions(), 3)
	require.Empty(t, journal(t, jobs.miner))
	require.Equal(t, firstTotal, readReplacementBudget(t, path, firstScope))
	require.Equal(t, secondTotal, readReplacementBudget(t, path, secondScope))
}

func TestReplacementRetainsItsBudgetAcrossJournalFailures(t *testing.T) {
	for _, cut := range []string{chargeWrittenCut, legacyChargeWrittenCut, historyCopiedCut, broadcastLostCut} {
		t.Run(cut, func(t *testing.T) {
			const secondSpikePriceWei = spikedPriceWei + stuckPriceWei
			gasCap := big.NewInt(stuckGasLimit * secondSpikePriceWei)
			jobs := openReplacementJobs(t, gasCap)
			reward := sonictest.Wei(replacementTestStakeTokens)
			original := WithBudget(t.Context(), depositOriginScope, reward)
			wake := WithBudget(t.Context(), jobs.second.Hex(), nil)
			signingContext := original
			if cut == legacyChargeWrittenCut {
				signingContext = t.Context()
			}
			jobs.signer.faults.Fail(sendRawMethod, 0)
			hash, err := jobs.miner.DepositStake(signingContext, reward)
			require.ErrorContains(t, err, "unresolved")
			require.True(t, jobs.signer.faults.IsFired())
			path := pendingFile(t, jobs.miner)
			old := readTransaction(t, path)
			require.Equal(t, old.Hash().Hex(), hash)
			if cut == legacyChargeWrittenCut {
				writeLegacyReplacementBudget(t, replacementBudgetFile(path, depositOriginScope), old)
			}
			jobs.queueBelowMarket(old)

			expectedGas := big.NewInt(repricedClaimGasWei)
			if cut == broadcastLostCut {
				jobs.signer.faults.Fail(sendRawMethod, 0)
				wakingHash, err := jobs.miner.Claim(wake, jobs.second)
				require.ErrorIs(t, err, ErrPendingTransaction)
				require.Empty(t, wakingHash)
				require.True(t, jobs.signer.faults.IsFired())
				interrupted := readTransaction(t, path)
				requireSameOperationAtHigherFee(t, old, interrupted)
				require.Equal(t, interrupted.Hash(), readReplacementBudget(t, path, depositOriginScope).LastTransaction)
				// Confirm the pending bytes get the same scope on a second price spike after restart.
				jobs.signer.node.SetInclusionPrice(big.NewInt(secondSpikePriceWei))
				_, err = jobs.signer.node.Submit(interrupted)
				require.NoError(t, err)
				jobs.signer.node.SetGasPrice(big.NewInt(secondSpikePriceWei))
				expectedGas.Set(gasCap)
			} else {
				// An existing directory blocks only the replaced-copy write, after the budget is durable.
				replacedPath := path + replacedRecordMarker + old.Hash().Hex()
				require.NoError(t, os.Mkdir(replacedPath, writableJournalMode))
				sends := jobs.signer.faults.Calls(sendRawMethod)
				wakingHash, err := jobs.miner.Claim(wake, jobs.second)
				require.Error(t, err)
				require.Empty(t, wakingHash)
				require.Equal(t, sends, jobs.signer.faults.Calls(sendRawMethod))
				require.Equal(t, old.Hash(), readTransaction(t, path).Hash())
				charged := readReplacementBudget(t, path, depositOriginScope)
				require.Equal(t, expectedGas, charged.Gas)
				require.Equal(t, reward, charged.Reward)
				require.NotEqual(t, old.Hash(), charged.LastTransaction)
				require.NoError(t, os.Remove(replacedPath))
				if cut == historyCopiedCut {
					writeLegacyReplacementTransaction(t, replacedPath, old)
				}
			}
			require.NoFileExists(t, replacementBudgetFile(path, jobs.second.Hex()))
			require.Len(t, jobs.signer.node.Transactions(), 2)

			jobs.miner = reconnectReplacementSigner(t, jobs.miner, gasCap)
			wakingHash, err := jobs.miner.Claim(wake, jobs.second)
			require.ErrorIs(t, err, ErrPendingTransaction)
			require.Empty(t, wakingHash)
			winner := readTransaction(t, path)
			requireSameOperationAtHigherFee(t, old, winner)
			resolved, err := jobs.miner.DepositStake(original, reward)
			require.NoError(t, err)
			require.Equal(t, winner.Hash().Hex(), resolved)
			require.Equal(t, []string{openClaimJobMethod, openClaimJobMethod, replacementDepositMethod}, jobs.signer.node.Methods())
			require.Empty(t, journal(t, jobs.miner))
			charged := readReplacementBudget(t, path, depositOriginScope)
			require.Equal(t, expectedGas, charged.Gas)
			require.Equal(t, reward, charged.Reward)
			require.Equal(t, winner.Hash(), charged.LastTransaction)
			require.NoFileExists(t, replacementBudgetFile(path, jobs.second.Hex()))
			origins, err := filepath.Glob(filepath.Join(filepath.Dir(path), replacementOriginPrefix+filepath.Base(path)+".*"))
			require.NoError(t, err)
			require.Empty(t, origins)
		})
	}
}
