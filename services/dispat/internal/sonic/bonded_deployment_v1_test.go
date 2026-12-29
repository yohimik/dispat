//go:build !tinygo

package sonic

import (
	"bytes"
	"context"
	"errors"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
	v1 "github.com/yohimik/dispat/services/dispat/internal/sonic/bindings/v1"
)

const (
	bondedV1TestCreationBlock = 20
	bondedV1TestConfirmed     = 40
	bondedV1TestChainID       = 2181
	bondedV1TestPrivateError  = "transport failure includes credential"
)

type bondedDeploymentTestCallV1 struct {
	to    common.Address
	input [4]byte
}

type bondedDeploymentTestReaderV1 struct {
	t              *testing.T
	chainID        *big.Int
	head           uint64
	checkpoint     common.Hash
	headers        map[uint64]*types.Header
	code           map[common.Address][]byte
	calls          map[bondedDeploymentTestCallV1][]byte
	receipts       map[common.Hash]*types.Receipt
	transactions   map[common.Hash]map[uint]*types.Transaction
	failRead       string
	checkpointRead int
	shouldReorg    bool
	vanishesAtEnd  bool
}

func (r *bondedDeploymentTestReaderV1) readError(method string) error {
	if r.failRead == method {
		return errors.New(bondedV1TestPrivateError)
	}
	return nil
}

func (r *bondedDeploymentTestReaderV1) ChainID(context.Context) (*big.Int, error) {
	return r.chainID, r.readError("chain ID")
}

func (r *bondedDeploymentTestReaderV1) BlockNumber(context.Context) (uint64, error) {
	return r.head, r.readError("head")
}

func (r *bondedDeploymentTestReaderV1) HeaderByNumber(_ context.Context, number *big.Int) (*types.Header, error) {
	key := number.Uint64()
	header := r.headers[key]
	if key == bondedV1TestConfirmed {
		r.checkpointRead++
		if r.vanishesAtEnd && r.checkpointRead > 1 {
			return nil, nil
		}
		if r.shouldReorg && r.checkpointRead > 1 {
			header = types.CopyHeader(header)
			header.Time++
		}
	}
	return header, r.readError("header")
}

func (r *bondedDeploymentTestReaderV1) CodeAtHash(_ context.Context, address common.Address, block common.Hash) ([]byte, error) {
	r.t.Helper()
	require.Equal(r.t, r.checkpoint, block)
	return r.code[address], r.readError("code")
}

func (r *bondedDeploymentTestReaderV1) CallContractAtHash(_ context.Context, call ethereum.CallMsg, block common.Hash) ([]byte, error) {
	r.t.Helper()
	require.Equal(r.t, r.checkpoint, block)
	require.NotNil(r.t, call.To)
	require.Len(r.t, call.Data, 4)
	return r.calls[bondedDeploymentTestCallV1{*call.To, [4]byte(call.Data)}], r.readError("call")
}

func (r *bondedDeploymentTestReaderV1) TransactionReceipt(_ context.Context, transaction common.Hash) (*types.Receipt, error) {
	return r.receipts[transaction], r.readError("receipt")
}

func (r *bondedDeploymentTestReaderV1) TransactionInBlock(_ context.Context, hash common.Hash, index uint) (*types.Transaction, error) {
	return r.transactions[hash][index], r.readError("transaction")
}

func (r *bondedDeploymentTestReaderV1) answers(address common.Address, methods map[string]common.Hash) {
	for name, word := range methods {
		selector := [4]byte(crypto.Keccak256([]byte(name + "()")))
		r.calls[bondedDeploymentTestCallV1{address, selector}] = word.Bytes()
	}
}

func deployBondedTestRuntimeV1(runtime string, shape v1.ExpectedCode, values map[string]common.Hash) []byte {
	code := hexutil.MustDecode(runtime)
	for _, immutable := range shape.Immutables {
		value := values[immutable.Name]
		for _, span := range immutable.Ranges {
			copy(code[span.Start:span.Start+span.Length], value[:])
		}
	}
	for _, link := range shape.Links {
		value := values[link.Library]
		for _, span := range link.Ranges {
			copy(code[span.Start:span.Start+span.Length], value[common.HashLength-common.AddressLength:])
		}
	}
	return code
}

