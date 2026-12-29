//go:build !tinygo

package sonic

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"
)

const (
	claimTestCreationBlock = 70
	claimTestIncludedBlock = 71
	claimTestHeadBlock     = 72
	claimTestBlockHash     = "0x440071"
	claimTestHeadHash      = "0x440072"
	claimTestTxIndex       = 2
	claimTestEventIndex    = 3
	claimTestProtectedV    = 2*readinessTestChainID + 35
)

type bondedClaimFixtureV1 struct {
	state       bondedClaimStateV1
	history     bondedClaimHistoryV1
	inclusion   bondedClaimInclusionV1
	transaction types.DynamicFeeTx
}

func newBondedClaimFixtureV1(t *testing.T, isReplacement bool) bondedClaimFixtureV1 {
	t.Helper()
	readiness := newBondedReadinessFixtureV1()
	state := bondedClaimStateV1{
		domain:          readiness.domain,
		checkpoint:      bondedClaimCheckpointV1{blockNumber: claimTestHeadBlock, blockHash: common.HexToHash(claimTestHeadHash)},
		chainTimestamp:  readinessTestTimestamp,
		creationBlock:   claimTestCreationBlock,
		generation:      1,
		claimDeadline:   readinessTestClaimEnd,
		jobID:           readiness.ready.claim.jobID,
		miner:           readiness.ready.claim.miner,
		assignmentPhase: PhaseReserved,
		isJobOpen:       true,
		isAdmissionOpen: true,
	}
	target := state.domain.marketplace
	transaction := types.DynamicFeeTx{
		ChainID: state.domain.chainID,
		To:      &target,
		Data:    encodeTestBondedClaimV1(t, state.jobID, readiness.ready.claim.proposal, isReplacement),
	}
	included := types.NewTx(&transaction)
	event := types.Log{
		Address: target,
		Topics: []common.Hash{
			crypto.Keccak256Hash([]byte("Claimed(bytes32,address)")),
			state.jobID,
			common.BytesToHash(state.miner[:]),
		},
		BlockNumber: claimTestIncludedBlock,
		TxHash:      included.Hash(),
		TxIndex:     claimTestTxIndex,
		BlockHash:   common.HexToHash(claimTestBlockHash),
		Index:       claimTestEventIndex,
	}
	receiptEvent := event
	receiptEvent.Topics = append([]common.Hash(nil), event.Topics...)
	return bondedClaimFixtureV1{
		state:   state,
		history: bondedClaimHistoryV1{checkpoint: state.checkpoint, claims: []types.Log{event}},
		inclusion: bondedClaimInclusionV1{
			transaction: included,
			sender:      state.miner,
			receipt: &types.Receipt{
				Status:           types.ReceiptStatusSuccessful,
				BlockNumber:      new(big.Int).SetUint64(event.BlockNumber),
				BlockHash:        event.BlockHash,
				TxHash:           included.Hash(),
				TransactionIndex: event.TxIndex,
				Logs:             []*types.Log{&receiptEvent},
			},
		},
		transaction: transaction,
	}
}

func encodeTestBondedClaimV1(t *testing.T, jobID, proposal common.Hash, isReplacement bool) []byte {
	t.Helper()
	hashType, err := abi.NewType("bytes32", "", nil)
	require.NoError(t, err)
	boolType, err := abi.NewType("bool", "", nil)
	require.NoError(t, err)
	arguments := abi.Arguments{{Type: hashType}, {Type: hashType}, {Type: boolType}}
	encoded, err := arguments.Pack(jobID, proposal, isReplacement)
	require.NoError(t, err)
	selector := crypto.Keccak256([]byte("claimBonded(bytes32,bytes32,bool)"))
	return append(selector[:4:4], encoded...)
}

