//go:build !tinygo && !windows

package sonic

import (
	"errors"
	"math/big"
	"os"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"
)

func TestBondedV1IntentSpendingUsesOriginalJobAfterRestart(t *testing.T) {
	for _, test := range []struct {
		name       string
		wakeBudget bool
		dropScope  bool
	}{
		{name: "wake by B", wakeBudget: true},
		{name: "wake without context budget"},
		{name: "wake by B with missing saved scope", wakeBudget: true, dropScope: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			n, request, journal, path := startBondedV1SpendingTest(t)
			original := n.sent[0]
			intent := journal.active
			require.NotNil(t, intent.Spending)
			require.NotNil(t, intent.Spending.Scope)
			scopeA := bondedV1SpendingTestScope(request.Job.JobID)
			require.Equal(t, scopeA, intent.Spending.Scope.Budget)
			require.Equal(t, original.Nonce(), intent.Spending.Nonce)
			require.Equal(t, big.NewInt(20000), intent.Spending.Gas)
			require.Equal(t, new(big.Int), intent.Spending.Value)
			require.Equal(t, big.NewInt(50000), intent.Spending.GasCap)
			require.Nil(t, intent.Spending.Scope.RewardWei)

			jobB := request.Job.JobID
			jobB[0] ^= 1
			budgetB := budgetFilename(path, bondedV1SpendingTestScope(jobB))
			bCharge := expenditure{Gas: big.NewInt(100), Reward: big.NewInt(5), LastTransaction: common.Hash{1}}
			require.NoError(t, writeBondedV1Record(budgetB, bCharge))
			bIntentPath := path + bondedV1ReceiptSuffix + "unrelated-job"
			require.NoError(t, os.WriteFile(bIntentPath, []byte("job B evidence"), 0600))
			bBudgetBytes := readBondedV1SpendingTestFile(t, budgetB)
			bIntentBytes := readBondedV1SpendingTestFile(t, bIntentPath)
			wake := t.Context()
			if test.wakeBudget {
				wake = WithBudget(wake, jobB.Hex(), big.NewInt(200))
			}
			if test.dropScope {
				intent.Spending.Scope = nil
				require.NoError(t, writeBondedV1Record(journal.activePath, intent))
			}

			restartedClient := Client{cfg: n.client.cfg, chainID: n.client.chainID, market: n.client.market}
			restartedClient.cfg.MaximumGasWei = big.NewInt(90000)
			restarted := *n.BondedV1Adapter
			restarted.client = &restartedClient
			claim, err := restarted.Claim(wake, request)
			require.ErrorIs(t, err, errBondedV1Unconfirmed)
			require.Equal(t, original.Hash(), claim.Request.TxHash)
			require.Len(t, n.sent, 2)
			require.Equal(t, original.Hash(), n.sent[1].Hash())
			require.Equal(t, 1, n.signed)

			// Reserve a fee-only candidate through the same accounting entry point,
			// under the signer lock, without promoting or sending it.
			lockedPath, unlock, err := restarted.lockSigner(wake, n.wallet)
			require.NoError(t, err)
			defer unlock()
			require.Equal(t, path, lockedPath)
			reloaded, err := readBondedV1IntentJournal(path, intent.Key)
			require.NoError(t, err)
			saved := reloaded.active
			send := bondedV1Send{key: saved.Key, input: original.Data(), expectedTx: original.Hash()}
			aBefore := readBondedV1SpendingTestFile(t, budgetFilename(path, scopeA))
			over := signBondedV1SpendingTestBump(t, n, original, original.Nonce(), original.Data(), 6)
			require.ErrorContains(t, restarted.client.reserveBondedV1Intent(path, send, saved, over), gasCapError)
			require.Equal(t, aBefore, readBondedV1SpendingTestFile(t, budgetFilename(path, scopeA)))

			wrongNonce := signBondedV1SpendingTestBump(t, n, original, original.Nonce()+1, original.Data(), 3)
			require.ErrorIs(t, restarted.client.reserveBondedV1Intent(path, send, saved, wrongNonce), errBondedV1Transaction)
			wrongOperation := signBondedV1SpendingTestBump(t, n, original, original.Nonce(), []byte{1}, 3)
			require.ErrorIs(t, restarted.client.reserveBondedV1Intent(path, send, saved, wrongOperation), errBondedV1Transaction)
			bump := signBondedV1SpendingTestBump(t, n, original, original.Nonce(), original.Data(), 3)
			require.NoError(t, restarted.client.reserveBondedV1Intent(path, send, saved, bump))
			require.NoError(t, restarted.client.reserveBondedV1Intent(path, send, saved, bump), "same candidate is idempotent")
			charged, err := readSpendingBudget(budgetFilename(path, scopeA))
			require.NoError(t, err)
			require.Equal(t, big.NewInt(30000), charged.Gas)
			require.Zero(t, charged.Reward.Sign())
			require.Equal(t, bump.Hash(), charged.LastTransaction)
			require.Equal(t, &nonceCharge{Nonce: original.Nonce(), Anchor: original.Hash(),
				Gas: big.NewInt(30000), Reward: new(big.Int)}, charged.LastNonce)
			require.Equal(t, bBudgetBytes, readBondedV1SpendingTestFile(t, budgetB))
			require.Equal(t, bIntentBytes, readBondedV1SpendingTestFile(t, bIntentPath))
			require.Len(t, n.sent, 2, "accounting alone does not broadcast the candidate")
		})
	}
}

