//go:build !tinygo

package sonic

import (
	"math/big"
	"slices"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/stretchr/testify/require"
)

func TestBondedV1PrecommitPreservesCandidateAcrossShallowAndReorgedReceipts(t *testing.T) {
	n := newPrecommitTestNode(t, false)
	request := n.begin(t)
	initial := n.tip()
	receipt := n.addPrecommitBlock(request, 1, precommitTestCommitTime)
	converted := n.tip()

	n.advance(bondedV1TestConfirmed, precommitTestInitialTime, initial)
	proof, err := n.restart().VerifyPrecommit(t.Context(), n.request)
	require.ErrorIs(t, err, errBondedV1ReceiptAhead)
	require.ErrorIs(t, err, ErrBondedV1PrecommitUnconfirmed)
	require.Equal(t, request.TxHash, proof.TxHash)
	proof, err = n.restart().CommitPrecommit(t.Context(), n.request)
	require.ErrorIs(t, err, errBondedV1ReceiptAhead)
	require.Equal(t, request.TxHash, proof.TxHash)
	require.Len(t, n.sent, 1)

	n.advance(precommitTestCommitBlock, precommitTestCommitTime, converted)
	proof, err = n.restart().CommitPrecommit(t.Context(), n.request)
	require.NoError(t, err)
	require.Equal(t, receipt.BlockHash, proof.BlockHash)
	require.Equal(t, request.TxHash, proof.TxHash)

	n.advance(precommitTestCommitBlock+1, precommitTestRevealTime, converted)
	n.headers[precommitTestCommitBlock] = n.header(precommitTestCommitBlock, precommitTestCommitTime+1)
	proof, err = n.restart().VerifyPrecommit(t.Context(), n.request)
	require.ErrorIs(t, err, errBondedDeploymentCanonicalV1)
	require.Equal(t, request.TxHash, proof.TxHash)
	proof, err = n.restart().CommitPrecommit(t.Context(), n.request)
	require.ErrorIs(t, err, errBondedDeploymentCanonicalV1)
	require.Equal(t, request.TxHash, proof.TxHash)

	delete(n.receipts, request.TxHash)
	proof, err = n.restart().CommitPrecommit(t.Context(), n.request)
	require.ErrorIs(t, err, ErrBondedV1PrecommitUnconfirmed)
	require.Equal(t, request.TxHash, proof.TxHash)
	require.Len(t, n.sent, 1)
	require.Equal(t, 1, n.signed)
}

func TestBondedV1PrecommitRejectsInconsistentConversionWitnesses(t *testing.T) {
	for _, test := range []struct {
		name       string
		diagnostic string
	}{
		{name: "failed receipt", diagnostic: "result receipt differs"},
		{name: "missing activation receipt", diagnostic: "awaiting confirmation"},
		{name: "job expiration equality", diagnostic: "outside the job window"},
		{name: "unsupported quorum", diagnostic: "unsupported native quorum"},
		{name: "miner missing from order", diagnostic: "miner absent"},
		{name: "wrong receipt generation", diagnostic: "differs from the assignment"},
		{name: "nonpositive quote", diagnostic: "nonpositive stake quote"},
		{name: "wrong market lock", diagnostic: "market lock does not match"},
		{name: "missing vault event", diagnostic: "matching V1 receipt event is missing"},
		{name: "missing market event", diagnostic: "matching V1 receipt event is missing"},
		{name: "conversion after append", diagnostic: "events disagree"},
		{name: "wrong conversion amount", diagnostic: "events disagree"},
		{name: "append query omits receipt", diagnostic: "no consistent append history"},
		{name: "append query contradicts receipt", diagnostic: "event contradicts its receipt log"},
		{name: "later tagged position changed", diagnostic: "current tagged position contradicts"},
	} {
		t.Run(test.name, func(t *testing.T) {
			n := newPrecommitTestNode(t, false)
			request := n.begin(t)
			receipt := n.addPrecommitBlock(request, 0, precommitTestCommitTime)
			atCommit := n.tip()
			switch test.name {
			case "failed receipt":
				receipt.Status = types.ReceiptStatusFailed
			case "missing activation receipt":
				delete(n.receipts, request.Readiness.ActivationTxHash)
			case "job expiration equality":
				atCommit.job.Spec.ExpiresAt = precommitTestCommitTime
			case "unsupported quorum":
				atCommit.job.Spec.Matches++
			case "miner missing from order":
				atCommit.round.Arg1 = nil
			case "wrong receipt generation":
				atCommit.state.ClaimGeneration++
			case "nonpositive quote":
				n.quotes[0] = 0
			case "wrong market lock":
				atCommit.locks[n.wallet] = big.NewInt(precommitTestPairFirst - 1)
			case "missing vault event":
				receipt.Logs = receipt.Logs[1:]
			case "missing market event":
				receipt.Logs = receipt.Logs[:1]
			case "conversion after append":
				receipt.Logs[0].Index, receipt.Logs[1].Index = receipt.Logs[1].Index, receipt.Logs[0].Index
			case "wrong conversion amount":
				receipt.Logs[0].Data = common.Hash{1}.Bytes()
			case "append query omits receipt":
				n.events = slices.DeleteFunc(n.events, func(log types.Log) bool { return log.TxHash == receipt.TxHash })
			case "append query contradicts receipt":
				for index := range n.events {
					log := &n.events[index]
					if log.TxHash == receipt.TxHash && log.Topics[0] == bondedV1ResultCommittedEvent {
						log.Data = common.Hash{1}.Bytes()
					}
				}
			case "later tagged position changed":
				later := atCommit.clone()
				position := later.positions[n.wallet]
				position.Amount = big.NewInt(precommitTestPairFirst - 1)
				later.positions[n.wallet] = position
				n.advance(precommitTestRevealBlock, precommitTestRevealTime, later)
			}
			n.stateAt[receipt.BlockHash] = atCommit
			proof, err := n.restart().VerifyPrecommit(t.Context(), n.request)
			require.ErrorContains(t, err, test.diagnostic)
			require.Equal(t, request.TxHash, proof.TxHash)
			require.Equal(t, 1, n.signed)
			require.Len(t, n.sent, 1)
			require.Nil(t, proof.LockWei)
		})
	}
}