func (fixture *bondedClaimFixtureV1) replaceTransaction(transaction *types.Transaction) {
	fixture.inclusion.transaction = transaction
	fixture.inclusion.receipt.TxHash = transaction.Hash()
	fixture.inclusion.receipt.Logs[0].TxHash = transaction.Hash()
	fixture.history.claims[len(fixture.history.claims)-1].TxHash = transaction.Hash()
}

func TestBondedClaimV1ProducesReadinessFromTheVerifiedClaim(t *testing.T) {
	for _, test := range []struct {
		name          string
		isReplacement bool
		isLegacy      bool
	}{
		{name: "ordinary"},
		{name: "replacement", isReplacement: true},
		{name: "protected legacy transaction", isLegacy: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newBondedClaimFixtureV1(t, test.isReplacement)
			if test.isLegacy {
				fixture.replaceTransaction(types.NewTx(&types.LegacyTx{
					To: fixture.transaction.To, Data: fixture.transaction.Data, V: big.NewInt(claimTestProtectedV),
				}))
			}
			event := fixture.inclusion.receipt.Logs[0]
			fixture.state.checkpoint = bondedClaimCheckpointV1{blockNumber: event.BlockNumber, blockHash: event.BlockHash}
			fixture.history.checkpoint = fixture.state.checkpoint
			unrelated := *event
			unrelated.Address = fixture.state.miner
			unrelated.Index--
			fixture.inclusion.receipt.Logs = []*types.Log{&unrelated, event}

			claim, err := verifyBondedClaimV1(fixture.state, fixture.history, fixture.inclusion)
			require.NoError(t, err)
			require.Equal(t, bondedReadinessClaimV1{
				jobID: fixture.state.jobID, miner: fixture.state.miner, generation: fixture.state.generation,
				proposal: common.HexToHash(readinessTestProposal), isReplacement: test.isReplacement,
			}, claim)

			request := newBondedReadinessFixtureV1()
			request.ready.claim = claim
			request.evidence.claim = claim
			request.evidence.chainTimestamp = fixture.state.chainTimestamp
			request.evidence.claimDeadline = fixture.state.claimDeadline
			digest, err := hashBondedReadinessV1(fixture.state.domain, request.ready, request.evidence)
			require.NoError(t, err)
			require.NotZero(t, digest)
			request.ready.claim.proposal = common.HexToHash(readinessTestOtherHash)
			digest, err = hashBondedReadinessV1(fixture.state.domain, request.ready, request.evidence)
			require.EqualError(t, err, readinessClaimMismatchError)
			require.Zero(t, digest)
		})
	}
}