func TestBondedV1IntentSpendingRefusesMissingOrForeignAuthority(t *testing.T) {
	n, request, journal, path := startBondedV1SpendingTest(t)
	original := n.sent[0]
	saved := journal.active
	send := bondedV1Send{key: saved.Key, input: original.Data(), expectedTx: original.Hash()}
	bump := signBondedV1SpendingTestBump(t, n, original, original.Nonce(), original.Data(), 3)
	budget := budgetFilename(path, bondedV1SpendingTestScope(request.Job.JobID))
	ctx := t.Context()
	_, unlock, err := n.lockSigner(ctx, n.wallet)
	require.NoError(t, err)
	defer unlock()

	// The signer and candidate are valid, but the saved scope names another job.
	foreign := *saved.Spending.Scope
	foreign.Budget = common.Hash{1}
	saved.Spending.Scope = &foreign
	require.ErrorContains(t, n.client.reserveBondedV1Intent(path, send, saved, bump), invalidSpendingScope)

	require.NoError(t, os.Remove(budget))
	saved.Spending.Scope = nil
	require.NoError(t, writeBondedV1Record(journal.activePath, saved))
	reloaded, err := readBondedV1IntentJournal(path, saved.Key)
	require.NoError(t, err)
	require.ErrorContains(t, n.client.reserveBondedV1Intent(path, send, reloaded.active, bump), invalidSpendingScope)
}

func TestBondedV1IntentSpendingUnbudgetedBumpWarnsWithoutCharging(t *testing.T) {
	n := newBondedV1EvidenceNode(t)
	request := n.request(false)
	send := bondedV1Send{key: bondedV1IntentKey{request.Job, request.Miner, request.Generation, bondedV1ClaimOperation},
		input: n.market.PackClaimBonded(request.Job.JobID, request.Proposal, request.IsReplacement)}
	original := n.sign(n.miner, 1, send.input)
	send.expectedTx = original.Hash()
	raw, err := original.MarshalBinary()
	require.NoError(t, err)
	path, unlock, err := n.lockSigner(t.Context(), n.wallet)
	require.NoError(t, err)
	defer unlock()
	journal, err := readBondedV1IntentJournal(path, send.key)
	require.NoError(t, err)
	saved := bondedV1SignedIntent{Key: send.key, Signed: raw}
	bump := signBondedV1SpendingTestBump(t, n, original, original.Nonce(), original.Data(), 3)
	budget := budgetFilename(path, bondedV1SpendingTestScope(request.Job.JobID))

	// Neither representation has ever had a reservation.
	log := logTo(n.client)
	for _, data := range []*bondedV1IntentSpending{
		{Nonce: original.Nonce(), Gas: gasCeiling(original), Value: original.Value()},
		nil,
	} {
		saved.Spending = data
		require.NoError(t, writeBondedV1Record(journal.activePath, saved))
		reloaded, err := readBondedV1IntentJournal(path, saved.Key)
		require.NoError(t, err)
		log.Reset()
		require.NoError(t, n.client.reserveBondedV1Intent(path, send, reloaded.active, bump))
		require.Contains(t, log.String(), unbudgetedReplacementMessage)
		require.Contains(t, log.String(), original.Hash().Hex())
		require.NoFileExists(t, budget)
	}
}

