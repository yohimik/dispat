//go:build !tinygo

package sonic

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	v1 "github.com/yohimik/dispat/services/dispat/internal/sonic/bindings/v1"
)

const (
	bondedV1SettlementLink = "src/DispatBondedSettlement.sol:DispatBondedSettlement"
	bondedV1AdmissionLink  = "src/v1/DispatBondedAdmissionV1.sol:DispatBondedAdmissionV1"
	bondedV1ChargeLink     = "src/v1/DispatTimeoutChargeV1.sol:DispatTimeoutChargeV1"

	bondedV1ImmutableAddress = "address"
	bondedV1ImmutableUint8   = "uint8"
	bondedV1ImmutableUint16  = "uint16"
	bondedV1ImmutableUint256 = "uint256"
	bondedV1ImmutableBytes32 = "bytes32"
	bondedV1LibrarySelf      = "libraryAddress"

	// The marketplace constructor creates these three children in this order.
	bondedV1EscrowNonce     = 1
	bondedV1ReputationNonce = 2
	bondedV1StakeNonce      = 3
)

var (
	errBondedDeploymentIdentityV1  = errors.New("SONIC_V1_IDENTITY: Sonic deployment verification failed")
	errBondedDeploymentCanonicalV1 = errors.New("SONIC_V1_CANONICAL: Sonic canonical evidence is unavailable or has changed")
)

// bondedDeploymentReaderV1 is the configured endpoint. Calls and code reads use
// one confirmed block hash. Headers and transaction bodies cross-check receipts
// from that same endpoint.
type bondedDeploymentReaderV1 interface {
	ChainID(context.Context) (*big.Int, error)
	BlockNumber(context.Context) (uint64, error)
	HeaderByNumber(context.Context, *big.Int) (*types.Header, error)
	CodeAtHash(context.Context, common.Address, common.Hash) ([]byte, error)
	CallContractAtHash(context.Context, ethereum.CallMsg, common.Hash) ([]byte, error)
	TransactionReceipt(context.Context, common.Hash) (*types.Receipt, error)
	TransactionInBlock(context.Context, common.Hash, uint) (*types.Transaction, error)
}

type bondedCreationV1 struct {
	address     common.Address
	transaction common.Hash
}

// bondedDeploymentRecordV1 is the selected, approved deployment identity.
// Discovering addresses on the endpoint cannot populate this record.
type bondedDeploymentRecordV1 struct {
	chainID       *big.Int
	genesis       common.Hash
	marketplace   bondedCreationV1
	jury          bondedCreationV1
	settlement    bondedCreationV1
	admission     bondedCreationV1
	timeoutCharge bondedCreationV1
	escrow        common.Address
	reputation    common.Address
	stake         common.Address
	terms         bondedTimeoutTermsV1
}

type verifiedBondedDeploymentV1 struct {
	domain                   bondedReadinessDomainV1
	checkpoint               bondedClaimCheckpointV1
	marketplaceCreationBlock uint64
}

type bondedImmutableV1 struct {
	kind string
	word common.Hash
}

type bondedGetterV1 struct {
	name  string
	input []byte
	word  common.Hash
}

type bondedComponentV1 struct {
	address    common.Address
	code       v1.ExpectedCode
	immutables map[string]bondedImmutableV1
	links      map[string]common.Address
	getters    []bondedGetterV1
}

// verifyBondedDeploymentV1 establishes identity at a confirmed checkpoint. The
// V1 runtime and exact links pin both the timeout debit/allocation rule and the
// admission reserve-floor rule in addition to the constructor terms.
func verifyBondedDeploymentV1(ctx context.Context, reader bondedDeploymentReaderV1, approved bondedDeploymentRecordV1) (verifiedBondedDeploymentV1, error) {
	return verifyBondedDeploymentWithEvidenceV1(ctx, reader, approved, nil)
}