func newBondedDeploymentFixtureV1(t *testing.T) (bondedDeploymentRecordV1, *bondedDeploymentTestReaderV1) {
	t.Helper()
	genesis := &types.Header{Number: new(big.Int)}
	creationHeader := &types.Header{Number: big.NewInt(bondedV1TestCreationBlock)}
	confirmed := &types.Header{Number: big.NewInt(bondedV1TestConfirmed)}
	r := &bondedDeploymentTestReaderV1{
		t: t, chainID: big.NewInt(bondedV1TestChainID), head: bondedV1TestConfirmed + scanConfirmationBlocks,
		checkpoint: confirmed.Hash(), headers: map[uint64]*types.Header{0: genesis, bondedV1TestCreationBlock: creationHeader, bondedV1TestConfirmed: confirmed},
		code: make(map[common.Address][]byte), calls: make(map[bondedDeploymentTestCallV1][]byte),
		receipts: make(map[common.Hash]*types.Receipt), transactions: map[common.Hash]map[uint]*types.Transaction{creationHeader.Hash(): {}},
	}
	market := common.HexToAddress("0x8e11111111111111111111111111111111111101")
	terms, _ := newBondedTimeoutFixtureV1(t)
	approved := bondedDeploymentRecordV1{
		chainID: big.NewInt(bondedV1TestChainID), genesis: genesis.Hash(), terms: terms,
		escrow: crypto.CreateAddress(market, 1), reputation: crypto.CreateAddress(market, 2), stake: crypto.CreateAddress(market, 3),
	}
	approved.marketplace.address = market
	approved.jury.address = common.HexToAddress("0x8e11111111111111111111111111111111111102")
	approved.settlement.address = common.HexToAddress("0x8e11111111111111111111111111111111111103")
	approved.admission.address = common.HexToAddress("0x8e11111111111111111111111111111111111104")
	approved.timeoutCharge.address = common.HexToAddress("0x8e11111111111111111111111111111111111105")
	for index, creation := range []*bondedCreationV1{&approved.marketplace, &approved.jury, &approved.settlement, &approved.admission, &approved.timeoutCharge} {
		tx := types.NewTx(&types.LegacyTx{Nonce: uint64(index), Data: []byte{0x60}})
		creation.transaction = tx.Hash()
		r.receipts[tx.Hash()] = &types.Receipt{
			Status: types.ReceiptStatusSuccessful, ContractAddress: creation.address, TxHash: tx.Hash(),
			BlockNumber: creationHeader.Number, BlockHash: creationHeader.Hash(), TransactionIndex: uint(index),
		}
		r.transactions[creationHeader.Hash()][uint(index)] = tx
	}
	marketWord := common.BytesToHash(market.Bytes())
	escrowWord := common.BytesToHash(approved.escrow.Bytes())
	stakeWord := common.BytesToHash(approved.stake.Bytes())
	juryWord := common.BytesToHash(approved.jury.address.Bytes())
	reputationWord := common.BytesToHash(approved.reputation.Bytes())
	treasuryWord := common.BytesToHash(terms.treasury.Bytes())
	settlementWord := common.BytesToHash(approved.settlement.address.Bytes())
	admissionWord := common.BytesToHash(approved.admission.address.Bytes())
	chargeWord := common.BytesToHash(approved.timeoutCharge.address.Bytes())
	commissionValue := common.BigToHash(terms.commissionValue)
	timing := common.BigToHash(terms.packedTiming)
	charge := common.BigToHash(big.NewInt(int64(terms.chargeBps)))
	share := common.BigToHash(big.NewInt(int64(terms.committerShareBps)))
	marketGetters := map[string]common.Hash{
		"escrow": escrowWord, "reputation": reputationWord, "stake": stakeWord, "jury": juryWord,
		"commissionKind": {}, "commissionValue": commissionValue, "bondedTiming": timing,
		"bondedTerms": terms.bondedTerms, "timeoutChargeBps": charge, "timeoutCommitterShareBps": share,
	}
	escrowGetters := map[string]common.Hash{"marketplace": marketWord, "treasury": treasuryWord, "commissionKind": {}, "commissionValue": commissionValue}
	marketGetters["src/DispatBondedSettlement.sol:DispatBondedSettlement"] = settlementWord
	marketGetters["src/v1/DispatBondedAdmissionV1.sol:DispatBondedAdmissionV1"] = admissionWord
	marketGetters["src/v1/DispatTimeoutChargeV1.sol:DispatTimeoutChargeV1"] = chargeWord
	r.code[market] = deployBondedTestRuntimeV1(v1.MarketplaceRuntime, v1.MarketplaceCode, marketGetters)
	r.code[approved.escrow] = deployBondedTestRuntimeV1(v1.EscrowRuntime, v1.EscrowCode, escrowGetters)
	r.code[approved.reputation] = deployBondedTestRuntimeV1(v1.ReputationRuntime, v1.ReputationCode, map[string]common.Hash{"marketplace": marketWord})
	r.code[approved.stake] = deployBondedTestRuntimeV1(v1.StakeRuntime, v1.StakeCode, map[string]common.Hash{"marketplace": marketWord})
	r.code[approved.jury.address] = hexutil.MustDecode(v1.JuryRuntime)
	r.code[approved.settlement.address] = deployBondedTestRuntimeV1(v1.SettlementRuntime, v1.SettlementCode, map[string]common.Hash{"libraryAddress": settlementWord})
	r.code[approved.admission.address] = deployBondedTestRuntimeV1(v1.AdmissionRuntime, v1.AdmissionCode, map[string]common.Hash{
		"libraryAddress": admissionWord, "src/DispatBondedSettlement.sol:DispatBondedSettlement": settlementWord,
		"src/v1/DispatTimeoutChargeV1.sol:DispatTimeoutChargeV1": chargeWord,
	})
	r.code[approved.timeoutCharge.address] = deployBondedTestRuntimeV1(v1.TimeoutChargeRuntime, v1.TimeoutChargeCode, map[string]common.Hash{"libraryAddress": chargeWord})
	marketGetters["protocolVersion"] = common.BigToHash(big.NewInt(1))
	r.answers(market, marketGetters)
	r.answers(approved.escrow, escrowGetters)
	r.answers(approved.reputation, map[string]common.Hash{"marketplace": marketWord})
	r.answers(approved.stake, map[string]common.Hash{"marketplace": marketWord, "jury": juryWord, "JURY_CODE_HASH": crypto.Keccak256Hash(r.code[approved.jury.address])})
	r.answers(approved.jury.address, map[string]common.Hash{"marketplace": marketWord, "stake": stakeWord, "NO_INPUTS": crypto.Keccak256Hash([]byte("dispat.jury.no-inputs"))})
	return approved, r
}