func TestBondedV1IntentSpendingKeepsSeparateNonceMaxima(t *testing.T) {
	n, request, journal, path := startBondedV1SpendingTest(t)
	original := n.sent[0]
	saved := journal.active
	send := bondedV1Send{key: saved.Key, input: original.Data(), expectedTx: original.Hash()}
	bump := signBondedV1SpendingTestBump(t, n, original, original.Nonce(), original.Data(), 3)
	budget := budgetFilename(path, bondedV1SpendingTestScope(request.Job.JobID))
	_, unlock, err := n.lockSigner(t.Context(), n.wallet)
	require.NoError(t, err)
	defer unlock()

	reserved, err := readSpendingBudget(budget)
	require.NoError(t, err)
	// V1 sends zero value. Seed an earlier same-nonce liability to check
	// that this fee change retains the prior value maximum independently.
	reserved.Reward = big.NewInt(9)
	reserved.LastNonce.Reward = big.NewInt(7)
	require.NoError(t, writeBondedV1Record(budget, reserved))
	require.NoError(t, n.client.reserveBondedV1Intent(path, send, saved, bump))
	charged, err := readSpendingBudget(budget)
	require.NoError(t, err)
	require.Equal(t, big.NewInt(30000), charged.LastNonce.Gas)
	require.Equal(t, big.NewInt(7), charged.LastNonce.Reward)
	require.Equal(t, big.NewInt(9), charged.Reward)
}

func TestBondedV1IntentSpendingRecoversExactBudgetFirstCandidate(t *testing.T) {
	n, request, journal, path := startBondedV1SpendingTest(t)
	original := n.sent[0]
	saved := journal.active
	send := bondedV1Send{key: saved.Key, input: original.Data(), expectedTx: original.Hash()}
	next := signBondedV1SpendingTestBump(t, n, original, original.Nonce(), original.Data(), 3)
	unrelated := signBondedV1SpendingTestBump(t, n, original, original.Nonce(), original.Data(), 4)
	budget := budgetFilename(path, bondedV1SpendingTestScope(request.Job.JobID))
	_, unlock, err := n.lockSigner(t.Context(), n.wallet)
	require.NoError(t, err)
	defer unlock()

	// Stop after the debit, before replacing the intent or broadcasting.
	require.NoError(t, n.client.reserveBondedV1Intent(path, send, saved, next))
	saved.Spending.Scope = nil
	require.NoError(t, writeBondedV1Record(journal.activePath, saved))
	reloaded, err := readBondedV1IntentJournal(path, saved.Key)
	require.NoError(t, err)
	originalBudget := readBondedV1SpendingTestFile(t, budget)
	require.NoError(t, n.client.reserveBondedV1Intent(path, send, reloaded.active, next))
	require.Equal(t, originalBudget, readBondedV1SpendingTestFile(t, budget))
	require.Error(t, n.client.reserveBondedV1Intent(path, send, reloaded.active, unrelated))
	require.Equal(t, originalBudget, readBondedV1SpendingTestFile(t, budget))

	charge, err := readSpendingBudget(budget)
	require.NoError(t, err)
	charge.LastNonce.Anchor = unrelated.Hash()
	require.NoError(t, writeBondedV1Record(budget, charge))
	mismatched := readBondedV1SpendingTestFile(t, budget)
	require.Error(t, n.client.reserveBondedV1Intent(path, send, reloaded.active, next))
	require.Equal(t, mismatched, readBondedV1SpendingTestFile(t, budget))
	require.Len(t, n.sent, 1)
}

func startBondedV1SpendingTest(t *testing.T) (*bondedV1EvidenceNode, BondedV1ClaimRequest, bondedV1IntentJournal, string) {
	t.Helper()
	n := newBondedV1EvidenceNode(t)
	n.client.cfg.MaximumGasWei = big.NewInt(50000)
	n.broadcastErr = errors.New("test reports an ambiguous send")
	request := n.request(false)
	started, err := n.Claim(t.Context(), request)
	require.ErrorIs(t, err, errBondedV1Unconfirmed)
	require.Len(t, n.sent, 1)
	require.Equal(t, n.sent[0].Hash(), started.Request.TxHash)
	path, err := n.client.journalPath(n.wallet.Hex() + ".pending")
	require.NoError(t, err)
	key := bondedV1IntentKey{request.Job, request.Miner, request.Generation, bondedV1ClaimOperation}
	journal, err := readBondedV1IntentJournal(path, key)
	require.NoError(t, err)
	require.True(t, journal.hasActive)
	return n, request, journal, path
}

func bondedV1SpendingTestScope(job common.Hash) common.Hash {
	return crypto.Keccak256Hash([]byte(job.Hex()))
}

func readBondedV1SpendingTestFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return data
}

func signBondedV1SpendingTestBump(t *testing.T, n *bondedV1EvidenceNode, original *types.Transaction,
	nonce uint64, payload []byte, price int64) *types.Transaction {
	t.Helper()
	next, err := types.SignNewTx(n.miner, types.LatestSignerForChainID(original.ChainId()), &types.LegacyTx{
		Nonce: nonce, To: original.To(), Data: payload, Gas: original.Gas(),
		GasPrice: big.NewInt(price), Value: original.Value(),
	})
	require.NoError(t, err)
	return next
}
