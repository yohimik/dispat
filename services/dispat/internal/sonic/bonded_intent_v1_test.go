//go:build !tinygo

package sonic

import (
	"encoding/json"
	"errors"
	"math/big"
	"os"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"
)

func TestBondedV1IntentReplaysOnlyIdenticalSignedTransaction(t *testing.T) {
	t.Run("malformed or foreign saved intent", checkBondedV1IntentJournalControls)
	t.Run("refuses unsafe sends", checkBondedV1IntentRefusals)
	t.Run("legacy journal still fences another market", checkBondedV1LegacyJournal)
	t.Run("restart across unknown send and different identities", func(t *testing.T) {
		n := newBondedV1EvidenceNode(t)
		request := n.request(false)
		n.broadcastErr = errors.New(bondedV1TestPrivateError)
		started, err := n.Claim(t.Context(), request)
		require.ErrorIs(t, err, errBondedV1Unconfirmed)
		require.NotContains(t, err.Error(), bondedV1TestPrivateError)
		require.NotEqual(t, common.Hash{}, started.Request.TxHash)
		require.Len(t, n.sent, 1)
		pending, err := n.client.journalPath(n.wallet.Hex() + ".pending")
		require.NoError(t, err)
		guard := pending + bondedV1NonceGuardSuffix
		require.FileExists(t, guard)
		budgetPath := pending + "." + crypto.Keccak256Hash([]byte(n.job.JobID.Hex())).Hex() + ".budget"
		initial, err := os.ReadFile(budgetPath)
		require.NoError(t, err)
		var spent expenditure
		require.NoError(t, json.Unmarshal(initial, &spent))
		require.Equal(t, big.NewInt(20000), spent.Gas)
		for _, alter := range []func(*BondedV1ClaimRequest){
			func(r *BondedV1ClaimRequest) { r.Job.JobID[0] ^= 1 },
			func(r *BondedV1ClaimRequest) { r.Job.Genesis[0] ^= 1 },
			func(r *BondedV1ClaimRequest) { r.Miner[0] ^= 1 },
			func(r *BondedV1ClaimRequest) { r.Generation++ },
			func(r *BondedV1ClaimRequest) { r.TxHash[0] ^= 1 },
			func(r *BondedV1ClaimRequest) { r.Proposal[0] ^= 1 },
		} {
			other := request
			alter(&other)
			_, err := n.Claim(t.Context(), other)
			require.Error(t, err)
		}
		require.Equal(t, 1, n.signed)
		require.Len(t, n.sent, 1)
		clone := *n.BondedV1Adapter
		n.knownErr = errors.New(bondedV1TestPrivateError)
		_, err = clone.Claim(t.Context(), request)
		require.ErrorIs(t, err, errBondedDeploymentCanonicalV1)
		n.knownErr = nil
		n.funded = false
		_, err = clone.Claim(t.Context(), request)
		require.ErrorIs(t, err, errBondedV1Claim)
		n.funded = true
		gasCap := n.client.cfg.MaximumGasWei
		n.client.cfg.MaximumGasWei = nil
		_, err = clone.Claim(t.Context(), request)
		require.ErrorContains(t, err, gasCapError)
		n.client.cfg.MaximumGasWei = gasCap
		require.Len(t, n.sent, 1)
		n.broadcastErr = nil
		replayed, err := clone.Claim(t.Context(), request)
		require.ErrorIs(t, err, errBondedV1Unconfirmed)
		require.Equal(t, started.Request.TxHash, replayed.Request.TxHash)
		require.Len(t, n.sent, 2)
		raw, err := n.sent[0].MarshalBinary()
		require.NoError(t, err)
		retry, err := n.sent[1].MarshalBinary()
		require.NoError(t, err)
		require.Equal(t, raw, retry)
		require.Equal(t, 1, n.signed)
		again, err := os.ReadFile(budgetPath)
		require.NoError(t, err)
		require.Equal(t, initial, again)
		_, err = clone.Claim(t.Context(), request)
		require.ErrorIs(t, err, errBondedV1Unconfirmed)
		require.Len(t, n.sent, 2)
		confirmed := n.reserveClaim(request, n.sent[0])
		proved, err := clone.Claim(t.Context(), request)
		require.NoError(t, err)
		require.Equal(t, confirmed, proved.Request)
		require.NoFileExists(t, guard)
		_, err = clone.Claim(t.Context(), n.request(false))
		require.ErrorIs(t, err, errBondedV1Claim)
		require.Len(t, n.sent, 2)
	})
}

