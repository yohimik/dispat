//go:build !tinygo

package sonic

import (
	"math"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	gethmath "github.com/ethereum/go-ethereum/common/math"
	"github.com/ethereum/go-ethereum/signer/core/apitypes"
	"github.com/stretchr/testify/require"
)

const (
	readinessTestChainID      = 146
	readinessTestChainIDBits  = 256
	readinessTestGeneration   = 0x0102030405060708
	readinessTestTimestamp    = 0x0102030405060800
	readinessTestClaimEnd     = 0x0102030405060806
	readinessTestExpiry       = 0x0102030405060809
	readinessTestMarketplace  = "0x1234567890123456789012345678901234567890"
	readinessTestMiner        = "0xef00123456789012345678901234567890123456"
	readinessTestTerms        = "0x1201"
	readinessTestJob          = "0x2302"
	readinessTestProposal     = "0x3403"
	readinessTestApproval     = "0x4504"
	readinessTestInputs       = "0x5605"
	readinessTestOtherHash    = "0x6706"
	readinessTestOtherAddress = "0x1234567890123456789012345678901234567891"
)

type bondedReadinessFixtureV1 struct {
	domain   bondedReadinessDomainV1
	ready    bondedReadinessV1
	evidence bondedReadinessEvidenceV1
}

func newBondedReadinessFixtureV1() bondedReadinessFixtureV1 {
	claim := bondedReadinessClaimV1{
		jobID:      common.HexToHash(readinessTestJob),
		miner:      common.HexToAddress(readinessTestMiner),
		generation: readinessTestGeneration,
		proposal:   common.HexToHash(readinessTestProposal),
	}
	ready := bondedReadinessV1{
		claim:     claim,
		expiresAt: readinessTestExpiry,
		approval:  common.HexToHash(readinessTestApproval),
		inputs:    common.HexToHash(readinessTestInputs),
	}
	return bondedReadinessFixtureV1{
		domain: bondedReadinessDomainV1{
			chainID:     big.NewInt(readinessTestChainID),
			marketplace: common.HexToAddress(readinessTestMarketplace),
			bondedTerms: common.HexToHash(readinessTestTerms),
		},
		ready: ready,
		evidence: bondedReadinessEvidenceV1{
			claim:          claim,
			chainTimestamp: readinessTestTimestamp,
			claimDeadline:  readinessTestClaimEnd,
			isReserved:     true,
			approval:       ready.approval,
			usableInputs:   ready.inputs,
		},
	}
}

func TestBondedReadinessV1MatchesEthereumTypedData(t *testing.T) {
	original := newBondedReadinessFixtureV1()
	replacement := newBondedReadinessFixtureV1()
	replacement.ready.claim.isReplacement = true
	replacement.evidence.claim = replacement.ready.claim
	maximum := replacement
	maximum.domain.chainID = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), readinessTestChainIDBits), big.NewInt(1))
	maximum.ready.claim.generation = math.MaxUint64
	maximum.ready.expiresAt = math.MaxUint64
	maximum.evidence.claim = maximum.ready.claim
	maximum.evidence.claimDeadline = math.MaxUint64
	maximum.evidence.chainTimestamp = math.MaxUint64 - 1

	for _, test := range []struct {
		name    string
		fixture bondedReadinessFixtureV1
	}{
		{name: "original", fixture: original},
		{name: "replacement", fixture: replacement},
		{name: "maximum ABI integers", fixture: maximum},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := test.fixture
			digest, err := hashBondedReadinessV1(fixture.domain, fixture.ready, fixture.evidence)
			require.NoError(t, err)
			require.Equal(t, referenceBondedReadinessV1(t, fixture), digest)
		})
	}
}