func verifyBondedDeploymentWithEvidenceV1(ctx context.Context, reader bondedDeploymentReaderV1, approved bondedDeploymentRecordV1, extra func(context.Context, bondedClaimCheckpointV1) error) (verifiedBondedDeploymentV1, error) {
	var verified verifiedBondedDeploymentV1
	if err := validateBondedDeploymentRecordV1(approved); err != nil {
		return verified, err
	}
	chainID, err := reader.ChainID(ctx)
	if err != nil {
		return verified, bondedDeploymentReadErrorV1("chain ID", err)
	}
	if chainID == nil || chainID.Cmp(approved.chainID) != 0 {
		return verified, fmt.Errorf("%w: chain ID differs from the approved deployment", errBondedDeploymentIdentityV1)
	}
	genesis, err := readBondedHeaderV1(ctx, reader, 0)
	if err != nil {
		return verified, err
	}
	if genesis.Hash() != approved.genesis {
		return verified, fmt.Errorf("%w: genesis hash differs from the approved deployment", errBondedDeploymentIdentityV1)
	}
	head, err := reader.BlockNumber(ctx)
	if err != nil {
		return verified, bondedDeploymentReadErrorV1("head block", err)
	}
	header, err := readBondedHeaderV1(ctx, reader, bondedV1ConfirmedBlock(head))
	if err != nil {
		return verified, err
	}
	checkpoint := bondedClaimCheckpointV1{blockNumber: header.Number.Uint64(), blockHash: header.Hash()}
	for _, component := range bondedDeploymentComponentsV1(approved) {
		if err := verifyBondedComponentV1(ctx, reader, checkpoint.blockHash, component); err != nil {
			return verified, err
		}
	}
	marketCreationBlock, err := verifyBondedCreationsV1(ctx, reader, approved, checkpoint)
	if err != nil {
		return verified, err
	}
	if extra != nil {
		if err := extra(ctx, checkpoint); err != nil {
			return verified, err
		}
	}
	header, err = readBondedHeaderV1(ctx, reader, checkpoint.blockNumber)
	if err != nil {
		return verified, err
	}
	if header.Hash() != checkpoint.blockHash {
		return verified, fmt.Errorf("%w: confirmed block %d changed during verification", errBondedDeploymentCanonicalV1, checkpoint.blockNumber)
	}
	return verifiedBondedDeploymentV1{
		domain: bondedReadinessDomainV1{
			chainID: new(big.Int).Set(approved.chainID), marketplace: approved.marketplace.address, bondedTerms: approved.terms.bondedTerms,
		},
		checkpoint: checkpoint, marketplaceCreationBlock: marketCreationBlock,
	}, nil
}

func validateBondedDeploymentRecordV1(approved bondedDeploymentRecordV1) error {
	if !isBondedTimeoutUint256V1(approved.chainID) || approved.chainID.Sign() <= zeroReadinessChainIDSign || approved.genesis == (common.Hash{}) {
		return fmt.Errorf("%w: invalid approved chain ID or genesis hash", errBondedDeploymentIdentityV1)
	}
	if _, err := verifyBondedTimeoutTermsV1(approved.terms); err != nil {
		return fmt.Errorf("%w: %w", errBondedDeploymentIdentityV1, err)
	}
	addresses := []common.Address{
		approved.marketplace.address, approved.jury.address, approved.settlement.address, approved.admission.address,
		approved.timeoutCharge.address, approved.escrow, approved.reputation, approved.stake, approved.terms.treasury,
	}
	seen := make(map[common.Address]bool, len(addresses))
	for _, address := range addresses {
		if address == (common.Address{}) || seen[address] {
			return fmt.Errorf("%w: approved contracts and treasury must have distinct nonzero addresses", errBondedDeploymentIdentityV1)
		}
		seen[address] = true
	}
	market := approved.marketplace.address
	if approved.escrow != crypto.CreateAddress(market, bondedV1EscrowNonce) ||
		approved.reputation != crypto.CreateAddress(market, bondedV1ReputationNonce) ||
		approved.stake != crypto.CreateAddress(market, bondedV1StakeNonce) {
		return fmt.Errorf("%w: escrow, reputation and stake must be the marketplace constructor's children", errBondedDeploymentIdentityV1)
	}
	return nil
}

