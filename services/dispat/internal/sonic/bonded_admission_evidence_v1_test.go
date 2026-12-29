//go:build !tinygo

package sonic

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"math/big"
	"os"
	"testing"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"
	v1 "github.com/yohimik/dispat/services/dispat/internal/sonic/bindings/v1"
)

const (
	bondedV1EvidenceSignerEnv = "DISPAT_TEST_V1_EVIDENCE_SIGNER"
	bondedV1EvidenceTime      = 200
	bondedV1EvidenceCreated   = 21
	bondedV1EvidenceClaimed   = 22
	bondedV1EvidenceActivated = 23
	bondedV1EvidenceExecution = 136
	bondedV1EvidenceReserve   = 91
)

type bondedV1EvidenceNode struct {
	*bondedDeploymentTestReaderV1
	*BondedV1Adapter
	job                BondedV1JobRef
	miner              *ecdsa.PrivateKey
	owner              *ecdsa.PrivateKey
	wallet             common.Address
	jobData            v1.DispatMarketplaceJob
	state              v1.DispatBondedAdmissionV1State
	phase              v1.DispatVerificationAssignment
	round              v1.GetRoundOutput
	position           v1.ExecutionPositionsOutput
	funded             bool
	contribution, free *big.Int
	callsErr           string
	filterErr          bool
	knownErr           error
	broadcastErr       error
	filters            []ethereum.FilterQuery
	events             []types.Log
	sent               []*types.Transaction
	known              map[common.Hash]*types.Transaction
	signed             int
}

func newBondedV1EvidenceNode(t *testing.T) *bondedV1EvidenceNode {
	t.Helper()
	approved, reader := newBondedDeploymentFixtureV1(t)
	checkpoint := reader.headers[bondedV1TestConfirmed]
	checkpoint.Time = bondedV1EvidenceTime
	reader.checkpoint = checkpoint.Hash()
	miner, err := crypto.ToECDSA(bondedUintWordV1(1001).Bytes())
	require.NoError(t, err)
	owner, err := crypto.ToECDSA(bondedUintWordV1(1002).Bytes())
	require.NoError(t, err)
	wallet := crypto.PubkeyToAddress(miner.PublicKey)
	ref := BondedV1JobRef{ChainID: approved.chainID.Uint64(), Genesis: approved.genesis, Version: 1, Marketplace: approved.marketplace.address}
	journalDir := t.TempDir()
	require.NoError(t, os.Chmod(journalDir, 0700))
	a := &BondedV1Adapter{
		client:   &Client{cfg: Config{JournalDir: journalDir, SignerEnv: bondedV1EvidenceSignerEnv, MaximumGasWei: big.NewInt(500000)}, chainID: approved.chainID, market: ref.Marketplace},
		identity: ref, approved: approved, market: v1.NewMarketplace(), escrow: v1.NewEscrow(), vault: v1.NewStake(),
	}
	ref.JobID = common.HexToHash("0x77")
	n := &bondedV1EvidenceNode{
		bondedDeploymentTestReaderV1: reader, BondedV1Adapter: a, job: ref, miner: miner, owner: owner, wallet: wallet,
		jobData: v1.DispatMarketplaceJob{Spec: v1.MarketTypesJobSpec{Bonded: true, Matches: 3, MaximumMiners: 3, Timeout: 120,
			ExpiresAt: 1800, Reward: big.NewInt(100000), DisclosureWindow: 600}, Client: crypto.PubkeyToAddress(owner.PublicKey), Status: bondedV1StatusOpen},
		state:    v1.DispatBondedAdmissionV1State{ExecutionSeconds: bondedV1EvidenceExecution, PairingSeconds: 197},
		position: v1.ExecutionPositionsOutput{Amount: big.NewInt(0)}, funded: true, contribution: new(big.Int), free: big.NewInt(1000),
		known: make(map[common.Hash]*types.Transaction),
	}
	a.backend = n
	a.prepare = func(_ context.Context, key *ecdsa.PrivateKey, input []byte) (*types.Transaction, error) {
		n.signed++
		return n.sign(key, uint64(n.signed), input), nil
	}
	n.useSigner(miner)
	return n
}