func TestBondedDeploymentV1VerifiesAtOneCheckpoint(t *testing.T) {
	approved, reader := newBondedDeploymentFixtureV1(t)
	code := bytes.Clone(reader.code[approved.marketplace.address])
	verified, err := verifyBondedDeploymentV1(t.Context(), reader, approved)
	require.NoError(t, err)
	require.Equal(t, bondedClaimCheckpointV1{bondedV1TestConfirmed, reader.checkpoint}, verified.checkpoint)
	require.Equal(t, uint64(bondedV1TestCreationBlock), verified.marketplaceCreationBlock)
	require.Equal(t, approved.marketplace.address, verified.domain.marketplace)
	require.Equal(t, approved.terms.bondedTerms, verified.domain.bondedTerms)
	require.Equal(t, 2, reader.checkpointRead)
	approved.chainID.SetUint64(1)
	require.Zero(t, verified.domain.chainID.Cmp(big.NewInt(bondedV1TestChainID)))
	require.Equal(t, code, reader.code[approved.marketplace.address])
}

func TestBondedDeploymentV1RejectsDifferentBuildsAndAddresses(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*bondedDeploymentRecordV1, *bondedDeploymentTestReaderV1)
		check  string
	}{
		{"approved record missing chain", func(a *bondedDeploymentRecordV1, _ *bondedDeploymentTestReaderV1) { a.chainID = nil }, "chain ID"},
		{"wrong endpoint chain", func(_ *bondedDeploymentRecordV1, r *bondedDeploymentTestReaderV1) { r.chainID.SetUint64(1) }, "chain ID"},
		{"wrong endpoint genesis", func(a *bondedDeploymentRecordV1, _ *bondedDeploymentTestReaderV1) { a.genesis[0] ^= 1 }, "genesis"},
		{"changed terms", func(a *bondedDeploymentRecordV1, _ *bondedDeploymentTestReaderV1) { a.terms.chargeBps++ }, "terms hash"},
		{"duplicate node", func(a *bondedDeploymentRecordV1, _ *bondedDeploymentTestReaderV1) {
			a.admission.address = a.settlement.address
		}, "distinct"},
		{"wrong constructor child", func(a *bondedDeploymentRecordV1, _ *bondedDeploymentTestReaderV1) { a.escrow[0] ^= 1 }, "constructor's children"},
		{"legacy runtime", func(a *bondedDeploymentRecordV1, r *bondedDeploymentTestReaderV1) {
			r.code[a.marketplace.address] = hexutil.MustDecode(bindings.MarketplaceRuntime)
		}, "runtime length"},
		{"unmasked runtime mutation", func(a *bondedDeploymentRecordV1, r *bondedDeploymentTestReaderV1) {
			r.code[a.timeoutCharge.address][0] ^= 1
		}, "DispatTimeoutChargeV1 runtime hash"},
		{"protocol version", func(a *bondedDeploymentRecordV1, r *bondedDeploymentTestReaderV1) {
			r.answers(a.marketplace.address, map[string]common.Hash{"protocolVersion": {}})
		}, "protocolVersion"},
		{"wrong jury pin", func(a *bondedDeploymentRecordV1, r *bondedDeploymentTestReaderV1) {
			r.answers(a.stake, map[string]common.Hash{"JURY_CODE_HASH": {}})
		}, "JURY_CODE_HASH"},
		{"wrong no-inputs", func(a *bondedDeploymentRecordV1, r *bondedDeploymentTestReaderV1) {
			r.answers(a.jury.address, map[string]common.Hash{"NO_INPUTS": {}})
		}, "NO_INPUTS"},
		{"wrong jury storage", func(a *bondedDeploymentRecordV1, r *bondedDeploymentTestReaderV1) {
			r.answers(a.jury.address, map[string]common.Hash{"stake": {}})
		}, "DispatJury.stake"},
		{"wrong treasury getter", func(a *bondedDeploymentRecordV1, r *bondedDeploymentTestReaderV1) {
			r.answers(a.escrow, map[string]common.Hash{"treasury": {}})
		}, "DispatEscrow.treasury"},
		{"wrong terms getter", func(a *bondedDeploymentRecordV1, r *bondedDeploymentTestReaderV1) {
			r.answers(a.marketplace.address, map[string]common.Hash{"bondedTerms": {}})
		}, "DispatMarketplaceV1.bondedTerms"},
	} {
		t.Run(test.name, func(t *testing.T) {
			approved, reader := newBondedDeploymentFixtureV1(t)
			test.change(&approved, reader)
			verified, err := verifyBondedDeploymentV1(t.Context(), reader, approved)
			require.ErrorIs(t, err, errBondedDeploymentIdentityV1)
			require.ErrorContains(t, err, test.check)
			require.Empty(t, verified)
		})
	}
}