func bondedDeploymentComponentsV1(approved bondedDeploymentRecordV1) []bondedComponentV1 {
	marketplace := v1.NewMarketplace()
	escrow := v1.NewEscrow()
	stake := v1.NewStake()
	jury := v1.NewJury()
	reputation := v1.NewReputation()
	market := approved.marketplace.address
	terms := approved.terms
	kind := common.Hash{common.HashLength - 1: terms.commissionKind}
	commission := common.BigToHash(terms.commissionValue)
	timing := common.BigToHash(terms.packedTiming)
	charge := bondedUintWordV1(uint64(terms.chargeBps))
	share := bondedUintWordV1(uint64(terms.committerShareBps))
	return []bondedComponentV1{
		{
			address: market, code: v1.MarketplaceCode,
			immutables: map[string]bondedImmutableV1{
				"escrow": bondedAddressImmutableV1(approved.escrow), "reputation": bondedAddressImmutableV1(approved.reputation),
				"stake": bondedAddressImmutableV1(approved.stake), "jury": bondedAddressImmutableV1(approved.jury.address),
				"commissionKind": {bondedV1ImmutableUint8, kind}, "commissionValue": {bondedV1ImmutableUint256, commission},
				"bondedTiming": {bondedV1ImmutableUint256, timing}, "bondedTerms": {bondedV1ImmutableBytes32, terms.bondedTerms},
				"timeoutChargeBps": {bondedV1ImmutableUint16, charge}, "timeoutCommitterShareBps": {bondedV1ImmutableUint16, share},
			},
			links: map[string]common.Address{
				bondedV1SettlementLink: approved.settlement.address, bondedV1AdmissionLink: approved.admission.address,
				bondedV1ChargeLink: approved.timeoutCharge.address,
			},
			getters: []bondedGetterV1{
				{"protocolVersion", marketplace.PackProtocolVersion(), bondedUintWordV1(bondedTimeoutProtocolVersionV1)},
				{"escrow", marketplace.PackEscrow(), bondedAddressWordV1(approved.escrow)},
				{"reputation", marketplace.PackReputation(), bondedAddressWordV1(approved.reputation)},
				{"stake", marketplace.PackStake(), bondedAddressWordV1(approved.stake)},
				{"jury", marketplace.PackJury(), bondedAddressWordV1(approved.jury.address)},
				{"commissionKind", marketplace.PackCommissionKind(), kind},
				{"commissionValue", marketplace.PackCommissionValue(), commission},
				{"bondedTiming", marketplace.PackBondedTiming(), timing},
				{"bondedTerms", marketplace.PackBondedTerms(), terms.bondedTerms},
				{"timeoutChargeBps", marketplace.PackTimeoutChargeBps(), charge},
				{"timeoutCommitterShareBps", marketplace.PackTimeoutCommitterShareBps(), share},
			},
		},
		{
			address: approved.escrow, code: v1.EscrowCode,
			immutables: map[string]bondedImmutableV1{
				"marketplace": bondedAddressImmutableV1(market), "treasury": bondedAddressImmutableV1(terms.treasury),
				"commissionKind": {bondedV1ImmutableUint8, kind}, "commissionValue": {bondedV1ImmutableUint256, commission},
			},
			getters: []bondedGetterV1{
				{"marketplace", escrow.PackMarketplace(), bondedAddressWordV1(market)},
				{"treasury", escrow.PackTreasury(), bondedAddressWordV1(terms.treasury)},
				{"commissionKind", escrow.PackCommissionKind(), kind},
				{"commissionValue", escrow.PackCommissionValue(), commission},
			},
		},
		{
			address: approved.reputation, code: v1.ReputationCode,
			immutables: map[string]bondedImmutableV1{"marketplace": bondedAddressImmutableV1(market)},
			getters: []bondedGetterV1{
				{"marketplace", reputation.PackMarketplace(), bondedAddressWordV1(market)},
			},
		},
		{
			address: approved.stake, code: v1.StakeCode,
			immutables: map[string]bondedImmutableV1{"marketplace": bondedAddressImmutableV1(market)},
			getters: []bondedGetterV1{
				{"marketplace", stake.PackMarketplace(), bondedAddressWordV1(market)},
				{"jury", stake.PackJury(), bondedAddressWordV1(approved.jury.address)},
				{"JURY_CODE_HASH", stake.PackJURYCODEHASH(), common.HexToHash(v1.JuryCode.MaskedHash)},
			},
		},
		{
			address: approved.jury.address, code: v1.JuryCode,
			getters: []bondedGetterV1{
				{"marketplace", jury.PackMarketplace(), bondedAddressWordV1(market)},
				{"stake", jury.PackStake(), bondedAddressWordV1(approved.stake)},
				{"NO_INPUTS", jury.PackNOINPUTS(), NoInputs},
			},
		},
		{
			address: approved.settlement.address, code: v1.SettlementCode,
			immutables: map[string]bondedImmutableV1{bondedV1LibrarySelf: bondedAddressImmutableV1(approved.settlement.address)},
		},
		{
			address: approved.admission.address, code: v1.AdmissionCode,
			immutables: map[string]bondedImmutableV1{bondedV1LibrarySelf: bondedAddressImmutableV1(approved.admission.address)},
			links: map[string]common.Address{
				bondedV1SettlementLink: approved.settlement.address, bondedV1ChargeLink: approved.timeoutCharge.address,
			},
		},
		{
			address: approved.timeoutCharge.address, code: v1.TimeoutChargeCode,
			immutables: map[string]bondedImmutableV1{bondedV1LibrarySelf: bondedAddressImmutableV1(approved.timeoutCharge.address)},
		},
	}
}