func (n *bondedV1EvidenceNode) useSigner(key *ecdsa.PrivateKey) {
	n.t.Helper()
	n.t.Setenv(bondedV1EvidenceSignerEnv, hexutil.Encode(crypto.FromECDSA(key)))
}

func (n *bondedV1EvidenceNode) sign(key *ecdsa.PrivateKey, nonce uint64, input []byte) *types.Transaction {
	n.t.Helper()
	tx := types.NewTx(&types.LegacyTx{To: &n.job.Marketplace, Nonce: nonce, Data: input, Gas: 10000, GasPrice: big.NewInt(2)})
	signed, err := types.SignTx(tx, types.LatestSignerForChainID(n.approved.chainID), key)
	require.NoError(n.t, err)
	return signed
}

func (n *bondedV1EvidenceNode) CallContractAtHash(ctx context.Context, call ethereum.CallMsg, block common.Hash) ([]byte, error) {
	n.t.Helper()
	require.Equal(n.t, n.bondedDeploymentTestReaderV1.checkpoint, block)
	if len(call.Data) == 4 {
		return n.bondedDeploymentTestReaderV1.CallContractAtHash(ctx, call, block)
	}
	var contract *abi.ABI
	var err error
	switch *call.To {
	case n.job.Marketplace:
		contract, err = v1.MarketplaceMetaData.ParseABI()
	case n.approved.escrow:
		contract, err = v1.EscrowMetaData.ParseABI()
	case n.approved.stake:
		contract, err = v1.StakeMetaData.ParseABI()
	default:
		n.t.Fatalf("unexpected call target %s", call.To)
	}
	require.NoError(n.t, err)
	method, err := contract.MethodById(call.Data[:4])
	require.NoError(n.t, err)
	if n.callsErr == method.Name {
		return nil, errors.New(bondedV1TestPrivateError)
	}
	return n.answer(*method, call.Data[4:])
}

func (n *bondedV1EvidenceNode) answer(method abi.Method, input []byte) ([]byte, error) {
	switch method.Name {
	case "getJob":
		return method.Outputs.Pack(n.jobData)
	case "getRound":
		return method.Outputs.Pack(n.round.Arg0, n.round.Arg1, n.round.Arg2)
	case "getBondedAdmission":
		return method.Outputs.Pack(n.state)
	case "getAssignment":
		return method.Outputs.Pack(n.phase)
	case "executionPositions":
		return method.Outputs.Pack(n.position.State, n.position.Amount)
	case "createdBlock":
		return method.Outputs.Pack(uint64(bondedV1EvidenceCreated))
	case "isFunded":
		return method.Outputs.Pack(n.funded)
	case "contributions":
		return method.Outputs.Pack(n.contribution)
	case "free":
		return method.Outputs.Pack(n.free)
	case "stakeFor":
		args, err := method.Inputs.Unpack(input)
		require.NoError(n.t, err)
		amount := []int64{70, bondedV1EvidenceReserve, 80}[args[1].(*big.Int).Uint64()]
		return method.Outputs.Pack(big.NewInt(amount))
	case "bondedReadinessDigest":
		return method.Outputs.Pack(n.readinessDigest(input, method))
	default:
		n.t.Fatalf("unexpected call %s", method.Name)
		return nil, nil
	}
}

func (n *bondedV1EvidenceNode) readinessDigest(input []byte, method abi.Method) common.Hash {
	args, err := method.Inputs.Unpack(input)
	require.NoError(n.t, err)
	v := *abi.ConvertType(args[2], new(v1.DispatBondedAdmissionV1Readiness)).(*v1.DispatBondedAdmissionV1Readiness)
	claim := bondedReadinessClaimV1{jobID: args[0].([32]byte), miner: args[1].(common.Address), generation: v.Generation,
		proposal: v.Proposal, isReplacement: v.Replacement}
	digest, err := hashBondedReadinessV1(n.domain(), bondedReadinessV1{claim: claim, expiresAt: v.ExpiresAt, approval: v.Approval, inputs: v.Inputs},
		bondedReadinessEvidenceV1{claim: claim, chainTimestamp: 1, claimDeadline: v.ExpiresAt, isReserved: true, approval: v.Approval, usableInputs: v.Inputs})
	require.NoError(n.t, err)
	return digest
}