func TestBondedDeploymentV1RejectsEveryLinkedAddressAndAlteredImmutable(t *testing.T) {
	for _, code := range []v1.ExpectedCode{v1.MarketplaceCode, v1.AdmissionCode} {
		for _, link := range code.Links {
			t.Run(code.Contract+" "+link.Library, func(t *testing.T) {
				approved, reader := newBondedDeploymentFixtureV1(t)
				address := approved.marketplace.address
				if code.Contract == v1.AdmissionCode.Contract {
					address = approved.admission.address
				}
				span := link.Ranges[len(link.Ranges)-1]
				reader.code[address][span.Start+span.Length-1] ^= 1
				_, err := verifyBondedDeploymentV1(t.Context(), reader, approved)
				require.ErrorIs(t, err, errBondedDeploymentIdentityV1)
				require.ErrorContains(t, err, link.Library)
			})
		}
	}
	for _, code := range []v1.ExpectedCode{v1.MarketplaceCode, v1.EscrowCode, v1.SettlementCode, v1.AdmissionCode, v1.TimeoutChargeCode} {
		for _, immutable := range code.Immutables {
			t.Run(code.Contract+" "+immutable.Name, func(t *testing.T) {
				approved, reader := newBondedDeploymentFixtureV1(t)
				addresses := map[string]common.Address{
					v1.MarketplaceCode.Contract: approved.marketplace.address, v1.EscrowCode.Contract: approved.escrow,
					v1.SettlementCode.Contract: approved.settlement.address, v1.AdmissionCode.Contract: approved.admission.address,
					v1.TimeoutChargeCode.Contract: approved.timeoutCharge.address,
				}
				span := immutable.Ranges[len(immutable.Ranges)-1]
				// Changing the high byte also tests canonical padding for narrow types and addresses.
				reader.code[addresses[code.Contract]][span.Start] ^= 1
				_, err := verifyBondedDeploymentV1(t.Context(), reader, approved)
				require.ErrorIs(t, err, errBondedDeploymentIdentityV1)
				require.ErrorContains(t, err, immutable.Name)
			})
		}
	}
}