func TestBondedV1IntentResolvesCanonicalReceiptBeforeReleasingNonce(t *testing.T) {
	t.Run("confirmed revert consumes only its existing nonce", checkBondedV1ConfirmedRevert)
	n := newBondedV1EvidenceNode(t)
	request := n.request(false)
	request = n.reserveClaim(request, n.sign(n.miner, 1, n.market.PackClaimBonded(n.job.JobID, request.Proposal, false)))
	n.signed = 1
	ready := n.provisionalReadiness(request)
	first, err := n.Activate(t.Context(), ready)
	require.ErrorIs(t, err, errBondedV1Unconfirmed)
	require.Len(t, n.sent, 1)
	pending, err := n.client.journalPath(n.wallet.Hex() + ".pending")
	require.NoError(t, err)
	guard := pending + bondedV1NonceGuardSuffix
	ready.ActivationTxHash = first.TxHash
	wrong := ready
	wrong.ActivationTxHash[0] ^= 1
	_, err = n.Activate(t.Context(), wrong)
	require.ErrorIs(t, err, errBondedV1Transaction)
	wrong = ready
	wrong.Claim.TxHash[0] ^= 1
	_, err = n.Activate(t.Context(), wrong)
	require.ErrorIs(t, err, errBondedV1Transaction)
	unconfirmed := n.include(n.sent[0], bondedV1TestConfirmed+1, types.ReceiptStatusFailed)
	_, err = n.Activate(t.Context(), ready)
	require.ErrorIs(t, err, errBondedV1Unconfirmed)
	require.FileExists(t, guard)
	delete(n.receipts, unconfirmed.TxHash)
	receipt := n.includeActivation(n.sent[0])
	clone := *n.BondedV1Adapter
	proved, err := clone.Activate(t.Context(), ready)
	require.NoError(t, err)
	require.Equal(t, first.TxHash, proved.TxHash)
	require.Equal(t, n.phase.Deadline, proved.Deadline)
	require.NoFileExists(t, guard)
	require.Len(t, n.sent, 1)
	proved, err = clone.Activate(t.Context(), ready)
	require.NoError(t, err)
	require.Equal(t, first.TxHash, proved.TxHash)
	delete(n.receipts, receipt.TxHash)
	delete(n.known, receipt.TxHash)
	_, err = clone.Activate(t.Context(), ready)
	require.ErrorIs(t, err, errBondedV1Unconfirmed)
	require.Len(t, n.sent, 1)
}

func checkBondedV1IntentRefusals(t *testing.T) {
	n := newBondedV1EvidenceNode(t)
	r := n.request(false)
	bad := r
	bad.TxHash[0] ^= 1
	_, err := n.Claim(t.Context(), bad)
	require.ErrorContains(t, err, "no local intent")
	bad = r
	bad.Generation = 0
	_, err = n.Claim(t.Context(), bad)
	require.ErrorIs(t, err, errBondedV1Claim)
	_, err = n.Activate(t.Context(), BondedV1ReadinessRequest{Claim: r})
	require.ErrorIs(t, err, errBondedV1Readiness)
	pending, err := n.client.journalPath(n.wallet.Hex() + ".pending")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(pending, []byte("previous signed operation"), 0600))
	_, err = n.Claim(t.Context(), r)
	require.ErrorContains(t, err, "legacy Sonic transaction still holds")
	require.NoError(t, os.Remove(pending))
	n.client.cfg.MaximumGasWei = nil
	_, err = n.Claim(t.Context(), r)
	require.ErrorContains(t, err, gasCapError)
	require.Equal(t, 0, n.signed)
	n.client.cfg.MaximumGasWei = big.NewInt(19999)
	_, err = n.Claim(t.Context(), r)
	require.ErrorContains(t, err, gasCapError)
	require.NoFileExists(t, pending+bondedV1NonceGuardSuffix)
	n.client.cfg.MaximumGasWei.SetInt64(500000)
	budgetPath := pending + "." + crypto.Keccak256Hash([]byte(n.job.JobID.Hex())).Hex() + ".budget"
	require.NoError(t, os.WriteFile(budgetPath, []byte("invalid budget"), 0600))
	_, err = n.Claim(t.Context(), r)
	require.ErrorContains(t, err, invalidSpendingJournal)
	require.NoFileExists(t, pending+bondedV1NonceGuardSuffix)
	require.Empty(t, n.sent)
}

func checkBondedV1LegacyJournal(t *testing.T) {
	n := newBondedV1EvidenceNode(t)
	oldMarket := n.client.market
	oldMarket[0] ^= 1
	old := &Client{cfg: n.client.cfg, chainID: n.client.chainID, market: oldMarket}
	require.NoError(t, old.RememberBonded(t.Context(), n.job.JobID, []byte(`{"stage":"paid"}`)))
	_, err := n.Claim(t.Context(), n.request(false))
	var refusal *ForeignJournalError
	require.ErrorAs(t, err, &refusal)
	_, err = n.SignProposal(n.job, common.HexToHash("0x1234"))
	require.ErrorAs(t, err, &refusal)
	require.Empty(t, n.sent)
	require.Equal(t, 0, n.signed)
}

func checkBondedV1ConfirmedRevert(t *testing.T) {
	n := newBondedV1EvidenceNode(t)
	r := n.request(false)
	pending, err := n.Claim(t.Context(), r)
	require.ErrorIs(t, err, errBondedV1Unconfirmed)
	n.include(n.sent[0], bondedV1EvidenceClaimed, types.ReceiptStatusFailed)
	for range 2 {
		proved, err := n.Claim(t.Context(), r)
		require.ErrorContains(t, err, "reverted")
		require.Equal(t, pending.Request.TxHash, proved.Request.TxHash)
	}
	require.Len(t, n.sent, 1)
	guard, err := n.client.journalPath(n.wallet.Hex() + ".pending" + bondedV1NonceGuardSuffix)
	require.NoError(t, err)
	require.NoFileExists(t, guard)
}