func (n *bondedV1EvidenceNode) FilterLogs(_ context.Context, query ethereum.FilterQuery) ([]types.Log, error) {
	n.filters = append(n.filters, query)
	if n.filterErr {
		return nil, errors.New(bondedV1TestPrivateError)
	}
	return n.events, nil
}

func (n *bondedV1EvidenceNode) TransactionByHash(_ context.Context, hash common.Hash) (*types.Transaction, bool, error) {
	if n.knownErr != nil {
		return nil, false, n.knownErr
	}
	if tx := n.known[hash]; tx != nil {
		return tx, true, nil
	}
	return nil, false, ethereum.NotFound
}

func (n *bondedV1EvidenceNode) SendTransaction(_ context.Context, tx *types.Transaction) error {
	n.sent = append(n.sent, tx)
	if n.broadcastErr != nil {
		return n.broadcastErr
	}
	n.known[tx.Hash()] = tx
	return nil
}

func (n *bondedV1EvidenceNode) include(tx *types.Transaction, number uint64, status uint64) *types.Receipt {
	header := n.headers[number]
	if header == nil {
		header = &types.Header{Number: new(big.Int).SetUint64(number), Time: uint64(bondedV1EvidenceTime) - 1}
		n.headers[number] = header
	}
	hash := header.Hash()
	if n.transactions[hash] == nil {
		n.transactions[hash] = make(map[uint]*types.Transaction)
	}
	index := uint(len(n.transactions[hash]))
	n.transactions[hash][index] = tx
	receipt := &types.Receipt{Status: status, TxHash: tx.Hash(), BlockHash: hash, BlockNumber: header.Number, TransactionIndex: index}
	n.receipts[tx.Hash()] = receipt
	return receipt
}

func (n *bondedV1EvidenceNode) eventFor(receipt *types.Receipt, contract common.Address, topic common.Hash, data []byte) *types.Log {
	log := &types.Log{Address: contract, Topics: []common.Hash{topic, n.job.JobID, common.BytesToHash(n.wallet.Bytes())}, Data: data,
		BlockNumber: receipt.BlockNumber.Uint64(), BlockHash: receipt.BlockHash, TxHash: receipt.TxHash,
		TxIndex: receipt.TransactionIndex, Index: receipt.TransactionIndex*10 + uint(len(receipt.Logs))}
	receipt.Logs = append(receipt.Logs, log)
	return log
}

func (n *bondedV1EvidenceNode) request(replacement bool) BondedV1ClaimRequest {
	return BondedV1ClaimRequest{Job: n.job, Miner: n.wallet, Generation: n.state.ClaimGeneration + 1,
		Proposal: common.HexToHash("0x1213"), IsReplacement: replacement}
}

func (n *bondedV1EvidenceNode) reserveClaim(request BondedV1ClaimRequest, tx *types.Transaction) BondedV1ClaimRequest {
	receipt := n.include(tx, bondedV1EvidenceClaimed, types.ReceiptStatusSuccessful)
	log := n.eventFor(receipt, n.job.Marketplace, bondedClaimedEventV1, nil)
	n.events = append(n.events, *log)
	n.phase = v1.DispatVerificationAssignment{Phase: uint8(PhaseReserved), Deadline: bondedV1EvidenceTime + 40}
	n.state.ClaimGeneration = request.Generation
	request.TxHash = tx.Hash()
	return request
}