func TestBondedReadinessV1BindsEveryDomainAndMessageField(t *testing.T) {
	fixture := newBondedReadinessFixtureV1()
	baseline, err := hashBondedReadinessV1(fixture.domain, fixture.ready, fixture.evidence)
	require.NoError(t, err)
	otherHash := common.HexToHash(readinessTestOtherHash)
	otherAddress := common.HexToAddress(readinessTestOtherAddress)
	for _, test := range []struct {
		name   string
		change func(*bondedReadinessFixtureV1)
	}{
		{"chain ID", func(f *bondedReadinessFixtureV1) { f.domain.chainID = big.NewInt(readinessTestChainID + 1) }},
		{"marketplace", func(f *bondedReadinessFixtureV1) { f.domain.marketplace = otherAddress }},
		{"terms", func(f *bondedReadinessFixtureV1) { f.domain.bondedTerms = otherHash }},
		{"job", func(f *bondedReadinessFixtureV1) { f.ready.claim.jobID = otherHash }},
		{"miner", func(f *bondedReadinessFixtureV1) { f.ready.claim.miner = otherAddress }},
		{"generation", func(f *bondedReadinessFixtureV1) { f.ready.claim.generation++ }},
		{"expiry", func(f *bondedReadinessFixtureV1) { f.ready.expiresAt++ }},
		{"proposal", func(f *bondedReadinessFixtureV1) { f.ready.claim.proposal = otherHash }},
		{"approval", func(f *bondedReadinessFixtureV1) { f.ready.approval = otherHash }},
		{"inputs", func(f *bondedReadinessFixtureV1) { f.ready.inputs = otherHash }},
		{"replacement", func(f *bondedReadinessFixtureV1) { f.ready.claim.isReplacement = true }},
	} {
		t.Run(test.name, func(t *testing.T) {
			variant := fixture
			test.change(&variant)
			variant.evidence.claim = variant.ready.claim
			variant.evidence.approval = variant.ready.approval
			variant.evidence.usableInputs = variant.ready.inputs
			digest, err := hashBondedReadinessV1(variant.domain, variant.ready, variant.evidence)
			require.NoError(t, err)
			require.NotEqual(t, baseline, digest)
			require.Equal(t, referenceBondedReadinessV1(t, variant), digest)
		})
	}
}

func TestBondedReadinessV1RefusesInvalidSigningInputs(t *testing.T) {
	otherHash := common.HexToHash(readinessTestOtherHash)
	otherAddress := common.HexToAddress(readinessTestOtherAddress)
	for _, test := range []struct {
		name   string
		change func(*bondedReadinessFixtureV1)
		want   string
	}{
		{"missing chain ID", func(f *bondedReadinessFixtureV1) { f.domain.chainID = nil }, readinessInvalidChainIDError},
		{"zero chain ID", func(f *bondedReadinessFixtureV1) { f.domain.chainID = new(big.Int) }, readinessInvalidChainIDError},
		{"negative chain ID", func(f *bondedReadinessFixtureV1) { f.domain.chainID = big.NewInt(-1) }, readinessInvalidChainIDError},
		{"overflowing chain ID", func(f *bondedReadinessFixtureV1) {
			f.domain.chainID = new(big.Int).Lsh(big.NewInt(1), readinessTestChainIDBits)
		}, readinessInvalidChainIDError},
		{"missing marketplace", func(f *bondedReadinessFixtureV1) { f.domain.marketplace = common.Address{} }, readinessMissingDomainError},
		{"missing terms", func(f *bondedReadinessFixtureV1) { f.domain.bondedTerms = common.Hash{} }, readinessMissingDomainError},
		{"missing job", func(f *bondedReadinessFixtureV1) { f.ready.claim.jobID = common.Hash{} }, readinessMissingFieldsError},
		{"missing miner", func(f *bondedReadinessFixtureV1) { f.ready.claim.miner = common.Address{} }, readinessMissingFieldsError},
		{"missing generation", func(f *bondedReadinessFixtureV1) { f.ready.claim.generation = 0 }, readinessMissingFieldsError},
		{"missing proposal", func(f *bondedReadinessFixtureV1) { f.ready.claim.proposal = common.Hash{} }, readinessMissingFieldsError},
		{"missing approval", func(f *bondedReadinessFixtureV1) { f.ready.approval = common.Hash{} }, readinessMissingFieldsError},
		{"missing inputs", func(f *bondedReadinessFixtureV1) { f.ready.inputs = common.Hash{} }, readinessMissingFieldsError},
		{"missing reservation", func(f *bondedReadinessFixtureV1) { f.evidence.isReserved = false }, readinessInactiveClaimError},
		{"expired claim", func(f *bondedReadinessFixtureV1) { f.evidence.chainTimestamp = f.evidence.claimDeadline }, readinessInactiveClaimError},
		{"expired authorization", func(f *bondedReadinessFixtureV1) { f.ready.expiresAt = f.evidence.chainTimestamp }, readinessExpiredError},
		{"wrong job", func(f *bondedReadinessFixtureV1) { f.evidence.claim.jobID = otherHash }, readinessClaimMismatchError},
		{"wrong miner", func(f *bondedReadinessFixtureV1) { f.evidence.claim.miner = otherAddress }, readinessClaimMismatchError},
		{"stale generation", func(f *bondedReadinessFixtureV1) { f.evidence.claim.generation++ }, readinessClaimMismatchError},
		{"wrong proposal", func(f *bondedReadinessFixtureV1) { f.evidence.claim.proposal = otherHash }, readinessClaimMismatchError},
		{"wrong replacement", func(f *bondedReadinessFixtureV1) { f.evidence.claim.isReplacement = true }, readinessClaimMismatchError},
		{"unverified approval", func(f *bondedReadinessFixtureV1) { f.evidence.approval = common.Hash{} }, readinessApprovalMismatchError},
		{"wrong approval", func(f *bondedReadinessFixtureV1) { f.evidence.approval = otherHash }, readinessApprovalMismatchError},
		{"unusable inputs", func(f *bondedReadinessFixtureV1) { f.evidence.usableInputs = common.Hash{} }, readinessInputsMismatchError},
		{"wrong usable inputs", func(f *bondedReadinessFixtureV1) { f.evidence.usableInputs = otherHash }, readinessInputsMismatchError},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newBondedReadinessFixtureV1()
			test.change(&fixture)
			digest, err := hashBondedReadinessV1(fixture.domain, fixture.ready, fixture.evidence)
			require.EqualError(t, err, test.want)
			require.Zero(t, digest)
		})
	}
}

