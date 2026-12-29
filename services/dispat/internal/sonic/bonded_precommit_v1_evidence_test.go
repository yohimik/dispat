//go:build !tinygo

package sonic

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/stretchr/testify/require"
)

func TestBondedV1PrecommitUsesTaggedReserveAndAnyReachableRank(t *testing.T) {
	n := newPrecommitTestNode(t, false)
	quote, err := n.CheckPrecommit(t.Context(), n.request)
	require.NoError(t, err)
	require.Equal(t, "132", quote.ReserveWei.String())
	require.Equal(t, "132", quote.RankWei.String())
	require.Equal(t, 0, quote.NextRank)
	require.False(t, n.seenFree)
	require.Zero(t, n.signed)

	t.Run("missing tag with ample free stake", func(t *testing.T) {
		n := newPrecommitTestNode(t, false)
		n.free = big.NewInt(100000)
		snapshot := n.tip()
		delete(snapshot.positions, n.wallet)
		n.advance(bondedV1TestConfirmed, precommitTestInitialTime, snapshot)
		_, err := n.CommitPrecommit(t.Context(), n.request)
		require.Error(t, err)
		require.Zero(t, n.signed)
		require.False(t, n.seenFree)
	})

	for _, test := range []struct {
		name  string
		trio  bool
		stake int64
		rank  string
	}{
		{name: "one unit short", stake: precommitTestPairFirst - 1, rank: "rank 0"},
		{name: "current quote fits but a later rank exceeds reserve", trio: true, stake: precommitTestTrioFirst, rank: "rank 2"},
	} {
		t.Run(test.name, func(t *testing.T) {
			n := newPrecommitTestNode(t, test.trio)
			activation := n.receipts[n.request.Readiness.ActivationTxHash]
			activation.Logs[0].Data = common.BigToHash(big.NewInt(test.stake)).Bytes()
			for _, checkpoint := range []common.Hash{activation.BlockHash, n.bondedDeploymentTestReaderV1.checkpoint} {
				snapshot := n.stateAt[checkpoint]
				position := snapshot.positions[n.wallet]
				position.Amount = big.NewInt(test.stake)
				snapshot.positions[n.wallet] = position
				n.stateAt[checkpoint] = snapshot
			}
			_, err := n.CommitPrecommit(t.Context(), n.request)
			require.ErrorContains(t, err, test.rank)
			require.Zero(t, n.signed)
		})
	}

	t.Run("margin equality before signing", func(t *testing.T) {
		n := newPrecommitTestNode(t, false)
		n.advance(bondedV1TestConfirmed, n.phase.Deadline-precommitTestMargin-1, n.tip())
		_, err := n.CommitPrecommit(t.Context(), n.request)
		require.ErrorContains(t, err, "exclusive deadline")
		require.Zero(t, n.signed)
	})
}