func (n *bondedV1EvidenceNode) provisionalReadiness(request BondedV1ClaimRequest) BondedV1ReadinessRequest {
	n.t.Helper()
	ready := BondedV1ReadinessRequest{Claim: request, Approval: common.HexToHash("0xabcdef"), Inputs: common.HexToHash("0x1234"), ExpiresAt: bondedV1EvidenceTime + 20}
	n.useSigner(n.owner)
	var err error
	ready.Signature, err = n.SignReadiness(n.t.Context(), ready)
	require.NoError(n.t, err)
	n.useSigner(n.miner)
	return ready
}

func (n *bondedV1EvidenceNode) includeActivation(tx *types.Transaction) *types.Receipt {
	receipt := n.include(tx, bondedV1EvidenceActivated, types.ReceiptStatusSuccessful)
	n.phase = v1.DispatVerificationAssignment{Phase: uint8(PhaseExecuting), Deadline: n.headers[bondedV1EvidenceActivated].Time + bondedV1EvidenceExecution}
	n.position = v1.ExecutionPositionsOutput{State: bondedV1PositionReserved, Amount: big.NewInt(bondedV1EvidenceReserve)}
	n.eventFor(receipt, n.approved.stake, bondedV1ReservedEvent, common.BigToHash(n.position.Amount).Bytes())
	n.eventFor(receipt, n.job.Marketplace, bondedV1AssignedEvent, bondedUintWordV1(n.phase.Deadline).Bytes())
	return receipt
}

func TestBondedV1AdapterVerifiesCanonicalClaimHistory(t *testing.T) {
	for _, replacement := range []bool{false, true} {
		t.Run(map[bool]string{false: "original", true: "replacement"}[replacement], func(t *testing.T) {
			n := newBondedV1EvidenceNode(t)
			if replacement {
				n.round.Arg1 = []common.Address{common.HexToAddress("0x23")}
				n.state.FirstCommitAt, n.state.Vacancies = bondedV1EvidenceTime-16, 1
			}
			request := n.request(replacement)
			tx := n.sign(n.miner, 1, n.market.PackClaimBonded(n.job.JobID, request.Proposal, replacement))
			request = n.reserveClaim(request, tx)
			proof, err := n.VerifyClaim(t.Context(), request)
			require.NoError(t, err)
			require.Equal(t, request, proof.Request)
			require.Equal(t, n.bondedDeploymentTestReaderV1.checkpoint, proof.Checkpoint.BlockHash)
			require.Equal(t, uint64(bondedV1EvidenceClaimed), proof.BlockNumber)
			require.Equal(t, int64(bondedV1EvidenceReserve), proof.Admission.ReserveWei.Int64())
			require.Equal(t, uint64(bondedV1EvidenceCreated), n.filters[0].FromBlock.Uint64())
			require.Equal(t, uint64(bondedV1TestConfirmed), n.filters[0].ToBlock.Uint64())
		})
	}
	for _, test := range []struct {
		name  string
		alter func(*bondedV1EvidenceNode, *BondedV1ClaimRequest)
	}{
		{"missing page", func(n *bondedV1EvidenceNode, _ *BondedV1ClaimRequest) { n.filterErr = true }},
		{"absent history", func(n *bondedV1EvidenceNode, _ *BondedV1ClaimRequest) { n.events = nil }},
		{"receipt transport error", func(n *bondedV1EvidenceNode, _ *BondedV1ClaimRequest) { n.failRead = "receipt" }},
		{"malformed receipt", func(n *bondedV1EvidenceNode, r *BondedV1ClaimRequest) { n.receipts[r.TxHash].BlockNumber = nil }},
		{"missing canonical header", func(n *bondedV1EvidenceNode, _ *BondedV1ClaimRequest) { delete(n.headers, bondedV1EvidenceClaimed) }},
		{"included transaction missing", func(n *bondedV1EvidenceNode, r *BondedV1ClaimRequest) {
			delete(n.transactions, n.receipts[r.TxHash].BlockHash)
		}},
		{"included transaction unavailable", func(n *bondedV1EvidenceNode, _ *BondedV1ClaimRequest) {
			n.failRead = "transaction"
			n.receipts[n.events[0].TxHash].BlockNumber = big.NewInt(bondedV1EvidenceClaimed)
		}},
		{"unknown creation block", func(n *bondedV1EvidenceNode, _ *BondedV1ClaimRequest) { n.callsErr = "createdBlock" }},
		{"same block superseded", func(n *bondedV1EvidenceNode, r *BondedV1ClaimRequest) {
			newer := n.request(false)
			newer.Proposal[0] ^= 1
			n.reserveClaim(newer, n.sign(n.miner, 2, n.market.PackClaimBonded(n.job.JobID, newer.Proposal, false)))
			r.Generation = newer.Generation
		}},
		{"released", func(n *bondedV1EvidenceNode, _ *BondedV1ClaimRequest) { n.phase.Phase = uint8(PhaseMissing) }},
		{"deadline equality", func(n *bondedV1EvidenceNode, _ *BondedV1ClaimRequest) { n.phase.Deadline = bondedV1EvidenceTime }},
		{"changed proposal", func(_ *bondedV1EvidenceNode, r *BondedV1ClaimRequest) { r.Proposal[0] ^= 1 }},
		{"position mismatch", func(n *bondedV1EvidenceNode, _ *BondedV1ClaimRequest) { n.events[0].Index++ }},
		{"duplicate log", func(n *bondedV1EvidenceNode, _ *BondedV1ClaimRequest) { n.events = append(n.events, n.events[0]) }},
		{"wrong block", func(n *bondedV1EvidenceNode, r *BondedV1ClaimRequest) { n.receipts[r.TxHash].BlockHash[0] ^= 1 }},
	} {
		t.Run(test.name, func(t *testing.T) {
			n := newBondedV1EvidenceNode(t)
			r := n.request(false)
			r = n.reserveClaim(r, n.sign(n.miner, 1, n.market.PackClaimBonded(n.job.JobID, r.Proposal, false)))
			test.alter(n, &r)
			proof, err := n.VerifyClaim(t.Context(), r)
			require.Error(t, err)
			require.Empty(t, proof)
		})
	}
}

