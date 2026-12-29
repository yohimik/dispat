//go:build !tinygo

package sonic

import (
	"math"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"
)

const (
	bondedTimeoutTestTreasury     = "0x6789012345678901234567890123456789012345"
	bondedTimeoutTestCommission   = 3500
	bondedTimeoutTestChargeBps    = 15000
	bondedTimeoutTestShareBps     = 5000
	bondedTimeoutTestFeeWei       = 100001
	bondedTimeoutTestReserveWei   = 200000
	bondedTimeoutTestExpectedWei  = 150001
	bondedTimeoutTestLifetimeSecs = 1256
)

func newBondedTimeoutFixtureV1(t *testing.T) (bondedTimeoutTermsV1, bondedTimeoutQuoteInputV1) {
	t.Helper()
	terms := bondedTimeoutTermsV1{
		treasury:          common.HexToAddress(bondedTimeoutTestTreasury),
		commissionKind:    0,
		commissionValue:   big.NewInt(bondedTimeoutTestCommission),
		chargeBps:         bondedTimeoutTestChargeBps,
		committerShareBps: bondedTimeoutTestShareBps,
		packedTiming:      packTestBondedTimeoutTimingV1([6]uint32{10, 5, 10, 15, 45, 120}),
	}
	terms.bondedTerms = hashTestBondedTimeoutTermsV1(t, terms, 1)
	return terms, bondedTimeoutQuoteInputV1{
		timeoutSeconds: 120, disclosureSeconds: 600, jurorFeeWei: big.NewInt(bondedTimeoutTestFeeWei),
		reserveWei: big.NewInt(bondedTimeoutTestReserveWei),
	}
}

func packTestBondedTimeoutTimingV1(seconds [6]uint32) *big.Int {
	packed := new(big.Int)
	for slot, spanSeconds := range seconds {
		field := new(big.Int).Lsh(new(big.Int).SetUint64(uint64(spanSeconds)), uint(32*slot))
		packed.Or(packed, field)
	}
	return packed
}

func hashTestBondedTimeoutTermsV1(t *testing.T, terms bondedTimeoutTermsV1, version uint16) common.Hash {
	t.Helper()
	var arguments abi.Arguments
	for _, name := range []string{"uint16", "address", "uint8", "uint256", "uint16", "uint16", "uint256"} {
		fieldType, err := abi.NewType(name, "", nil)
		require.NoError(t, err)
		arguments = append(arguments, abi.Argument{Type: fieldType})
	}
	words, err := arguments.Pack(version, terms.treasury, terms.commissionKind, terms.commissionValue,
		terms.chargeBps, terms.committerShareBps, terms.packedTiming)
	require.NoError(t, err)
	return crypto.Keccak256Hash(words)
}

func TestBondedTimeoutV1QuotesConstructorTermsAndNativeTiming(t *testing.T) {
	for _, test := range []struct {
		name  string
		kind  uint8
		value *big.Int
	}{
		{name: "percent of total", kind: 0, value: big.NewInt(bondedTimeoutTestCommission)},
		{name: "relative commission on top", kind: 1, value: big.NewInt(100000)},
		{name: "absolute commission on top", kind: 2, value: new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 128), big.NewInt(1))},
	} {
		t.Run(test.name, func(t *testing.T) {
			terms, input := newBondedTimeoutFixtureV1(t)
			terms.commissionKind = test.kind
			terms.commissionValue = test.value
			terms.bondedTerms = hashTestBondedTimeoutTermsV1(t, terms, 1)
			quote, err := quoteBondedTimeoutV1(terms, input)
			require.NoError(t, err)
			require.Equal(t, bondedTimeoutQuoteV1{
				executionSeconds: 136, pairingSeconds: 197, settlementSeconds: 670,
				minimumOpeningLifetimeSeconds: bondedTimeoutTestLifetimeSecs,
				missedExecutionDebitWei:       big.NewInt(bondedTimeoutTestExpectedWei),
			}, quote)
		})
	}
}

func TestBondedTimeoutV1DecodesAsymmetricTimingSlots(t *testing.T) {
	terms, input := newBondedTimeoutFixtureV1(t)
	terms.packedTiming = packTestBondedTimeoutTimingV1([6]uint32{11, 5, 13, 17, 47, 121})
	terms.bondedTerms = hashTestBondedTimeoutTermsV1(t, terms, 1)
	quote, err := quoteBondedTimeoutV1(terms, input)
	require.NoError(t, err)
	require.Equal(t, bondedTimeoutQuoteV1{
		executionSeconds: 137, pairingSeconds: 202, settlementSeconds: 673,
		minimumOpeningLifetimeSeconds: 1267, missedExecutionDebitWei: big.NewInt(bondedTimeoutTestExpectedWei),
	}, quote)
}