func TestBondedV1PrecommitUsesActualAppendRankAfterRestart(t *testing.T) {
	for _, test := range []struct {
		name                string
		trio                bool
		siblings            int
		first, lock, refund int64
	}{
		{name: "first pair rank", first: precommitTestPairFirst, lock: precommitTestPairFirst},
		{name: "second pair rank", siblings: 1, first: precommitTestPairFirst, lock: precommitTestPairSecond, refund: 24},
		{name: "third trio rank", trio: true, siblings: 2, first: precommitTestTrioFirst, lock: precommitTestTrioThird},
	} {
		t.Run(test.name, func(t *testing.T) {
			n := newPrecommitTestNode(t, test.trio)
			quote, err := n.CheckPrecommit(t.Context(), n.request)
			require.NoError(t, err)
			require.Equal(t, test.first, quote.RankWei.Int64())
			r := n.begin(t)
			restarted := n.restart()
			pending, err := restarted.VerifyPrecommit(t.Context(), n.request)
			require.ErrorIs(t, err, ErrBondedV1PrecommitUnconfirmed)
			require.Equal(t, r.TxHash, pending.TxHash)
			n.broadcastErr = nil
			replayed, err := restarted.CommitPrecommit(t.Context(), n.request)
			require.ErrorIs(t, err, ErrBondedV1PrecommitUnconfirmed)
			require.Equal(t, r.TxHash, replayed.TxHash)
			require.Equal(t, 1, n.signed)
			require.Len(t, n.sent, 2)
			require.Equal(t, n.sent[0].Hash(), n.sent[1].Hash())

			receipt := n.addPrecommitBlock(r, test.siblings, n.phase.Deadline-1)
			proof, err := restarted.CommitPrecommit(t.Context(), n.request)
			require.NoError(t, err)
			require.Equal(t, n.precommitHash(r), proof.Commitment)
			require.Equal(t, r.TxHash, proof.TxHash)
			require.Equal(t, receipt.BlockHash, proof.BlockHash)
			require.Equal(t, receipt.TransactionIndex, proof.TxIndex)
			require.Equal(t, receipt.Logs[len(receipt.Logs)-1].Index, proof.LogIndex)
			require.Equal(t, test.siblings, proof.Rank)
			require.Equal(t, test.lock, proof.LockWei.Int64())
			require.Equal(t, test.refund, proof.SurplusWei.Int64())
			require.False(t, proof.IsRetired)
			require.Equal(t, 1, n.signed)

			changed := n.request
			changed.DeliveryRef = common.Hash{6}
			_, err = restarted.VerifyPrecommit(t.Context(), changed)
			require.ErrorIs(t, err, errBondedV1Transaction)
			_, err = restarted.CommitPrecommit(t.Context(), changed)
			require.ErrorIs(t, err, errBondedV1Transaction)
			require.Equal(t, 1, n.signed)
			require.Len(t, n.sent, 2)
		})
	}
}

func TestBondedV1PrecommitRefusesWrongConversionAndAppendOrder(t *testing.T) {
	for _, name := range []string{"old trio lock", "changed order", "deadline equality", "orphaned block"} {
		t.Run(name, func(t *testing.T) {
			n := newPrecommitTestNode(t, true)
			r := n.begin(t)
			included := uint64(precommitTestCommitTime)
			if name == "deadline equality" {
				included = n.phase.Deadline
			}
			receipt := n.addPrecommitBlock(r, 2, included)
			snapshot := n.tip()
			switch name {
			case "old trio lock":
				execution := snapshot.positions[n.wallet]
				execution.Amount = big.NewInt(precommitTestOldTrioThird)
				snapshot.positions[n.wallet] = execution
				snapshot.locks[n.wallet] = execution.Amount
			case "changed order":
				snapshot.round.Arg1[0], snapshot.round.Arg1[1] = snapshot.round.Arg1[1], snapshot.round.Arg1[0]
			case "orphaned block":
				n.advance(precommitTestRevealBlock, precommitTestRevealTime, snapshot)
				n.headers[precommitTestCommitBlock] = n.header(precommitTestCommitBlock, included+1)
			}
			n.stateAt[receipt.BlockHash] = snapshot
			_, err := n.VerifyPrecommit(t.Context(), r)
			require.Error(t, err)
			require.Equal(t, 1, n.signed)
		})
	}
}

func (n *precommitTestNode) addRevealBlock(r BondedV1PrecommitRequest, timestamp uint64) *types.Receipt {
	n.headers[precommitTestRevealBlock] = n.header(precommitTestRevealBlock, timestamp)
	receipt := n.include(n.sent[len(n.sent)-1], precommitTestRevealBlock, types.ReceiptStatusSuccessful)
	snapshot := n.tip()
	assignment := snapshot.assignments[n.wallet]
	assignment.Phase, assignment.Digest = uint8(PhaseRevealed), r.Digest
	snapshot.assignments[n.wallet] = assignment
	n.addLog(receipt, n.job.Marketplace, bondedV1ResultRevealedEvent, n.wallet, r.Digest.Bytes())
	n.advance(precommitTestRevealBlock, timestamp, snapshot)
	return receipt
}