func TestBondedV1AdapterAuthenticatesReadinessAndAssignedReceipt(t *testing.T) {
	t.Run("canonical terminal delivery", checkBondedV1TerminalDelivery)
	t.Run("live admission and endpoint refusals", checkBondedV1AdmissionReads)
	t.Run("EOA readiness refusals", checkBondedV1ReadinessRefusals)
	for _, test := range []struct {
		name  string
		alter func(*bondedV1EvidenceNode, *BondedV1ReadinessRequest, *types.Receipt)
		want  string
	}{
		{"confirmed EOA activation", nil, ""},
		{"changed activation calldata", func(_ *bondedV1EvidenceNode, r *BondedV1ReadinessRequest, _ *types.Receipt) { r.Approval[0] ^= 1 }, "authorized direct call"},
		{"unavailable on-chain readiness digest", func(n *bondedV1EvidenceNode, _ *BondedV1ReadinessRequest, _ *types.Receipt) {
			n.callsErr = "bondedReadinessDigest"
		}, "contract state"},
		{"wrong assigned deadline", func(_ *bondedV1EvidenceNode, _ *BondedV1ReadinessRequest, r *types.Receipt) { r.Logs[1].Data[31] ^= 1 }, "assigned deadline"},
		{"wrong assigned miner", func(_ *bondedV1EvidenceNode, _ *BondedV1ReadinessRequest, r *types.Receipt) {
			r.Logs[1].Topics[2][0] ^= 1
		}, "mismatched V1 receipt event"},
		{"wrong reserve amount", func(_ *bondedV1EvidenceNode, _ *BondedV1ReadinessRequest, r *types.Receipt) { r.Logs[0].Data[31] ^= 1 }, "reserve event differs"},
		{"wrong reserve emitter", func(_ *bondedV1EvidenceNode, _ *BondedV1ReadinessRequest, r *types.Receipt) {
			r.Logs[0].Address[0] ^= 1
		}, "event is missing"},
		{"reserve tag retired", func(n *bondedV1EvidenceNode, _ *BondedV1ReadinessRequest, _ *types.Receipt) { n.position.State++ }, "no reserved position"},
		{"assignment deadline changed", func(n *bondedV1EvidenceNode, _ *BondedV1ReadinessRequest, _ *types.Receipt) { n.phase.Deadline++ }, "no matching live execution"},
		{"generation changed", func(n *bondedV1EvidenceNode, _ *BondedV1ReadinessRequest, _ *types.Receipt) {
			n.state.ClaimGeneration++
		}, "no matching live execution"},
		{"saved claim differs", func(_ *bondedV1EvidenceNode, r *BondedV1ReadinessRequest, _ *types.Receipt) { r.Claim.TxHash[0] ^= 1 }, "activation names a different claim"},
		{"contract client", func(n *bondedV1EvidenceNode, _ *BondedV1ReadinessRequest, _ *types.Receipt) {
			n.code[n.jobData.Client] = []byte{1}
		}, "EOA job client"},
		{"duplicate assigned", func(_ *bondedV1EvidenceNode, _ *BondedV1ReadinessRequest, r *types.Receipt) {
			r.Logs = append(r.Logs, r.Logs[1])
		}, "ambiguous or mismatched"},
		{"orphaned activation", func(_ *bondedV1EvidenceNode, _ *BondedV1ReadinessRequest, r *types.Receipt) { r.BlockHash[0] ^= 1 }, "outside its confirmed block"},
		{"unconfirmed activation", func(_ *bondedV1EvidenceNode, _ *BondedV1ReadinessRequest, r *types.Receipt) {
			r.BlockNumber = big.NewInt(bondedV1TestConfirmed + 1)
		}, "above the confirmed checkpoint"},
	} {
		t.Run(test.name, func(t *testing.T) {
			n := newBondedV1EvidenceNode(t)
			r := n.request(false)
			r = n.reserveClaim(r, n.sign(n.miner, 1, n.market.PackClaimBonded(n.job.JobID, r.Proposal, false)))
			ready := n.provisionalReadiness(r)
			require.NoError(t, n.VerifyReadiness(t.Context(), ready))
			changed := ready
			changed.Inputs[0] ^= 1
			require.ErrorIs(t, n.VerifyReadiness(t.Context(), changed), errBondedV1Readiness)
			tx := n.sign(n.miner, 2, n.market.PackActivateBonded(n.job.JobID, ready.contractTuple(), ready.Signature))
			receipt := n.includeActivation(tx)
			if test.alter != nil {
				test.alter(n, &ready, receipt)
			}
			proof, err := n.VerifyActivation(t.Context(), ready, tx.Hash())
			if test.want != "" {
				require.ErrorContains(t, err, test.want)
				require.Empty(t, proof)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tx.Hash(), proof.TxHash)
			require.Equal(t, n.phase.Deadline, proof.Deadline)
			require.Equal(t, uint64(bondedV1EvidenceActivated), proof.BlockNumber)
			require.Equal(t, int64(bondedV1EvidenceReserve), proof.ReserveWei.Int64())
			require.Empty(t, n.sent)
		})
	}
}