func TestBondedDeploymentV1RejectsUnauthenticatedCreation(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*bondedDeploymentRecordV1, *bondedDeploymentTestReaderV1)
		class  error
		check  string
	}{
		{"duplicate creation", func(a *bondedDeploymentRecordV1, _ *bondedDeploymentTestReaderV1) {
			a.admission.transaction = a.settlement.transaction
		}, errBondedDeploymentIdentityV1, "duplicate creation"},
		{"missing creation", func(a *bondedDeploymentRecordV1, r *bondedDeploymentTestReaderV1) {
			delete(r.receipts, a.settlement.transaction)
		}, errBondedDeploymentCanonicalV1, "confirmed creation"},
		{"future creation", func(a *bondedDeploymentRecordV1, r *bondedDeploymentTestReaderV1) {
			r.receipts[a.jury.transaction].BlockNumber = big.NewInt(bondedV1TestConfirmed + 1)
		}, errBondedDeploymentCanonicalV1, "confirmed creation"},
		{"failed creation", func(a *bondedDeploymentRecordV1, r *bondedDeploymentTestReaderV1) {
			r.receipts[a.timeoutCharge.transaction].Status = types.ReceiptStatusFailed
		}, errBondedDeploymentIdentityV1, "approved transaction and address"},
		{"receipt transaction", func(a *bondedDeploymentRecordV1, r *bondedDeploymentTestReaderV1) {
			r.receipts[a.marketplace.transaction].TxHash = a.admission.transaction
		}, errBondedDeploymentIdentityV1, "approved transaction and address"},
		{"receipt address", func(a *bondedDeploymentRecordV1, r *bondedDeploymentTestReaderV1) {
			r.receipts[a.admission.transaction].ContractAddress = a.settlement.address
		}, errBondedDeploymentIdentityV1, "approved transaction and address"},
		{"orphaned block", func(a *bondedDeploymentRecordV1, r *bondedDeploymentTestReaderV1) {
			r.receipts[a.jury.transaction].BlockHash[0] ^= 1
		}, errBondedDeploymentCanonicalV1, "outside its confirmed block"},
		{"receipt index", func(a *bondedDeploymentRecordV1, r *bondedDeploymentTestReaderV1) {
			r.receipts[a.marketplace.transaction].TransactionIndex = 1
		}, errBondedDeploymentIdentityV1, "mismatched direct creation"},
		{"call, not creation", func(a *bondedDeploymentRecordV1, r *bondedDeploymentTestReaderV1) {
			receipt := r.receipts[a.marketplace.transaction]
			tx := types.NewTx(&types.LegacyTx{To: &a.marketplace.address})
			a.marketplace.transaction, receipt.TxHash = tx.Hash(), tx.Hash()
			r.receipts[tx.Hash()] = receipt
			r.transactions[receipt.BlockHash][receipt.TransactionIndex] = tx
		}, errBondedDeploymentIdentityV1, "mismatched direct creation"},
		{"invalid header", func(_ *bondedDeploymentRecordV1, r *bondedDeploymentTestReaderV1) {
			r.headers[bondedV1TestCreationBlock].Number = new(big.Int)
		}, errBondedDeploymentCanonicalV1, "mismatched block"},
		{"missing confirmed block", func(_ *bondedDeploymentRecordV1, r *bondedDeploymentTestReaderV1) {
			delete(r.headers, bondedV1TestConfirmed)
		}, errBondedDeploymentCanonicalV1, "mismatched block"},
		{"checkpoint absent on recheck", func(_ *bondedDeploymentRecordV1, r *bondedDeploymentTestReaderV1) { r.vanishesAtEnd = true }, errBondedDeploymentCanonicalV1, "mismatched block"},
		{"reorg during verification", func(_ *bondedDeploymentRecordV1, r *bondedDeploymentTestReaderV1) { r.shouldReorg = true }, errBondedDeploymentCanonicalV1, "changed during verification"},
	} {
		t.Run(test.name, func(t *testing.T) {
			approved, reader := newBondedDeploymentFixtureV1(t)
			test.change(&approved, reader)
			verified, err := verifyBondedDeploymentV1(t.Context(), reader, approved)
			require.ErrorIs(t, err, test.class)
			require.ErrorContains(t, err, test.check)
			require.Empty(t, verified)
		})
	}
}

func TestBondedDeploymentV1SanitizesEndpointFailures(t *testing.T) {
	for _, method := range []string{"chain ID", "head", "header", "code", "call", "receipt", "transaction"} {
		t.Run(method, func(t *testing.T) {
			approved, reader := newBondedDeploymentFixtureV1(t)
			reader.failRead = method
			_, err := verifyBondedDeploymentV1(t.Context(), reader, approved)
			require.ErrorIs(t, err, errBondedDeploymentCanonicalV1)
			require.NotContains(t, err.Error(), bondedV1TestPrivateError)
		})
	}
}