func TestBondedTimeoutV1RefusesChangedConstructorWords(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*bondedTimeoutTermsV1)
	}{
		{"treasury", func(terms *bondedTimeoutTermsV1) { terms.treasury[0] ^= 1 }},
		{"commission kind", func(terms *bondedTimeoutTermsV1) { terms.commissionKind = 1 }},
		{"commission value", func(terms *bondedTimeoutTermsV1) { terms.commissionValue.Add(terms.commissionValue, big.NewInt(1)) }},
		{"charge", func(terms *bondedTimeoutTermsV1) { terms.chargeBps++ }},
		{"share", func(terms *bondedTimeoutTermsV1) { terms.committerShareBps++ }},
		{"timing", func(terms *bondedTimeoutTermsV1) { terms.packedTiming.Add(terms.packedTiming, big.NewInt(1)) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			terms, input := newBondedTimeoutFixtureV1(t)
			test.change(&terms)
			quote, err := quoteBondedTimeoutV1(terms, input)
			require.EqualError(t, err, bondedTimeoutTermsMismatchErrorV1)
			require.Zero(t, quote)
		})
	}

	terms, input := newBondedTimeoutFixtureV1(t)
	terms.bondedTerms = hashTestBondedTimeoutTermsV1(t, terms, 2)
	quote, err := quoteBondedTimeoutV1(terms, input)
	require.EqualError(t, err, bondedTimeoutTermsMismatchErrorV1)
	require.Zero(t, quote)
}

func TestBondedTimeoutV1ChecksOpeningLifetimeBounds(t *testing.T) {
	terms, input := newBondedTimeoutFixtureV1(t)
	input.timeoutSeconds = 1
	terms.packedTiming = new(big.Int)
	terms.bondedTerms = hashTestBondedTimeoutTermsV1(t, terms, 1)
	quote, err := quoteBondedTimeoutV1(terms, input)
	require.NoError(t, err)
	require.Equal(t, uint64(2), quote.executionSeconds)
	require.Equal(t, uint64(3), quote.pairingSeconds)
	require.Equal(t, uint64(660), quote.settlementSeconds)
	require.Equal(t, uint64(664), quote.minimumOpeningLifetimeSeconds)

	const lifetimeLimitSeconds = 604800
	const baseLifetimeSeconds = 664
	const maximumOpeningLeadSeconds = lifetimeLimitSeconds - baseLifetimeSeconds
	terms.packedTiming = packTestBondedTimeoutTimingV1([6]uint32{0, 0, 0, 0, 0, maximumOpeningLeadSeconds})
	terms.bondedTerms = hashTestBondedTimeoutTermsV1(t, terms, 1)
	quote, err = quoteBondedTimeoutV1(terms, input)
	require.NoError(t, err)
	require.Equal(t, uint64(lifetimeLimitSeconds), quote.minimumOpeningLifetimeSeconds)

	for _, seconds := range []uint32{maximumOpeningLeadSeconds + 1, math.MaxUint32} {
		terms.packedTiming = packTestBondedTimeoutTimingV1([6]uint32{0, 0, 0, 0, 0, seconds})
		terms.bondedTerms = hashTestBondedTimeoutTermsV1(t, terms, 1)
		quote, err = quoteBondedTimeoutV1(terms, input)
		require.EqualError(t, err, bondedTimeoutInvalidLifetimeErrorV1)
		require.Zero(t, quote)
	}

	terms.packedTiming = new(big.Int)
	terms.bondedTerms = hashTestBondedTimeoutTermsV1(t, terms, 1)
	input.timeoutSeconds, input.disclosureSeconds = 86400, 86400
	quote, err = quoteBondedTimeoutV1(terms, input)
	require.NoError(t, err)
	require.Equal(t, uint64(345661), quote.minimumOpeningLifetimeSeconds)
}