func checkBondedV1TerminalDelivery(t *testing.T) {
	n := newBondedV1EvidenceNode(t)
	delivery, err := n.Delivery(t.Context(), n.job, n.wallet)
	require.NoError(t, err)
	require.False(t, delivery.IsTerminal)
	n.jobData.Status, n.state.ClaimGeneration = bondedV1StatusAccepted, 3
	n.jobData.Result = common.HexToHash("0x1234")
	n.phase.Phase, n.phase.Digest = uint8(PhaseRevealed), n.jobData.Result
	delivery, err = n.Delivery(t.Context(), n.job, n.wallet)
	require.NoError(t, err)
	require.True(t, delivery.IsTerminal)
	require.True(t, delivery.IsPaid)
	require.Equal(t, uint64(3), delivery.Generation)
	require.Equal(t, n.jobData.Result, delivery.Digest)
	require.Equal(t, n.bondedDeploymentTestReaderV1.checkpoint, delivery.Checkpoint.BlockHash)
	n.phase.Digest[0] ^= 1
	delivery, err = n.Delivery(t.Context(), n.job, n.wallet)
	require.NoError(t, err)
	require.True(t, delivery.IsTerminal)
	require.False(t, delivery.IsPaid)
	require.Zero(t, delivery.Digest)
}