func referenceBondedReadinessV1(t *testing.T, fixture bondedReadinessFixtureV1) common.Hash {
	t.Helper()
	claim := fixture.ready.claim
	digest, _, err := apitypes.TypedDataAndHash(apitypes.TypedData{
		Types: apitypes.Types{
			"EIP712Domain": {
				{Name: "name", Type: "string"},
				{Name: "version", Type: "string"},
				{Name: "chainId", Type: "uint256"},
				{Name: "verifyingContract", Type: "address"},
				{Name: "salt", Type: "bytes32"},
			},
			"BondedReadiness": {
				{Name: "jobId", Type: "bytes32"},
				{Name: "miner", Type: "address"},
				{Name: "generation", Type: "uint64"},
				{Name: "expiresAt", Type: "uint64"},
				{Name: "proposal", Type: "bytes32"},
				{Name: "approval", Type: "bytes32"},
				{Name: "inputs", Type: "bytes32"},
				{Name: "replacement", Type: "bool"},
			},
		},
		PrimaryType: "BondedReadiness",
		Domain: apitypes.TypedDataDomain{
			Name:              "DispatMarketplace",
			Version:           "1",
			ChainId:           (*gethmath.HexOrDecimal256)(fixture.domain.chainID),
			VerifyingContract: fixture.domain.marketplace.Hex(),
			Salt:              fixture.domain.bondedTerms.Hex(),
		},
		Message: apitypes.TypedDataMessage{
			"jobId":       claim.jobID.Hex(),
			"miner":       claim.miner.Hex(),
			"generation":  new(big.Int).SetUint64(claim.generation),
			"expiresAt":   new(big.Int).SetUint64(fixture.ready.expiresAt),
			"proposal":    claim.proposal.Hex(),
			"approval":    fixture.ready.approval.Hex(),
			"inputs":      fixture.ready.inputs.Hex(),
			"replacement": claim.isReplacement,
		},
	})
	require.NoError(t, err)
	return common.BytesToHash(digest)
}