func TestBondedTimeoutV1RoundsAndCapsWithoutAliasing(t *testing.T) {
	maximum := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))
	for _, test := range []struct {
		name    string
		charge  uint16
		share   uint16
		fee     *big.Int
		reserve *big.Int
		want    *big.Int
	}{
		{"round down", 5000, 2500, big.NewInt(3), big.NewInt(10), big.NewInt(1)},
		{"round to zero", 5000, 7500, big.NewInt(1), big.NewInt(10), new(big.Int)},
		{"cap the fractional wei", 15000, 5000, big.NewInt(7), big.NewInt(9), big.NewInt(9)},
		{"zero reserve", 10000, 5000, big.NewInt(9), new(big.Int), new(big.Int)},
		{"cap a wider than uint256 amount", 20000, 7500, maximum, maximum, maximum},
		{"multiply wider than uint256 before division", 10000, 2500, maximum, maximum, maximum},
		{"half of maximal odd fee", 5000, 7500, maximum, maximum, new(big.Int).Rsh(maximum, 1)},
	} {
		t.Run(test.name, func(t *testing.T) {
			terms, input := newBondedTimeoutFixtureV1(t)
			terms.chargeBps, terms.committerShareBps = test.charge, test.share
			terms.bondedTerms = hashTestBondedTimeoutTermsV1(t, terms, 1)
			input.jurorFeeWei = new(big.Int).Set(test.fee)
			input.reserveWei = new(big.Int).Set(test.reserve)
			quote, err := quoteBondedTimeoutV1(terms, input)
			require.NoError(t, err)
			require.NotNil(t, quote.missedExecutionDebitWei)
			require.Zero(t, test.want.Cmp(quote.missedExecutionDebitWei), "debit: want %s wei, got %s wei", test.want, quote.missedExecutionDebitWei)
			require.Zero(t, test.fee.Cmp(input.jurorFeeWei), "quote changed the input fee")
			require.Zero(t, test.reserve.Cmp(input.reserveWei), "quote changed the input reserve")
			input.reserveWei.SetInt64(0)
			input.jurorFeeWei.SetInt64(0)
			require.Zero(t, test.want.Cmp(quote.missedExecutionDebitWei), "mutating the inputs changed the debit")
		})
	}
}

func TestBondedTimeoutV1RefusesInvalidDeploymentTerms(t *testing.T) {
	for _, test := range []struct {
		name      string
		change    func(*bondedTimeoutTermsV1)
		want      string
		rehashABI bool
	}{
		{name: "missing treasury", change: func(terms *bondedTimeoutTermsV1) { terms.treasury = common.Address{} }, want: bondedTimeoutMissingTermsErrorV1},
		{name: "missing terms hash", change: func(terms *bondedTimeoutTermsV1) { terms.bondedTerms = common.Hash{} }, want: bondedTimeoutMissingTermsErrorV1},
		{name: "missing timing", change: func(terms *bondedTimeoutTermsV1) { terms.packedTiming = nil }, want: bondedTimeoutInvalidTimingErrorV1},
		{name: "negative timing", change: func(terms *bondedTimeoutTermsV1) { terms.packedTiming.Neg(terms.packedTiming) }, want: bondedTimeoutInvalidTimingErrorV1},
		{name: "high timing bit", change: func(terms *bondedTimeoutTermsV1) {
			terms.packedTiming.SetBit(terms.packedTiming, 192, 1)
		}, want: bondedTimeoutInvalidTimingErrorV1, rehashABI: true},
		{name: "oversized timing", change: func(terms *bondedTimeoutTermsV1) {
			terms.packedTiming.SetBit(terms.packedTiming, 256, 1)
		}, want: bondedTimeoutInvalidTimingErrorV1},
		{name: "missing commission", change: func(terms *bondedTimeoutTermsV1) { terms.commissionValue = nil }, want: bondedTimeoutInvalidCommissionErrorV1},
		{name: "negative commission", change: func(terms *bondedTimeoutTermsV1) { terms.commissionValue.SetInt64(-1) }, want: bondedTimeoutInvalidCommissionErrorV1},
		{name: "oversized commission", change: func(terms *bondedTimeoutTermsV1) {
			terms.commissionValue.SetBit(terms.commissionValue, 256, 1)
		}, want: bondedTimeoutInvalidCommissionErrorV1},
		{name: "unknown commission kind", change: func(terms *bondedTimeoutTermsV1) { terms.commissionKind = 3 }, want: "which this build does not compute with", rehashABI: true},
		{name: "rate above whole reward", change: func(terms *bondedTimeoutTermsV1) { terms.commissionValue.SetInt64(10001) }, want: "outside 0 to 10000", rehashABI: true},
		{name: "relative rate above range", change: func(terms *bondedTimeoutTermsV1) {
			terms.commissionKind = 1
			terms.commissionValue.SetInt64(100001)
		}, want: "outside 1 to 100000", rehashABI: true},
		{name: "absolute value above uint128", change: func(terms *bondedTimeoutTermsV1) {
			terms.commissionKind = 2
			terms.commissionValue.Lsh(big.NewInt(1), 128)
		}, want: "outside 1 wei to 2^128 - 1", rehashABI: true},
		{name: "charge below minimum", change: func(terms *bondedTimeoutTermsV1) { terms.chargeBps = 4999 }, want: bondedTimeoutInvalidChargeErrorV1, rehashABI: true},
		{name: "charge above maximum", change: func(terms *bondedTimeoutTermsV1) { terms.chargeBps = 20001 }, want: bondedTimeoutInvalidChargeErrorV1, rehashABI: true},
		{name: "share below minimum", change: func(terms *bondedTimeoutTermsV1) { terms.committerShareBps = 2499 }, want: bondedTimeoutInvalidShareErrorV1, rehashABI: true},
		{name: "share above maximum", change: func(terms *bondedTimeoutTermsV1) { terms.committerShareBps = 7501 }, want: bondedTimeoutInvalidShareErrorV1, rehashABI: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			terms, input := newBondedTimeoutFixtureV1(t)
			test.change(&terms)
			if test.rehashABI {
				terms.bondedTerms = hashTestBondedTimeoutTermsV1(t, terms, 1)
			}
			quote, err := quoteBondedTimeoutV1(terms, input)
			require.ErrorContains(t, err, test.want)
			require.Zero(t, quote)
		})
	}
}