func TestBondedV1PrecommitRequiresCanonicalFrozenRosterBeforeReveal(t *testing.T) {
	for _, name := range []string{"count only", "flag only", "wrong cutoff", "wrong closure", "wrong active roster", "blocked at cutoff"} {
		t.Run(name, func(t *testing.T) {
			n := newPrecommitTestNode(t, false)
			r := n.begin(t)
			siblings := 1
			if name == "flag only" {
				siblings = 0
			}
			n.addPrecommitBlock(r, siblings, precommitTestCommitTime)
			_, err := n.CommitPrecommit(t.Context(), r)
			require.NoError(t, err)
			snapshot := n.tip()
			timestamp := uint64(precommitTestRevealTime)
			switch name {
			case "count only":
				snapshot.round.Arg2 = false
			case "flag only":
				snapshot.disclosable = true
			case "wrong cutoff":
				snapshot.state.RevealCutoff++
			case "wrong closure":
				snapshot.state.QuorumAt++
				snapshot.state.RevealCutoff++
			case "wrong active roster":
				snapshot.round.Arg0[1] = common.Address{7}
			case "blocked at cutoff":
				timestamp = snapshot.state.RevealCutoff
			}
			n.advance(precommitTestRevealBlock, timestamp, snapshot)
			_, err = n.VerifyDisclosure(t.Context(), r)
			require.ErrorIs(t, err, errBondedV1Disclosure)
			_, err = n.RevealPrecommit(t.Context(), r, common.Hash{})
			require.ErrorIs(t, err, errBondedV1Disclosure)
			require.Equal(t, 1, n.signed)
			require.Len(t, n.sent, 1)
		})
	}
}

func TestBondedV1PrecommitRevealRecoversLostHashWithoutNewSend(t *testing.T) {
	n := newPrecommitTestNode(t, false)
	r := n.begin(t)
	n.addPrecommitBlock(r, 1, precommitTestCommitTime)
	_, err := n.CommitPrecommit(t.Context(), r)
	require.NoError(t, err)
	window, err := n.VerifyDisclosure(t.Context(), r)
	require.NoError(t, err)
	require.EqualValues(t, precommitTestCommitTime, window.QuorumAt)
	require.Equal(t, n.tip().state.RevealCutoff, window.Cutoff)
	reveal, err := n.RevealPrecommit(t.Context(), r, common.Hash{})
	require.ErrorIs(t, err, ErrBondedV1PrecommitUnconfirmed)
	require.NotEqual(t, common.Hash{}, reveal.TxHash)
	require.Equal(t, 2, n.signed)
	restarted := n.restart()
	recovered, err := restarted.VerifyPrecommitReveal(t.Context(), n.request, common.Hash{})
	require.ErrorIs(t, err, ErrBondedV1PrecommitUnconfirmed)
	require.Equal(t, reveal.TxHash, recovered.TxHash)
	require.Len(t, n.sent, 2)
	n.broadcastErr = nil
	replayed, err := restarted.RevealPrecommit(t.Context(), n.request, common.Hash{})
	require.ErrorIs(t, err, ErrBondedV1PrecommitUnconfirmed)
	require.Equal(t, reveal.TxHash, replayed.TxHash)
	require.Len(t, n.sent, 3)
	require.Equal(t, n.sent[1].Hash(), n.sent[2].Hash())
	require.Equal(t, 2, n.signed)

	receipt := n.addRevealBlock(r, precommitTestRevealTime)
	n.advance(precommitTestRevealBlock+1, window.Cutoff, n.tip())
	_, err = restarted.VerifyDisclosure(t.Context(), r)
	require.ErrorIs(t, err, errBondedV1Disclosure)
	proof, err := restarted.VerifyPrecommitReveal(t.Context(), n.request, common.Hash{})
	require.NoError(t, err)
	require.Equal(t, reveal.TxHash, proof.TxHash)
	require.Equal(t, r.Digest, proof.Digest)
	require.Equal(t, receipt.BlockHash, proof.BlockHash)
	require.Equal(t, receipt.TransactionIndex, proof.TxIndex)
	require.Equal(t, receipt.Logs[0].Index, proof.LogIndex)
	require.Len(t, n.sent, 3)
	require.Equal(t, 2, n.signed)

	changed := r
	changed.Salt = common.Hash{6}
	_, err = restarted.VerifyPrecommitReveal(t.Context(), changed, reveal.TxHash)
	require.ErrorIs(t, err, errBondedV1Transaction)
	receipt.Logs[0].Data = changed.Salt.Bytes()
	_, err = restarted.VerifyPrecommitReveal(t.Context(), r, reveal.TxHash)
	require.ErrorIs(t, err, errBondedV1Disclosure)
}