func TestBondedClaimV1RejectsEarlierSameBlockClaim(t *testing.T) {
	old := newBondedClaimFixtureV1(t, false)
	current := newBondedClaimFixtureV1(t, true)
	current.transaction.Data = encodeTestBondedClaimV1(t, current.state.jobID, common.HexToHash(readinessTestOtherHash), true)
	current.replaceTransaction(types.NewTx(&current.transaction))
	current.history.claims[0].TxIndex += 2
	current.history.claims[0].Index++
	current.inclusion.receipt.TransactionIndex = current.history.claims[0].TxIndex
	current.inclusion.receipt.Logs[0].TxIndex = current.history.claims[0].TxIndex
	current.inclusion.receipt.Logs[0].Index = current.history.claims[0].Index
	current.history.claims = append(old.history.claims, current.history.claims...)
	current.state.generation++

	claim, err := verifyBondedClaimV1(current.state, current.history, current.inclusion)
	require.NoError(t, err)
	require.Equal(t, current.state.generation, claim.generation)
	require.Equal(t, common.HexToHash(readinessTestOtherHash), claim.proposal)
	require.True(t, claim.isReplacement)

	claim, err = verifyBondedClaimV1(current.state, current.history, old.inclusion)
	require.EqualError(t, err, bondedClaimReceiptErrorV1)
	require.Zero(t, claim)

	relabeled := current.inclusion
	relabeled.transaction = old.inclusion.transaction
	claim, err = verifyBondedClaimV1(current.state, current.history, relabeled)
	require.EqualError(t, err, bondedClaimReceiptErrorV1)
	require.Zero(t, claim)

	incomplete := current.history
	incomplete.claims = old.history.claims
	claim, err = verifyBondedClaimV1(current.state, incomplete, old.inclusion)
	require.EqualError(t, err, bondedClaimHistoryGenerationErrorV1)
	require.Zero(t, claim)

	fork := current.history
	fork.claims = append([]types.Log(nil), current.history.claims...)
	fork.claims[0].BlockHash = common.HexToHash("0x550071")
	claim, err = verifyBondedClaimV1(current.state, fork, current.inclusion)
	require.EqualError(t, err, bondedClaimHistoryOrderErrorV1)
	require.Zero(t, claim)

	duplicate := current.history
	duplicate.claims = append([]types.Log(nil), current.history.claims...)
	duplicate.claims[0].TxHash = duplicate.claims[1].TxHash
	claim, err = verifyBondedClaimV1(current.state, duplicate, current.inclusion)
	require.EqualError(t, err, bondedClaimHistoryOrderErrorV1)
	require.Zero(t, claim)

	unordered := current.history
	unordered.claims = []types.Log{current.history.claims[1], current.history.claims[0]}
	claim, err = verifyBondedClaimV1(current.state, unordered, current.inclusion)
	require.EqualError(t, err, bondedClaimHistoryOrderErrorV1)
	require.Zero(t, claim)

	sameTransactionIndex := current.history
	sameTransactionIndex.claims = append([]types.Log(nil), current.history.claims...)
	sameTransactionIndex.claims[0].TxIndex = current.history.claims[1].TxIndex
	claim, err = verifyBondedClaimV1(current.state, sameTransactionIndex, current.inclusion)
	require.EqualError(t, err, bondedClaimHistoryOrderErrorV1)
	require.Zero(t, claim)

	sameLogIndex := current.history
	sameLogIndex.claims = append([]types.Log(nil), current.history.claims...)
	sameLogIndex.claims[0].Index = current.history.claims[1].Index
	claim, err = verifyBondedClaimV1(current.state, sameLogIndex, current.inclusion)
	require.EqualError(t, err, bondedClaimHistoryOrderErrorV1)
	require.Zero(t, claim)
}