func TestBondedV1PrecommitRejectsAnUnusableHeadBeforeSigning(t *testing.T) {
	for _, test := range []struct {
		name      string
		timestamp func(*precommitTestNode) uint64
		want      error
	}{
		{name: "backdated head", timestamp: func(_ *precommitTestNode) uint64 { return precommitTestInitialTime - 1 }, want: errBondedDeploymentCanonicalV1},
		{name: "head at deadline", timestamp: func(n *precommitTestNode) uint64 { return n.phase.Deadline }, want: errBondedV1Precommit},
	} {
		t.Run(test.name, func(t *testing.T) {
			n := newPrecommitTestNode(t, false)
			n.headers[n.head] = n.header(n.head, test.timestamp(n))
			_, err := n.CheckPrecommit(t.Context(), n.request)
			require.ErrorIs(t, err, test.want)
			_, err = n.CommitPrecommit(t.Context(), n.request)
			require.ErrorIs(t, err, test.want)
			require.Zero(t, n.signed)
			require.Empty(t, n.sent)
		})
	}
}

func TestBondedV1PrecommitRevealRechecksHeadMarginBeforeSigningAndReplay(t *testing.T) {
	n := newPrecommitTestNode(t, false)
	request := n.begin(t)
	n.addPrecommitBlock(request, 1, precommitTestCommitTime)
	_, err := n.CommitPrecommit(t.Context(), request)
	require.NoError(t, err)
	window, err := n.VerifyDisclosure(t.Context(), request)
	require.NoError(t, err)
	originalHead := n.headers[n.head]

	n.headers[n.head] = n.header(n.head, window.Cutoff-precommitTestMargin)
	_, err = n.VerifyDisclosure(t.Context(), request)
	require.ErrorIs(t, err, errBondedV1Disclosure)
	require.ErrorContains(t, err, "insufficient time")
	reveal, err := n.RevealPrecommit(t.Context(), request, common.Hash{})
	require.ErrorIs(t, err, errBondedV1Disclosure)
	require.Zero(t, reveal.TxHash)
	require.Equal(t, 1, n.signed)
	require.Len(t, n.sent, 1)

	n.headers[n.head] = originalHead
	reveal, err = n.RevealPrecommit(t.Context(), request, common.Hash{})
	require.ErrorIs(t, err, ErrBondedV1PrecommitUnconfirmed)
	require.NotZero(t, reveal.TxHash)
	require.Equal(t, 2, n.signed)
	require.Len(t, n.sent, 2)

	n.headers[n.head] = n.header(n.head, window.Cutoff)
	recovered, err := n.restart().RevealPrecommit(t.Context(), n.request, common.Hash{})
	require.ErrorIs(t, err, errBondedV1Disclosure)
	require.ErrorContains(t, err, "insufficient time")
	require.Equal(t, reveal.TxHash, recovered.TxHash)
	recovered, err = n.restart().VerifyPrecommitReveal(t.Context(), n.request, common.Hash{})
	require.ErrorIs(t, err, ErrBondedV1PrecommitUnconfirmed)
	require.Equal(t, reveal.TxHash, recovered.TxHash)
	require.Equal(t, 2, n.signed)
	require.Len(t, n.sent, 2)
}