func checkBondedV1AdmissionReads(t *testing.T) {
	n := newBondedV1EvidenceNode(t)
	a, err := n.Admission(t.Context(), n.job, n.wallet)
	require.NoError(t, err)
	require.True(t, a.OriginalAvailable)
	require.False(t, a.ReplacementAvailable)
	require.Equal(t, n.phase.Deadline, a.Deadline)
	require.Equal(t, n.approved.terms.bondedTerms, n.BondedTerms())
	dir, err := n.JournalDir()
	require.NoError(t, err)
	require.Equal(t, n.client.cfg.JournalDir, dir)
	for _, method := range []string{"getJob", "getAssignment", "getBondedAdmission", "getRound", "isFunded", "contributions", "free", "stakeFor"} {
		t.Run(method, func(t *testing.T) {
			n.callsErr = method
			_, err := n.Admission(t.Context(), n.job, n.wallet)
			require.ErrorIs(t, err, errBondedDeploymentCanonicalV1)
			require.NotContains(t, err.Error(), bondedV1TestPrivateError)
		})
	}
	n.callsErr = ""
	_, err = n.Admission(t.Context(), n.job, common.Address{})
	require.ErrorIs(t, err, errBondedV1Admission)
	other := n.job
	other.Genesis[0] ^= 1
	_, err = n.Admission(t.Context(), other, n.wallet)
	require.ErrorIs(t, err, errBondedV1Selection)
	n.jobData.Spec.Bonded = false
	_, err = n.Admission(t.Context(), n.job, n.wallet)
	require.ErrorIs(t, err, errBondedV1Admission)
	n.jobData.Spec.Bonded = true
	n.funded = false
	a, err = n.Admission(t.Context(), n.job, n.wallet)
	require.NoError(t, err)
	require.False(t, a.OriginalAvailable)
	n.funded = true
	n.free.SetInt64(90)
	a, err = n.Admission(t.Context(), n.job, n.wallet)
	require.NoError(t, err)
	require.False(t, a.OriginalAvailable)
	n.free.SetInt64(1000)
	n.jobData.Spec.ExpiresAt = bondedV1EvidenceTime + 1
	a, err = n.Admission(t.Context(), n.job, n.wallet)
	require.NoError(t, err)
	require.False(t, a.OriginalAvailable)
	n.round.Arg2 = true
	a, err = n.Admission(t.Context(), n.job, n.wallet)
	require.NoError(t, err)
	require.False(t, a.IsAdmissionOpen)
}

func checkBondedV1ReadinessRefusals(t *testing.T) {
	n := newBondedV1EvidenceNode(t)
	r := n.request(false)
	r = n.reserveClaim(r, n.sign(n.miner, 1, n.market.PackClaimBonded(n.job.JobID, r.Proposal, false)))
	ready := n.provisionalReadiness(r)
	_, err := n.SignReadiness(t.Context(), ready)
	require.ErrorContains(t, err, "not the job client")
	n.useSigner(n.owner)
	n.code[n.jobData.Client] = []byte{1}
	_, err = n.SignReadiness(t.Context(), ready)
	require.ErrorContains(t, err, "requires an EOA")
	delete(n.code, n.jobData.Client)
	expired := ready
	expired.ExpiresAt = bondedV1EvidenceTime
	_, err = n.SignReadiness(t.Context(), expired)
	require.ErrorIs(t, err, errBondedV1Readiness)
	require.ErrorIs(t, n.VerifyReadiness(t.Context(), expired), errBondedV1Readiness)
	n.phase.Phase = uint8(PhaseMissing)
	_, err = n.SignReadiness(t.Context(), ready)
	require.ErrorIs(t, err, errBondedV1Claim)
}