func TestBondedClaimV1RefusesInvalidStateAndHistory(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*bondedClaimFixtureV1)
		want   string
	}{
		{"missing marketplace", func(f *bondedClaimFixtureV1) { f.state.domain.marketplace = common.Address{} }, bondedClaimInvalidDomainErrorV1},
		{"closed job", func(f *bondedClaimFixtureV1) { f.state.isJobOpen = false }, bondedClaimInactiveErrorV1},
		{"closed admission", func(f *bondedClaimFixtureV1) { f.state.isAdmissionOpen = false }, bondedClaimInactiveErrorV1},
		{"released reservation", func(f *bondedClaimFixtureV1) { f.state.assignmentPhase = PhaseMissing }, bondedClaimInactiveErrorV1},
		{"deadline at checkpoint", func(f *bondedClaimFixtureV1) { f.state.chainTimestamp = f.state.claimDeadline }, bondedClaimInactiveErrorV1},
		{"different head hash", func(f *bondedClaimFixtureV1) { f.history.checkpoint.blockHash = f.history.claims[0].BlockHash }, bondedClaimHistoryCheckpointErrorV1},
		{"different head height", func(f *bondedClaimFixtureV1) { f.history.checkpoint.blockNumber++ }, bondedClaimHistoryCheckpointErrorV1},
		{"missing history", func(f *bondedClaimFixtureV1) { f.history.claims = nil }, bondedClaimHistoryGenerationErrorV1},
		{"missing generation", func(f *bondedClaimFixtureV1) { f.state.generation = 0 }, bondedClaimHistoryGenerationErrorV1},
		{"removed log", func(f *bondedClaimFixtureV1) { f.history.claims[0].Removed = true }, bondedClaimHistoryLogErrorV1},
		{"future log", func(f *bondedClaimFixtureV1) { f.history.claims[0].BlockNumber = f.state.checkpoint.blockNumber + 1 }, bondedClaimHistoryLogErrorV1},
		{"log before creation", func(f *bondedClaimFixtureV1) { f.history.claims[0].BlockNumber = f.state.creationBlock - 1 }, bondedClaimHistoryLogErrorV1},
		{"fork log at checkpoint height", func(f *bondedClaimFixtureV1) { f.history.claims[0].BlockNumber = f.state.checkpoint.blockNumber }, bondedClaimHistoryLogErrorV1},
		{"foreign emitter", func(f *bondedClaimFixtureV1) { f.history.claims[0].Address = f.state.miner }, bondedClaimHistoryLogErrorV1},
		{"foreign job", func(f *bondedClaimFixtureV1) {
			f.history.claims[0].Topics[1] = common.HexToHash(readinessTestOtherHash)
		}, bondedClaimHistoryLogErrorV1},
		{"noncanonical miner padding", func(f *bondedClaimFixtureV1) { f.history.claims[0].Topics[2][0] = 1 }, bondedClaimHistoryLogErrorV1},
		{"missing topic", func(f *bondedClaimFixtureV1) { f.history.claims[0].Topics = f.history.claims[0].Topics[:2] }, bondedClaimHistoryLogErrorV1},
		{"unexpected event data", func(f *bondedClaimFixtureV1) { f.history.claims[0].Data = []byte{0} }, bondedClaimHistoryLogErrorV1},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newBondedClaimFixtureV1(t, false)
			test.change(&fixture)
			claim, err := verifyBondedClaimV1(fixture.state, fixture.history, fixture.inclusion)
			require.EqualError(t, err, test.want)
			require.Zero(t, claim)
		})
	}
}

func TestBondedClaimV1RefusesInvalidDirectTransactions(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*types.DynamicFeeTx)
		want   string
	}{
		{"contract creation", func(tx *types.DynamicFeeTx) { tx.To = nil }, bondedClaimTransactionErrorV1},
		{"indirect call", func(tx *types.DynamicFeeTx) {
			target := common.HexToAddress(readinessTestOtherAddress)
			tx.To = &target
		}, bondedClaimTransactionErrorV1},
		{"nonzero value", func(tx *types.DynamicFeeTx) { tx.Value = big.NewInt(1) }, bondedClaimTransactionErrorV1},
		{"foreign chain", func(tx *types.DynamicFeeTx) { tx.ChainID = big.NewInt(readinessTestChainID + 1) }, bondedClaimTransactionChainErrorV1},
		{"wrong selector", func(tx *types.DynamicFeeTx) { tx.Data[0] ^= 1 }, bondedClaimCalldataErrorV1},
		{"truncated calldata", func(tx *types.DynamicFeeTx) { tx.Data = tx.Data[:len(tx.Data)-1] }, bondedClaimCalldataErrorV1},
		{"trailing calldata", func(tx *types.DynamicFeeTx) { tx.Data = append(tx.Data, 0) }, bondedClaimCalldataErrorV1},
		{"wrong job", func(tx *types.DynamicFeeTx) { tx.Data[4] ^= 1 }, bondedClaimCalldataErrorV1},
		{"zero proposal", func(tx *types.DynamicFeeTx) { clear(tx.Data[36:68]) }, bondedClaimProposalErrorV1},
		{"noncanonical bool padding", func(tx *types.DynamicFeeTx) {
			tx.Data[68] = 1
			tx.Data[len(tx.Data)-1] = 1
		}, bondedClaimProposalErrorV1},
		{"noncanonical bool value", func(tx *types.DynamicFeeTx) { tx.Data[len(tx.Data)-1] = 2 }, bondedClaimProposalErrorV1},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newBondedClaimFixtureV1(t, false)
			test.change(&fixture.transaction)
			fixture.replaceTransaction(types.NewTx(&fixture.transaction))
			claim, err := verifyBondedClaimV1(fixture.state, fixture.history, fixture.inclusion)
			require.EqualError(t, err, test.want)
			require.Zero(t, claim)
		})
	}

	fixture := newBondedClaimFixtureV1(t, false)
	fixture.replaceTransaction(types.NewTx(&types.LegacyTx{To: fixture.transaction.To, Data: fixture.transaction.Data}))
	claim, err := verifyBondedClaimV1(fixture.state, fixture.history, fixture.inclusion)
	require.EqualError(t, err, bondedClaimTransactionChainErrorV1)
	require.Zero(t, claim)
}