func TestBondedV1PrecommitRevealRequiresExactCanonicalInclusion(t *testing.T) {
	for _, test := range []struct {
		name       string
		diagnostic string
	}{
		{name: "failed receipt", diagnostic: "included reveal is not the signed opening"},
		{name: "exclusive receipt cutoff", diagnostic: "disclosure flag and exclusive cutoff"},
		{name: "receipt before commitment", diagnostic: "commitment must precede the reveal"},
		{name: "orphaned reveal", diagnostic: "outside its confirmed block"},
		{name: "missing reveal event", diagnostic: "matching V1 receipt event is missing"},
		{name: "wrong revealed digest", diagnostic: "frozen roster does not carry the matching opening"},
		{name: "missing quorum event", diagnostic: "no unique canonical quorum closure"},
	} {
		t.Run(test.name, func(t *testing.T) {
			n := newPrecommitTestNode(t, false)
			request := n.begin(t)
			n.addPrecommitBlock(request, 1, precommitTestCommitTime)
			_, err := n.CommitPrecommit(t.Context(), request)
			require.NoError(t, err)
			reveal, err := n.RevealPrecommit(t.Context(), request, common.Hash{})
			require.ErrorIs(t, err, ErrBondedV1PrecommitUnconfirmed)
			timestamp := uint64(precommitTestRevealTime)
			if test.name == "exclusive receipt cutoff" {
				timestamp = n.tip().state.RevealCutoff
			}
			receipt := n.addRevealBlock(request, timestamp)
			switch test.name {
			case "failed receipt":
				receipt.Status = types.ReceiptStatusFailed
			case "receipt before commitment":
				prior := n.include(n.sent[1], bondedV1EvidenceActivated, types.ReceiptStatusSuccessful)
				require.Equal(t, reveal.TxHash, prior.TxHash)
			case "orphaned reveal":
				n.advance(precommitTestRevealBlock+1, timestamp+1, n.tip())
				n.headers[precommitTestRevealBlock] = n.header(precommitTestRevealBlock, timestamp+2)
			case "missing reveal event":
				receipt.Logs = nil
			case "wrong revealed digest":
				state := n.tip()
				assignment := state.assignments[n.wallet]
				assignment.Digest = common.Hash{6}
				state.assignments[n.wallet] = assignment
				n.stateAt[receipt.BlockHash] = state
			case "missing quorum event":
				n.events = slices.DeleteFunc(n.events, func(log types.Log) bool { return log.Topics[0] == bondedV1AdmissionClosedEvent })
			}
			proof, err := n.restart().VerifyPrecommitReveal(t.Context(), n.request, common.Hash{})
			require.ErrorContains(t, err, test.diagnostic)
			require.Equal(t, reveal.TxHash, proof.TxHash)
			require.Zero(t, proof.Digest)
			proof, err = n.restart().RevealPrecommit(t.Context(), n.request, common.Hash{})
			if test.name == "failed receipt" {
				require.ErrorContains(t, err, "reverted")
			} else {
				require.ErrorContains(t, err, test.diagnostic)
			}
			require.Equal(t, reveal.TxHash, proof.TxHash)
			require.Len(t, n.sent, 2)
			require.Equal(t, 2, n.signed)
		})
	}
}

func TestBondedV1PrecommitRevealUsesQuorumTransactionOrderWithinABlock(t *testing.T) {
	for _, test := range []struct {
		name        string
		quorumFirst bool
	}{
		{name: "closure first", quorumFirst: true},
		{name: "closure later"},
	} {
		t.Run(test.name, func(t *testing.T) {
			n := newPrecommitTestNode(t, false)
			request := n.begin(t)
			n.addPrecommitBlock(request, 0, precommitTestCommitTime)
			_, err := n.CommitPrecommit(t.Context(), request)
			require.NoError(t, err)
			partial := n.tip()

			// Sign while a confirmed closure exists, then replace that
			// closure with the reordered sibling/reveal block.
			n.headers[precommitTestRevealBlock] = n.header(precommitTestRevealBlock, precommitTestRevealTime)
			closed := partial.clone()
			n.addSiblingCommit(&closed, 0, precommitTestRevealBlock)
			n.advance(precommitTestRevealBlock, precommitTestRevealTime, closed)
			reveal, err := n.RevealPrecommit(t.Context(), request, common.Hash{})
			require.ErrorIs(t, err, ErrBondedV1PrecommitUnconfirmed)
			n.events = slices.DeleteFunc(n.events, func(log types.Log) bool { return log.BlockNumber == precommitTestRevealBlock })

			block, timestamp := uint64(precommitTestRevealBlock+1), uint64(precommitTestRevealTime+1)
			n.headers[block] = n.header(block, timestamp)
			if test.quorumFirst {
				n.addSiblingCommit(&partial, 0, block)
			}
			receipt := n.include(n.sent[1], block, types.ReceiptStatusSuccessful)
			assignment := partial.assignments[n.wallet]
			assignment.Phase, assignment.Digest = uint8(PhaseRevealed), request.Digest
			partial.assignments[n.wallet] = assignment
			n.addLog(receipt, n.job.Marketplace, bondedV1ResultRevealedEvent, n.wallet, request.Digest.Bytes())
			if !test.quorumFirst {
				n.addSiblingCommit(&partial, 0, block)
			}
			n.advance(block, timestamp, partial)
			proof, err := n.restart().VerifyPrecommitReveal(t.Context(), n.request, common.Hash{})
			if test.quorumFirst {
				require.NoError(t, err)
				require.Equal(t, receipt.BlockHash, proof.BlockHash)
				require.EqualValues(t, 1, proof.TxIndex)
			} else {
				require.ErrorContains(t, err, "quorum closure must precede the reveal")
				require.Zero(t, proof.BlockHash)
			}
			require.Equal(t, reveal.TxHash, proof.TxHash)
			require.Equal(t, 2, n.signed)
			require.Len(t, n.sent, 2)
		})
	}
}