func TestBondedTimeoutV1RefusesInvalidQuoteInputs(t *testing.T) {
	terms, _ := newBondedTimeoutFixtureV1(t)
	for _, test := range []struct {
		name   string
		change func(*bondedTimeoutQuoteInputV1)
		want   string
	}{
		{"zero timeout", func(input *bondedTimeoutQuoteInputV1) { input.timeoutSeconds = 0 }, bondedTimeoutInvalidTaskErrorV1},
		{"timeout above maximum", func(input *bondedTimeoutQuoteInputV1) { input.timeoutSeconds = 86401 }, bondedTimeoutInvalidTaskErrorV1},
		{"maximum uint64 timeout", func(input *bondedTimeoutQuoteInputV1) { input.timeoutSeconds = math.MaxUint64 }, bondedTimeoutInvalidTaskErrorV1},
		{"disclosure below minimum", func(input *bondedTimeoutQuoteInputV1) { input.disclosureSeconds = 599 }, bondedTimeoutInvalidDisclosureErrorV1},
		{"disclosure above maximum", func(input *bondedTimeoutQuoteInputV1) { input.disclosureSeconds = 86401 }, bondedTimeoutInvalidDisclosureErrorV1},
		{"maximum uint64 disclosure", func(input *bondedTimeoutQuoteInputV1) { input.disclosureSeconds = math.MaxUint64 }, bondedTimeoutInvalidDisclosureErrorV1},
		{"missing fee", func(input *bondedTimeoutQuoteInputV1) { input.jurorFeeWei = nil }, bondedTimeoutInvalidFeeErrorV1},
		{"zero fee", func(input *bondedTimeoutQuoteInputV1) { input.jurorFeeWei.SetInt64(0) }, bondedTimeoutInvalidFeeErrorV1},
		{"negative fee", func(input *bondedTimeoutQuoteInputV1) { input.jurorFeeWei.SetInt64(-1) }, bondedTimeoutInvalidFeeErrorV1},
		{"oversized fee", func(input *bondedTimeoutQuoteInputV1) { input.jurorFeeWei.SetBit(input.jurorFeeWei, 256, 1) }, bondedTimeoutInvalidFeeErrorV1},
		{"missing reserve", func(input *bondedTimeoutQuoteInputV1) { input.reserveWei = nil }, bondedTimeoutInvalidReserveErrorV1},
		{"negative reserve", func(input *bondedTimeoutQuoteInputV1) { input.reserveWei.SetInt64(-1) }, bondedTimeoutInvalidReserveErrorV1},
		{"oversized reserve", func(input *bondedTimeoutQuoteInputV1) { input.reserveWei.SetBit(input.reserveWei, 256, 1) }, bondedTimeoutInvalidReserveErrorV1},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, input := newBondedTimeoutFixtureV1(t)
			test.change(&input)
			quote, err := quoteBondedTimeoutV1(terms, input)
			require.EqualError(t, err, test.want)
			require.Zero(t, quote)
		})
	}
}
