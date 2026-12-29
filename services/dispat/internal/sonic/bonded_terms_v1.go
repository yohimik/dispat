//go:build !tinygo

package sonic

import (
	"encoding/binary"
	"errors"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

const (
	bondedTimeoutProtocolVersionV1 = 1
	bondedTimeoutUint256BitsV1     = 256
	bondedTimeoutNonnegativeSignV1 = 0

	bondedTimeoutTimingSlotBytesV1  = 4
	bondedTimeoutTimingSlotBitsV1   = 32
	bondedTimeoutPackedTimingBitsV1 = bondedTimeoutTimingSlotCountV1 * bondedTimeoutTimingSlotBitsV1

	bondedTimeoutMinimumChargeBpsV1 = 5000
	bondedTimeoutMaximumChargeBpsV1 = 20000
	bondedTimeoutMinimumShareBpsV1  = 2500
	bondedTimeoutMaximumShareBpsV1  = 7500

	bondedTimeoutMinimumTaskSecondsV1       = 1
	bondedTimeoutMaximumTaskSecondsV1       = 86400
	bondedTimeoutMinimumDisclosureSecondsV1 = 600
	bondedTimeoutMaximumDisclosureSecondsV1 = 86400
	bondedTimeoutMaximumLifetimeSecondsV1   = 7 * 86400
	bondedTimeoutAcceptanceSecondsV1        = 60
	bondedTimeoutInclusiveTickSecondsV1     = 1
	bondedTimeoutExecutionSpansV1           = 2
	bondedTimeoutOpeningOverlapSecondsV1    = 3

	bondedTimeoutMissingTermsErrorV1      = "Sonic bonded timeout terms require the verified treasury and bonded terms hash"
	bondedTimeoutInvalidTimingErrorV1     = "Sonic bonded timeout timing must pack six uint32 second values without high bits"
	bondedTimeoutInvalidCommissionErrorV1 = "Sonic bonded timeout terms require a uint256 commission value"
	bondedTimeoutInvalidChargeErrorV1     = "Sonic bonded timeout charge must be within 5000 to 20000 basis points"
	bondedTimeoutInvalidShareErrorV1      = "Sonic bonded timeout committer share must be within 2500 to 7500 basis points"
	bondedTimeoutTermsMismatchErrorV1     = "Sonic bonded timeout terms do not match the deployed bonded terms hash"
	bondedTimeoutInvalidTaskErrorV1       = "Sonic bonded timeout requires an execution timeout of 1 to 86400 seconds"
	bondedTimeoutInvalidDisclosureErrorV1 = "Sonic bonded timeout requires a disclosure window of 600 to 86400 seconds"
	bondedTimeoutInvalidLifetimeErrorV1   = "Sonic bonded timeout minimum opening lifetime exceeds 604800 seconds"
	bondedTimeoutInvalidFeeErrorV1        = "Sonic bonded timeout requires a positive uint256 juror fee"
	bondedTimeoutInvalidReserveErrorV1    = "Sonic bonded timeout requires a uint256 execution reserve"
)

const (
	bondedTimeoutActivationSlotV1 = iota
	bondedTimeoutCommitmentSlotV1
	bondedTimeoutQuorumSlotV1
	bondedTimeoutOriginalLagSlotV1
	bondedTimeoutReplacementSlotV1
	bondedTimeoutOpeningLeadSlotV1
	bondedTimeoutTimingSlotCountV1
)

// bondedTimeoutTermsV1 is the immutable term data supplied by the caller for
// an already verified deployment.
type bondedTimeoutTermsV1 struct {
	treasury          common.Address
	commissionKind    uint8
	commissionValue   *big.Int
	chargeBps         uint16
	committerShareBps uint16
	packedTiming      *big.Int
	bondedTerms       common.Hash
}

type bondedTimeoutQuoteInputV1 struct {
	timeoutSeconds    uint64
	disclosureSeconds uint64
	jurorFeeWei       *big.Int
	reserveWei        *big.Int
}

type bondedTimeoutQuoteV1 struct {
	executionSeconds              uint64
	pairingSeconds                uint64
	settlementSeconds             uint64
	minimumOpeningLifetimeSeconds uint64
	missedExecutionDebitWei       *big.Int
}

// quoteBondedTimeoutV1 quotes timing and the debit for a missed execution
// deadline. Job eligibility and whether an assignment owes a debit are
// established by the surrounding protocol.
func quoteBondedTimeoutV1(terms bondedTimeoutTermsV1, input bondedTimeoutQuoteInputV1) (bondedTimeoutQuoteV1, error) {
	timing, err := verifyBondedTimeoutTermsV1(terms)
	if err != nil {
		return bondedTimeoutQuoteV1{}, err
	}
	if input.timeoutSeconds < bondedTimeoutMinimumTaskSecondsV1 || input.timeoutSeconds > bondedTimeoutMaximumTaskSecondsV1 {
		return bondedTimeoutQuoteV1{}, errors.New(bondedTimeoutInvalidTaskErrorV1)
	}
	if input.disclosureSeconds < bondedTimeoutMinimumDisclosureSecondsV1 || input.disclosureSeconds > bondedTimeoutMaximumDisclosureSecondsV1 {
		return bondedTimeoutQuoteV1{}, errors.New(bondedTimeoutInvalidDisclosureErrorV1)
	}
	if !isBondedTimeoutUint256V1(input.jurorFeeWei) || input.jurorFeeWei.Sign() == bondedTimeoutNonnegativeSignV1 {
		return bondedTimeoutQuoteV1{}, errors.New(bondedTimeoutInvalidFeeErrorV1)
	}
	if !isBondedTimeoutUint256V1(input.reserveWei) {
		return bondedTimeoutQuoteV1{}, errors.New(bondedTimeoutInvalidReserveErrorV1)
	}

	// Six uint32 timing fields and the bounded job intervals keep the sum
	// below 2^36 seconds even before the maximum lifetime check.
	execution := timing[bondedTimeoutActivationSlotV1] + input.timeoutSeconds + timing[bondedTimeoutCommitmentSlotV1] + bondedTimeoutInclusiveTickSecondsV1
	pairing := timing[bondedTimeoutOriginalLagSlotV1] + execution + timing[bondedTimeoutReplacementSlotV1] + bondedTimeoutInclusiveTickSecondsV1
	settlement := timing[bondedTimeoutQuorumSlotV1] + input.disclosureSeconds + bondedTimeoutAcceptanceSecondsV1
	minimumLifetime := timing[bondedTimeoutOpeningLeadSlotV1] + pairing + bondedTimeoutExecutionSpansV1*execution + settlement - bondedTimeoutOpeningOverlapSecondsV1
	if minimumLifetime > bondedTimeoutMaximumLifetimeSecondsV1 {
		return bondedTimeoutQuoteV1{}, errors.New(bondedTimeoutInvalidLifetimeErrorV1)
	}

	// The uncapped product can exceed uint256. Quote it precisely and cap
	// the result at the validated reserve, as the contract does.
	debit := new(big.Int).Mul(input.jurorFeeWei, new(big.Int).SetUint64(uint64(terms.chargeBps)))
	debit.Quo(debit, big.NewInt(bondedV1ShareBasisPoints))
	if debit.Cmp(input.reserveWei) > bondedTimeoutNonnegativeSignV1 {
		debit.Set(input.reserveWei)
	}
	return bondedTimeoutQuoteV1{
		executionSeconds: execution, pairingSeconds: pairing, settlementSeconds: settlement,
		minimumOpeningLifetimeSeconds: minimumLifetime, missedExecutionDebitWei: debit,
	}, nil
}

func verifyBondedTimeoutTermsV1(terms bondedTimeoutTermsV1) ([bondedTimeoutTimingSlotCountV1]uint64, error) {
	var timing [bondedTimeoutTimingSlotCountV1]uint64
	if terms.treasury == (common.Address{}) || terms.bondedTerms == (common.Hash{}) {
		return timing, errors.New(bondedTimeoutMissingTermsErrorV1)
	}
	if !isBondedTimeoutUint256V1(terms.packedTiming) || terms.packedTiming.BitLen() > bondedTimeoutPackedTimingBitsV1 {
		return timing, errors.New(bondedTimeoutInvalidTimingErrorV1)
	}
	if !isBondedTimeoutUint256V1(terms.commissionValue) {
		return timing, errors.New(bondedTimeoutInvalidCommissionErrorV1)
	}
	if _, err := bondedV1CommissionTerms(terms.commissionKind, terms.commissionValue); err != nil {
		return timing, err
	}
	if terms.chargeBps < bondedTimeoutMinimumChargeBpsV1 || terms.chargeBps > bondedTimeoutMaximumChargeBpsV1 {
		return timing, errors.New(bondedTimeoutInvalidChargeErrorV1)
	}
	if terms.committerShareBps < bondedTimeoutMinimumShareBpsV1 || terms.committerShareBps > bondedTimeoutMaximumShareBpsV1 {
		return timing, errors.New(bondedTimeoutInvalidShareErrorV1)
	}

	// The constructor hashes seven static ABI words, with the six timing
	// fields occupying the low 192 bits of the final word.
	packed := common.BigToHash(terms.packedTiming)
	digest := crypto.Keccak256Hash(
		common.BigToHash(big.NewInt(bondedTimeoutProtocolVersionV1)).Bytes(),
		common.BytesToHash(terms.treasury[:]).Bytes(),
		common.BigToHash(new(big.Int).SetUint64(uint64(terms.commissionKind))).Bytes(),
		common.BigToHash(terms.commissionValue).Bytes(),
		common.BigToHash(new(big.Int).SetUint64(uint64(terms.chargeBps))).Bytes(),
		common.BigToHash(new(big.Int).SetUint64(uint64(terms.committerShareBps))).Bytes(),
		packed[:],
	)
	if digest != terms.bondedTerms {
		return timing, errors.New(bondedTimeoutTermsMismatchErrorV1)
	}

	offset := len(packed)
	for slot := range timing {
		offset -= bondedTimeoutTimingSlotBytesV1
		timing[slot] = uint64(binary.BigEndian.Uint32(packed[offset:]))
	}
	return timing, nil
}

func isBondedTimeoutUint256V1(value *big.Int) bool {
	return value != nil && value.Sign() >= bondedTimeoutNonnegativeSignV1 && value.BitLen() <= bondedTimeoutUint256BitsV1
}
