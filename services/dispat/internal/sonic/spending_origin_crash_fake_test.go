//go:build !tinygo && !windows

package sonic

import (
	"math/big"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLegacyReplacementKeepsItsScopeWhenAnUnjournaledOperationReservedFirst(t *testing.T) {
	gasCap := big.NewInt(repricedClaimGasWei)
	jobs := openReplacementJobs(t, gasCap)
	firstScope, secondScope := jobs.first.Hex(), jobs.second.Hex()
	firstBudget := WithBudget(t.Context(), firstScope, nil)
	old := jobs.signWithoutBroadcast(t.Context(), jobs.first)
	path := pendingFile(t, jobs.miner)
	writeLegacyReplacementBudget(t, replacementBudgetFile(path, firstScope), old)

	// A different operation reserves at the same nonce and in the same scope, but cannot take over the journal.
	replacedPath := path + replacedRecordMarker + old.Hash().Hex()
	require.NoError(t, os.Mkdir(replacedPath, writableJournalMode))
	jobs.signer.node.SetGasPrice(big.NewInt(middleClaimPriceWei))
	sends := jobs.signer.faults.Calls(sendRawMethod)
	hash, err := jobs.miner.Claim(firstBudget, jobs.second)
	require.Error(t, err)
	require.Empty(t, hash)
	require.Equal(t, sends, jobs.signer.faults.Calls(sendRawMethod))
	require.Equal(t, old.Hash(), readTransaction(t, path).Hash())
	require.NoError(t, os.Remove(replacedPath))
	interrupted := readReplacementBudget(t, path, firstScope)
	require.Equal(t, big.NewInt(stuckGasLimit*middleClaimPriceWei), interrupted.Gas)
	require.NotEqual(t, old.Hash(), interrupted.LastTransaction)
	require.NotNil(t, interrupted.LastNonce)
	require.Equal(t, old.Hash(), interrupted.LastNonce.Anchor)
	require.Equal(t, old.Nonce(), interrupted.LastNonce.Nonce)

	// The old bytes return to the pool. Recovery can still find the legacy job's scope after restarting.
	jobs.queueBelowMarket(old)
	jobs.miner = reconnectReplacementSigner(t, jobs.miner, gasCap)
	hash, err = jobs.miner.Claim(WithBudget(t.Context(), secondScope, nil), jobs.second)
	require.ErrorIs(t, err, ErrPendingTransaction)
	require.Empty(t, hash)
	winner := readTransaction(t, path)
	requireSameOperationAtHigherFee(t, old, winner)
	jobs.requireLatestClaim(winner.Hash(), jobs.first)
	require.Len(t, jobs.signer.node.Transactions(), 3)

	resolved, err := jobs.miner.Claim(firstBudget, jobs.first)
	require.NoError(t, err)
	require.Equal(t, winner.Hash().Hex(), resolved)
	require.Empty(t, journal(t, jobs.miner))
	charged := readReplacementBudget(t, path, firstScope)
	require.Equal(t, gasCeiling(winner), charged.Gas)
	require.Zero(t, charged.Reward.Sign())
	require.Equal(t, winner.Hash(), charged.LastTransaction)
	require.NoFileExists(t, replacementBudgetFile(path, secondScope))
}

func TestReplacementRefusesAnUnreadableOriginalBudget(t *testing.T) {
	const (
		missingScopedBudget = "scoped budget missing"
		corruptScopedBudget = "scoped budget malformed"
		legacyBudgetDir     = "legacy budget is a directory"
	)
	for _, fault := range []string{missingScopedBudget, corruptScopedBudget, legacyBudgetDir} {
		t.Run(fault, func(t *testing.T) {
			jobs := openReplacementJobs(t, big.NewInt(repricedClaimGasWei))
			ctx := t.Context()
			firstScope, secondScope := jobs.first.Hex(), jobs.second.Hex()
			signingContext := ctx
			if fault != legacyBudgetDir {
				signingContext = WithBudget(ctx, firstScope, nil)
			}
			old := jobs.signWithoutBroadcast(signingContext, jobs.first)
			path := pendingFile(t, jobs.miner)
			budgetFile := replacementBudgetFile(path, firstScope)
			switch fault {
			case missingScopedBudget:
				require.NoError(t, os.Remove(budgetFile))
			case corruptScopedBudget:
				require.NoError(t, os.WriteFile(budgetFile, []byte(corruptJournalText), journalTestRecordMode))
			case legacyBudgetDir:
				require.NoError(t, os.Mkdir(budgetFile, writableJournalMode))
			}
			jobs.queueBelowMarket(old)

			log := logTo(jobs.miner)
			sends := jobs.signer.faults.Calls(sendRawMethod)
			hash, err := jobs.miner.Claim(WithBudget(ctx, secondScope, nil), jobs.second)
			require.ErrorIs(t, err, ErrPendingTransaction)
			require.Empty(t, hash)
			requireReplacementWarning(t, log.String(), invalidSpendingJournal, old.Hash())
			require.Equal(t, sends, jobs.signer.faults.Calls(sendRawMethod))
			require.Equal(t, old.Hash(), readTransaction(t, path).Hash())
			require.Len(t, jobs.signer.node.Transactions(), 2)
			require.NoFileExists(t, replacementBudgetFile(path, secondScope))
		})
	}
}