func TestBondedV1PrecommitRequiresTaggedRetirementEvidence(t *testing.T) {
	n := newPrecommitTestNode(t, false)
	r := n.begin(t)
	n.addPrecommitBlock(r, 1, precommitTestCommitTime)
	snapshot := n.tip()
	retired := snapshot.positions[n.wallet]
	amount := retired.Amount
	retired.State, retired.Amount = bondedV1PositionRetired, new(big.Int)
	snapshot.positions[n.wallet] = retired
	n.headers[precommitTestRevealBlock] = n.header(precommitTestRevealBlock, precommitTestRevealTime)
	n.advance(precommitTestRevealBlock, precommitTestRevealTime, snapshot)
	_, err := n.VerifyPrecommit(t.Context(), r)
	require.ErrorContains(t, err, "retirement")
	tx := n.sign(n.owner, 1, n.market.PackFinalize(n.job.JobID))
	receipt := n.include(tx, precommitTestRevealBlock, types.ReceiptStatusSuccessful)
	payload := append(common.BigToHash(amount).Bytes(), make([]byte, common.HashLength)...)
	n.addLog(receipt, n.approved.stake, bondedV1RetiredEvent, n.wallet, payload)
	proof, err := n.VerifyPrecommit(t.Context(), r)
	require.NoError(t, err)
	require.True(t, proof.IsRetired)
	require.Equal(t, amount, proof.LockWei)
	payload[common.HashLength-1]++
	_, err = n.VerifyPrecommit(t.Context(), r)
	require.ErrorContains(t, err, "retirement")
}

func TestBondedV1PrecommitRefusesWrongActivationAndClosedOrDuplicateRoster(t *testing.T) {
	for _, name := range []string{"deployment", "miner", "class", "generation", "activation", "duplicate active", "closed"} {
		t.Run(name, func(t *testing.T) {
			n := newPrecommitTestNode(t, false)
			r := n.request
			snapshot := n.tip()
			switch name {
			case "deployment":
				r.Readiness.Claim.Job.Marketplace = common.Address{7}
			case "miner":
				r.Readiness.Claim.Miner = common.Address{7}
			case "class":
				r.Readiness.Claim.IsReplacement = !r.Readiness.Claim.IsReplacement
			case "generation":
				r.Readiness.Claim.Generation++
			case "activation":
				r.Readiness.ActivationTxHash = r.Readiness.Claim.TxHash
			case "duplicate active":
				snapshot.round.Arg0[1] = snapshot.round.Arg0[0]
			case "closed":
				snapshot.round.Arg2 = true
			}
			n.advance(bondedV1TestConfirmed, precommitTestInitialTime, snapshot)
			_, err := n.CommitPrecommit(t.Context(), r)
			require.Error(t, err)
			require.Zero(t, n.signed)
			require.Empty(t, n.sent)
		})
	}
}