func TestBondedClaimV1RefusesInvalidInclusionAndReceipt(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*bondedClaimInclusionV1)
		want   string
	}{
		{"missing transaction", func(i *bondedClaimInclusionV1) { i.transaction = nil }, bondedClaimTransactionErrorV1},
		{"wrong sender", func(i *bondedClaimInclusionV1) { i.sender = common.HexToAddress(readinessTestOtherAddress) }, bondedClaimTransactionErrorV1},
		{"missing receipt", func(i *bondedClaimInclusionV1) { i.receipt = nil }, bondedClaimReceiptErrorV1},
		{"failed receipt", func(i *bondedClaimInclusionV1) { i.receipt.Status = types.ReceiptStatusFailed }, bondedClaimReceiptErrorV1},
		{"foreign receipt transaction", func(i *bondedClaimInclusionV1) { i.receipt.TxHash = common.HexToHash(readinessTestOtherHash) }, bondedClaimReceiptErrorV1},
		{"foreign receipt block", func(i *bondedClaimInclusionV1) { i.receipt.BlockHash = common.HexToHash(claimTestHeadHash) }, bondedClaimReceiptErrorV1},
		{"missing receipt height", func(i *bondedClaimInclusionV1) { i.receipt.BlockNumber = nil }, bondedClaimReceiptErrorV1},
		{"wrong receipt index", func(i *bondedClaimInclusionV1) { i.receipt.TransactionIndex++ }, bondedClaimReceiptErrorV1},
		{"missing Claimed event", func(i *bondedClaimInclusionV1) { i.receipt.Logs = nil }, bondedClaimReceiptEventErrorV1},
		{"removed Claimed event", func(i *bondedClaimInclusionV1) { i.receipt.Logs[0].Removed = true }, bondedClaimReceiptEventErrorV1},
		{"different event block", func(i *bondedClaimInclusionV1) { i.receipt.Logs[0].BlockHash = common.HexToHash(claimTestHeadHash) }, bondedClaimReceiptEventErrorV1},
		{"different event transaction", func(i *bondedClaimInclusionV1) { i.receipt.Logs[0].TxHash = common.HexToHash(readinessTestOtherHash) }, bondedClaimReceiptEventErrorV1},
		{"different event index", func(i *bondedClaimInclusionV1) { i.receipt.Logs[0].Index++ }, bondedClaimReceiptEventErrorV1},
		{"noncanonical receipt topic", func(i *bondedClaimInclusionV1) { i.receipt.Logs[0].Topics[2][0] = 1 }, bondedClaimReceiptEventErrorV1},
		{"ambiguous receipt", func(i *bondedClaimInclusionV1) {
			duplicate := *i.receipt.Logs[0]
			duplicate.Index++
			i.receipt.Logs = append(i.receipt.Logs, &duplicate)
		}, bondedClaimReceiptEventErrorV1},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newBondedClaimFixtureV1(t, false)
			test.change(&fixture.inclusion)
			claim, err := verifyBondedClaimV1(fixture.state, fixture.history, fixture.inclusion)
			require.EqualError(t, err, test.want)
			require.Zero(t, claim)
		})
	}
}