func bondedAddressWordV1(address common.Address) common.Hash { return common.BytesToHash(address[:]) }

func bondedAddressImmutableV1(address common.Address) bondedImmutableV1 {
	return bondedImmutableV1{bondedV1ImmutableAddress, bondedAddressWordV1(address)}
}

func bondedUintWordV1(value uint64) common.Hash {
	return common.BigToHash(new(big.Int).SetUint64(value))
}

func verifyBondedComponentV1(ctx context.Context, reader bondedDeploymentReaderV1, block common.Hash, component bondedComponentV1) error {
	code, err := reader.CodeAtHash(ctx, component.address, block)
	if err != nil {
		return bondedDeploymentReadErrorV1(component.code.Contract+" runtime", err)
	}
	if err := component.verifyCode(code); err != nil {
		return err
	}
	for _, getter := range component.getters {
		output, err := reader.CallContractAtHash(ctx, ethereum.CallMsg{To: &component.address, Data: getter.input}, block)
		check := component.code.Contract + "." + getter.name
		if err != nil {
			return bondedDeploymentReadErrorV1(check, err)
		}
		if !bytes.Equal(output, getter.word[:]) {
			return fmt.Errorf("%w: %s returned a different word", errBondedDeploymentIdentityV1, check)
		}
	}
	return nil
}

func (component bondedComponentV1) verifyCode(code []byte) error {
	expected := component.code
	if len(code) != expected.Bytes {
		return fmt.Errorf("%w: %s runtime length is %d, expected %d", errBondedDeploymentIdentityV1, expected.Contract, len(code), expected.Bytes)
	}
	if len(expected.Immutables) != len(component.immutables) || len(expected.Links) != len(component.links) {
		return fmt.Errorf("%w: incomplete immutable or link expectations for %s", errBondedDeploymentIdentityV1, expected.Contract)
	}
	masked := bytes.Clone(code)
	for _, immutable := range expected.Immutables {
		want, ok := component.immutables[immutable.Name]
		if !ok || immutable.Type != want.kind || !maskBondedCodeRangesV1(masked, immutable.Ranges, want.word[:]) {
			return fmt.Errorf("%w: unexpected %s immutable %s", errBondedDeploymentIdentityV1, expected.Contract, immutable.Name)
		}
	}
	for _, link := range expected.Links {
		want, ok := component.links[link.Library]
		if !ok || !maskBondedCodeRangesV1(masked, link.Ranges, want[:]) {
			return fmt.Errorf("%w: unexpected %s link %s", errBondedDeploymentIdentityV1, expected.Contract, link.Library)
		}
	}
	if crypto.Keccak256Hash(masked) != common.HexToHash(expected.MaskedHash) {
		return fmt.Errorf("%w: unexpected %s runtime hash", errBondedDeploymentIdentityV1, expected.Contract)
	}
	return nil
}

func maskBondedCodeRangesV1(code []byte, ranges []v1.CodeRange, expected []byte) bool {
	if len(ranges) == 0 {
		return false
	}
	for _, span := range ranges {
		if span.Length != len(expected) || span.Start < 0 || span.Start > len(code)-span.Length {
			return false
		}
		rangeBytes := code[span.Start : span.Start+span.Length]
		if !bytes.Equal(rangeBytes, expected) {
			return false
		}
		clear(rangeBytes)
	}
	return true
}

func verifyBondedCreationsV1(ctx context.Context, reader bondedDeploymentReaderV1, approved bondedDeploymentRecordV1, checkpoint bondedClaimCheckpointV1) (uint64, error) {
	creations := []bondedCreationV1{approved.marketplace, approved.jury, approved.settlement, approved.admission, approved.timeoutCharge}
	seen := make(map[common.Hash]bool, len(creations))
	var marketBlock uint64
	for _, creation := range creations {
		if creation.transaction == (common.Hash{}) || seen[creation.transaction] {
			return 0, fmt.Errorf("%w: missing or duplicate creation transaction for %s", errBondedDeploymentIdentityV1, creation.address)
		}
		seen[creation.transaction] = true
		block, err := verifyBondedCreationV1(ctx, reader, checkpoint, creation)
		if err != nil {
			return 0, err
		}
		if creation == approved.marketplace {
			marketBlock = block
		}
	}
	return marketBlock, nil
}

func verifyBondedCreationV1(ctx context.Context, reader bondedDeploymentReaderV1, checkpoint bondedClaimCheckpointV1, creation bondedCreationV1) (uint64, error) {
	receipt, err := reader.TransactionReceipt(ctx, creation.transaction)
	if err != nil {
		return 0, bondedDeploymentReadErrorV1("creation receipt for "+creation.address.Hex(), err)
	}
	if receipt == nil || receipt.BlockNumber == nil || !receipt.BlockNumber.IsUint64() || receipt.BlockNumber.Sign() == 0 || receipt.BlockNumber.Uint64() > checkpoint.blockNumber {
		return 0, fmt.Errorf("%w: no confirmed creation receipt for %s", errBondedDeploymentCanonicalV1, creation.address)
	}
	if receipt.TxHash != creation.transaction || receipt.Status != types.ReceiptStatusSuccessful || receipt.ContractAddress != creation.address {
		return 0, fmt.Errorf("%w: creation receipt for %s does not match the approved transaction and address", errBondedDeploymentIdentityV1, creation.address)
	}
	block := receipt.BlockNumber.Uint64()
	header, err := readBondedHeaderV1(ctx, reader, block)
	if err != nil {
		return 0, err
	}
	if header.Hash() != receipt.BlockHash || (block == checkpoint.blockNumber && receipt.BlockHash != checkpoint.blockHash) {
		return 0, fmt.Errorf("%w: creation receipt for %s is outside its confirmed block", errBondedDeploymentCanonicalV1, creation.address)
	}
	tx, err := reader.TransactionInBlock(ctx, receipt.BlockHash, receipt.TransactionIndex)
	if err != nil {
		return 0, bondedDeploymentReadErrorV1("creation transaction for "+creation.address.Hex(), err)
	}
	if tx == nil || tx.Hash() != creation.transaction || tx.To() != nil {
		return 0, fmt.Errorf("%w: mismatched direct creation transaction for %s", errBondedDeploymentIdentityV1, creation.address)
	}
	return block, nil
}

func readBondedHeaderV1(ctx context.Context, reader bondedDeploymentReaderV1, number uint64) (*types.Header, error) {
	header, err := reader.HeaderByNumber(ctx, new(big.Int).SetUint64(number))
	if err != nil {
		return nil, bondedDeploymentReadErrorV1(fmt.Sprintf("block %d", number), err)
	}
	if header == nil || header.Number == nil || !header.Number.IsUint64() || header.Number.Uint64() != number {
		return nil, fmt.Errorf("%w: missing or mismatched block %d", errBondedDeploymentCanonicalV1, number)
	}
	return header, nil
}

func bondedDeploymentReadErrorV1(check string, err error) error {
	return fmt.Errorf("%w: %s: %w", errBondedDeploymentCanonicalV1, check, endpointCause(err))
}

func bondedV1ConfirmedBlock(head uint64) uint64 {
	const confirmationBlocks = 64
	return head - min(head, confirmationBlocks)
}
