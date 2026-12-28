//go:build !tinygo

package sonic

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/big"
	"os"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

const (
	// Values: the address, the cause.
	codeReadErrorFormat = "Sonic contract code unavailable at %s: %w"
	// Values: the contract, the length found, the length this build deploys.
	codeLengthErrorFormat = "%s code is %d bytes, this build's is %d"
	// Values: the contract, the immutable's first offset, the offset that differs.
	immutableSplitErrorFormat = "%s code holds two values for the immutable at offset %d (also at offset %d)"
	unreadableFound           = "no answer"
	noCodeFound               = "no code"
	// The check names. The first nine keep the names earlier releases printed.
	checkStakeMarketplace      = "stake.marketplace"
	checkStakeJury             = "stake.jury"
	checkJuryMarketplace       = "jury.marketplace"
	checkJuryStake             = "jury.stake"
	checkEscrowMarketplace     = "escrow.marketplace"
	checkReputationMarketplace = "reputation.marketplace"
	checkEscrowTreasury        = "escrow.treasury"
	checkJuryCode              = "jury code hash"
	checkSettlementCode        = "settlement library"
	checkMarketplaceCode       = "marketplace code hash"
	checkStakeCode             = "stake code hash"
	checkEscrowCode            = "escrow code hash"
	checkReputationCode        = "reputation code hash"
	checkMarketplaceEscrow     = "marketplace.escrow"
	checkMarketplaceReputation = "marketplace.reputation"
	checkMarketplaceStake      = "marketplace.stake"
	checkMarketplaceJury       = "marketplace.jury"
	checkMarketplaceSettlement = "marketplace.settlement"
	checkSettlementAddress     = "settlement.address"
	checkJuryPin               = "stake.JURY_CODE_HASH"
	checkDistinctAddresses     = "deployment addresses"
	checkCommission            = "escrow.COMMISSION_BPS"
	checkNoInputs              = "jury.NO_INPUTS"
	// Values: the role, the contract this build deploys there.
	codeProblemFormat = "the %s's runtime code is not this build's %s"
	// Values: the role, the address.
	noCodeProblemFormat = "no contract is deployed at the %s's address %s"
	// Values: the holder, the peer.
	wiringProblemFormat = "the %s does not name this deployment's %s"
	// Values: the holder, the peer.
	immutableProblemFormat   = "the %s's code does not hold this deployment's %s in one consistent immutable"
	treasuryProblem          = "the escrow pays its commission to a zero address or to a contract of the deployment"
	linkProblem              = "the marketplace's code does not link one DispatBondedSettlement address at every link"
	libraryAddressProblem    = "the settlement library's code does not hold its own address"
	pinProblem               = "the stake vault pins another jury code hash than this build's DispatJury"
	distinctProblem          = "two contracts of the deployment share an address, or one is zero"
	commissionProblem        = "the escrow's commission differs from the one this client computes payouts with"
	noInputsProblem          = "the jury's no-inputs vote differs from the one this client casts"
	distinctExpected         = "six distinct nonzero addresses"
	treasuryExpected         = "an account outside the market"
	linkExpected             = "one DispatBondedSettlement address at every link"
	deploymentSummaryMessage = "Sonic bonded deployment checked"
	basisPointsPerPercent    = 100
)

// The roles of a bonded deployment's contracts, as the check messages name them.
const (
	roleMarketplace = "marketplace"
	roleStake       = "stake vault"
	roleJury        = "jury"
	roleEscrow      = "escrow"
	roleReputation  = "reputation"
	roleSettlement  = "settlement library"
)

// DeploymentCheck is one property of the bonded market's deployment: what this build expects, what the chain
// holds and, when they differ, what is wrong.
type DeploymentCheck struct {
	Name, Expected, Found, Problem string
	IsPassed                       bool
}

func passedCheck(name, expected, found string) DeploymentCheck {
	return DeploymentCheck{Name: name, Expected: expected, Found: found, IsPassed: true}
}

func failedCheck(name, expected, found, problem string) DeploymentCheck {
	return DeploymentCheck{Name: name, Expected: expected, Found: found, Problem: problem}
}

// deployedCode is the runtime code at one address of the deployment and the code this build deploys there.
type deployedCode struct {
	role     string
	address  common.Address
	expected bindings.ExpectedCode
	code     []byte
}

func (d deployedCode) isBuildLength() bool { return len(d.code) == d.expected.Bytes }

// masked is the code with every immutable and link range zeroed, the rule generate.sh states.
func (d deployedCode) masked() ([]byte, error) {
	if !d.isBuildLength() {
		return nil, fmt.Errorf(codeLengthErrorFormat, d.expected.Contract, len(d.code), d.expected.Bytes)
	}
	masked := bytes.Clone(d.code)
	for _, ranges := range d.expected.Immutables {
		zeroRanges(masked, ranges)
	}
	for _, link := range d.expected.Links {
		zeroRanges(masked, link.Ranges)
	}
	return masked, nil
}

func zeroRanges(code []byte, ranges []bindings.CodeRange) {
	for _, span := range ranges {
		clear(code[span.Start : span.Start+span.Length])
	}
}

func (d deployedCode) maskedHash() (common.Hash, error) {
	masked, err := d.masked()
	if err != nil {
		return common.Hash{}, err
	}
	return crypto.Keccak256Hash(masked), nil
}

// immutables are the values of the code's immutables. A constructor writes one value into every range of an
// immutable; code that holds two would pass the masked hash and act on a value its getter does not report.
func (d deployedCode) immutables() ([]common.Hash, error) {
	if !d.isBuildLength() {
		return nil, fmt.Errorf(codeLengthErrorFormat, d.expected.Contract, len(d.code), d.expected.Bytes)
	}
	values := make([]common.Hash, 0, len(d.expected.Immutables))
	for _, ranges := range d.expected.Immutables {
		value, err := consistentValue(d.code, d.expected.Contract, ranges)
		if err != nil {
			return nil, err
		}
		values = append(values, common.BytesToHash(value))
	}
	return values, nil
}

// link is the library address the code holds at every range of its link to library.
func (d deployedCode) link(library string) (common.Address, error) {
	if !d.isBuildLength() {
		return common.Address{}, fmt.Errorf(codeLengthErrorFormat, d.expected.Contract, len(d.code), d.expected.Bytes)
	}
	for _, link := range d.expected.Links {
		if link.Library != library {
			continue
		}
		value, err := consistentValue(d.code, d.expected.Contract, link.Ranges)
		return common.BytesToAddress(value), err
	}
	return common.Address{}, nil
}

func consistentValue(code []byte, contract string, ranges []bindings.CodeRange) ([]byte, error) {
	first := ranges[0]
	value := code[first.Start : first.Start+first.Length]
	for _, span := range ranges[1:] {
		if !bytes.Equal(code[span.Start:span.Start+span.Length], value) {
			return nil, fmt.Errorf(immutableSplitErrorFormat, contract, first.Start, span.Start)
		}
	}
	return value, nil
}

// holds reports whether one immutable of the code holds address and every immutable is consistent.
func (d deployedCode) holds(address common.Address) bool {
	values, err := d.immutables()
	if err != nil {
		return false
	}
	word := common.BytesToHash(address.Bytes())
	count := 0
	for _, value := range values {
		if value == word {
			count++
		}
	}
	return count == 1
}

func (c *Client) code(ctx context.Context, address common.Address) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, rpcTimeout)
	defer cancel()
	code, err := c.rpc.CodeAt(ctx, address, nil)
	if err != nil {
		// A transport failure's text can name the endpoint; a cancelled check says only that it was cancelled.
		cause := endpointCause(err)
		if ctx.Err() != nil {
			cause = ctx.Err()
		}
		return nil, fmt.Errorf(codeReadErrorFormat, address.Hex(), cause)
	}
	return code, nil
}

func (c *Client) deployedCode(ctx context.Context, role string, address common.Address, expected bindings.ExpectedCode) (deployedCode, error) {
	code, err := c.code(ctx, address)
	if err != nil {
		return deployedCode{}, err
	}
	c.cfg.Log.Trace().Str("contract", role).Str("address", address.Hex()).Int("bytes", len(code)).Msg("Read Sonic contract code")
	return deployedCode{role: role, address: address, expected: expected, code: code}, nil
}

// deployment is every contract of a bonded market, found from the chain: the marketplace's getters name the
// vault, the jury, the escrow and the reputation, and its code's links name the settlement library.
type deployment struct {
	market, stake, jury, escrow, reputation, settlement deployedCode
	// isLinked is false when the marketplace's code does not hold one library address at every link.
	isLinked bool
}

func (d deployment) contracts() []deployedCode {
	return []deployedCode{d.market, d.stake, d.jury, d.escrow, d.reputation, d.settlement}
}

func (c *Client) readDeployment(ctx context.Context) (deployment, error) {
	var found deployment
	reads := []struct {
		into     *deployedCode
		role     string
		address  common.Address
		expected bindings.ExpectedCode
	}{
		{&found.market, roleMarketplace, c.market, bindings.MarketplaceCode},
		{&found.stake, roleStake, c.stake, bindings.StakeCode},
		{&found.jury, roleJury, c.jury, bindings.JuryCode},
		{&found.escrow, roleEscrow, c.escrow, bindings.EscrowCode},
		{&found.reputation, roleReputation, c.reputation, bindings.ReputationCode},
	}
	for _, read := range reads {
		code, err := c.deployedCode(ctx, read.role, read.address, read.expected)
		if err != nil {
			return deployment{}, err
		}
		*read.into = code
	}
	library, err := found.market.link(bindings.SettlementCode.Contract)
	found.isLinked = err == nil && library != (common.Address{})
	found.settlement = deployedCode{role: roleSettlement, address: library, expected: bindings.SettlementCode}
	if !found.isLinked {
		c.cfg.Log.Debug().Str("marketplace", c.market.Hex()).Msg("Sonic marketplace code names no single settlement library")
		return found, nil
	}
	found.settlement, err = c.deployedCode(ctx, roleSettlement, library, bindings.SettlementCode)
	return found, err
}

// VerifyDeployment compares every contract of the configured bonded market with this build: the runtime code
// at each address, masked as generate.sh states, against the hash this build expects; each contract's
// immutables and storage against the addresses of the deployment's other contracts, both ways; the vault's jury
// pin; and the constants this client computes with. Nothing it compares against is read from the deployment.
func (c *Client) VerifyDeployment(ctx context.Context) ([]DeploymentCheck, error) {
	if err := c.bonded(ctx); err != nil {
		return nil, err
	}
	found, err := c.readDeployment(ctx)
	if err != nil {
		return nil, err
	}
	checks := c.wiringChecks(ctx, found)
	checks = append(checks, c.codeChecks(found)...)
	checks = append(checks, found.immutableChecks()...)
	checks = append(checks, c.constantChecks(ctx)...)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	passed := 0
	for _, check := range checks {
		if check.IsPassed {
			passed++
			continue
		}
		c.cfg.Log.Debug().Str("check", check.Name).Str("expected", check.Expected).Str("found", check.Found).Msg(check.Problem)
	}
	c.cfg.Log.Info().Int("passed", passed).Int("checks", len(checks)).Str("marketplace", c.market.Hex()).Msg(deploymentSummaryMessage)
	return checks, nil
}

// wiringChecks read what each contract names as its peers. A contract that is not the one this build expects
// may not answer at all: that is a failed check, not an error.
func (c *Client) wiringChecks(ctx context.Context, found deployment) []DeploymentCheck {
	reads := []struct {
		name, holder, peer string
		contract           common.Address
		input              []byte
		decode             func([]byte) (common.Address, error)
		expected           common.Address
	}{
		{checkStakeMarketplace, roleStake, roleMarketplace, c.stake, c.vault.PackMarketplace(), c.vault.UnpackMarketplace, c.market},
		{checkStakeJury, roleStake, roleJury, c.stake, c.vault.PackJury(), c.vault.UnpackJury, c.jury},
		{checkJuryMarketplace, roleJury, roleMarketplace, c.jury, c.court.PackMarketplace(), c.court.UnpackMarketplace, c.market},
		{checkJuryStake, roleJury, roleStake, c.jury, c.court.PackStake(), c.court.UnpackStake, c.stake},
		{checkEscrowMarketplace, roleEscrow, roleMarketplace, c.escrow, c.rewards.PackMarketplace(), c.rewards.UnpackMarketplace, c.market},
		{checkReputationMarketplace, roleReputation, roleMarketplace, c.reputation, c.history.PackMarketplace(), c.history.UnpackMarketplace, c.market},
	}
	checks := make([]DeploymentCheck, 0, len(reads))
	for _, read := range reads {
		problem := fmt.Sprintf(wiringProblemFormat, read.holder, read.peer)
		answer, err := readContract(ctx, c, read.contract, read.input, read.decode)
		if err != nil {
			checks = append(checks, failedCheck(read.name, read.expected.Hex(), unreadableFound, problem))
			continue
		}
		c.cfg.Log.Trace().Str("check", read.name).Str("found", answer.Hex()).Msg("Read Sonic deployment wiring")
		if answer != read.expected {
			checks = append(checks, failedCheck(read.name, read.expected.Hex(), answer.Hex(), problem))
			continue
		}
		checks = append(checks, passedCheck(read.name, read.expected.Hex(), answer.Hex()))
	}
	return append(checks, c.treasuryCheck(ctx, found))
}

// treasuryCheck holds the escrow's commission recipient outside the market, in the escrow's own immutable.
func (c *Client) treasuryCheck(ctx context.Context, found deployment) DeploymentCheck {
	treasury, err := c.escrowTreasury(ctx)
	if err != nil {
		return failedCheck(checkEscrowTreasury, treasuryExpected, unreadableFound, treasuryProblem)
	}
	if wallet, isNamed, err := BuildTreasury(); err == nil && isNamed {
		c.compareTreasury(wallet, treasury)
	}
	isOwnContract := false
	for _, contract := range found.contracts() {
		isOwnContract = isOwnContract || treasury == contract.address
	}
	if treasury == (common.Address{}) || isOwnContract || !found.escrow.holds(treasury) {
		return failedCheck(checkEscrowTreasury, treasuryExpected, treasury.Hex(), treasuryProblem)
	}
	return passedCheck(checkEscrowTreasury, treasuryExpected, treasury.Hex())
}

// codeChecks compare each contract's masked runtime code with this build's.
func (c *Client) codeChecks(found deployment) []DeploymentCheck {
	names := []string{checkMarketplaceCode, checkStakeCode, checkJuryCode, checkEscrowCode, checkReputationCode, checkSettlementCode}
	checks := make([]DeploymentCheck, 0, len(names))
	for i, contract := range found.contracts() {
		check := c.codeCheck(names[i], contract)
		if contract.role == roleSettlement && !found.isLinked {
			check = failedCheck(names[i], contract.expected.MaskedHash, unreadableFound, linkProblem)
		}
		checks = append(checks, check)
	}
	return checks
}

func (c *Client) codeCheck(name string, contract deployedCode) DeploymentCheck {
	expected := contract.expected.MaskedHash
	if len(contract.code) == 0 {
		return failedCheck(name, expected, noCodeFound, fmt.Sprintf(noCodeProblemFormat, contract.role, contract.address.Hex()))
	}
	problem := fmt.Sprintf(codeProblemFormat, contract.role, contract.expected.Contract)
	hash, err := contract.maskedHash()
	if err != nil {
		return failedCheck(name, expected, err.Error(), problem)
	}
	c.cfg.Log.Debug().Str("contract", contract.role).Str("address", contract.address.Hex()).Str("maskedHash", hash.Hex()).Str("expected", expected).Msg("Hashed Sonic contract code")
	if hash.Hex() != expected {
		return failedCheck(name, expected, hash.Hex(), problem)
	}
	return passedCheck(name, expected, hash.Hex())
}

// immutableChecks hold each code's immutables to the deployment's own addresses: the marketplace's to its
// vault, jury, escrow and reputation, every contract's marketplace to this marketplace and the library's own
// address to where it is.
func (d deployment) immutableChecks() []DeploymentCheck {
	holds := []struct {
		name, peer string
		holder     deployedCode
		address    common.Address
	}{
		{checkMarketplaceEscrow, roleEscrow, d.market, d.escrow.address},
		{checkMarketplaceReputation, roleReputation, d.market, d.reputation.address},
		{checkMarketplaceStake, roleStake, d.market, d.stake.address},
		{checkMarketplaceJury, roleJury, d.market, d.jury.address},
		{checkStakeMarketplace, roleMarketplace, d.stake, d.market.address},
		{checkEscrowMarketplace, roleMarketplace, d.escrow, d.market.address},
		{checkReputationMarketplace, roleMarketplace, d.reputation, d.market.address},
	}
	checks := make([]DeploymentCheck, 0, len(holds)+3)
	for _, hold := range holds {
		name := hold.name + " immutable"
		if !hold.holder.holds(hold.address) {
			checks = append(checks, failedCheck(name, hold.address.Hex(), d.immutableFound(hold.holder), fmt.Sprintf(immutableProblemFormat, hold.holder.role, hold.peer)))
			continue
		}
		checks = append(checks, passedCheck(name, hold.address.Hex(), hold.address.Hex()))
	}
	return append(checks, d.linkCheck(), d.libraryAddressCheck(), d.distinctCheck())
}

// immutableFound says what a code holds instead, for the check's message.
func (d deployment) immutableFound(holder deployedCode) string {
	values, err := holder.immutables()
	if err != nil {
		return err.Error()
	}
	words := make([]string, 0, len(values))
	for _, value := range values {
		words = append(words, common.BytesToAddress(value.Bytes()).Hex())
	}
	return strings.Join(words, " ")
}

func (d deployment) linkCheck() DeploymentCheck {
	if !d.isLinked {
		return failedCheck(checkMarketplaceSettlement, linkExpected, unreadableFound, linkProblem)
	}
	return passedCheck(checkMarketplaceSettlement, linkExpected, d.settlement.address.Hex())
}

func (d deployment) libraryAddressCheck() DeploymentCheck {
	expected := d.settlement.address.Hex()
	if !d.isLinked || !d.settlement.holds(d.settlement.address) {
		return failedCheck(checkSettlementAddress, expected, d.immutableFound(d.settlement), libraryAddressProblem)
	}
	return passedCheck(checkSettlementAddress, expected, expected)
}

func (d deployment) distinctCheck() DeploymentCheck {
	seen := map[common.Address]bool{}
	addresses := make([]string, 0, len(d.contracts()))
	for _, contract := range d.contracts() {
		seen[contract.address] = true
		addresses = append(addresses, contract.address.Hex())
	}
	found := strings.Join(addresses, " ")
	if len(seen) != len(addresses) || seen[common.Address{}] {
		return failedCheck(checkDistinctAddresses, distinctExpected, found, distinctProblem)
	}
	return passedCheck(checkDistinctAddresses, distinctExpected, found)
}

// constantChecks hold the vault's jury pin to this build's jury and the constants this client computes with to
// the deployment's.
func (c *Client) constantChecks(ctx context.Context) []DeploymentCheck {
	pinned, err := readContract(ctx, c, c.stake, c.vault.PackJURYCODEHASH(), c.vault.UnpackJURYCODEHASH)
	pin := valueCheck(checkJuryPin, bindings.JuryCode.MaskedHash, common.Hash(pinned).Hex(), pinProblem)
	if err != nil {
		pin = failedCheck(checkJuryPin, bindings.JuryCode.MaskedHash, unreadableFound, pinProblem)
	}
	commission := new(big.Int).SetUint64(platformCommissionPercent * basisPointsPerPercent)
	commissionCheck := failedCheck(checkCommission, commission.String(), unreadableFound, commissionProblem)
	if found, err := readContract(ctx, c, c.escrow, c.rewards.PackCOMMISSIONBPS(), c.rewards.UnpackCOMMISSIONBPS); err == nil {
		commissionCheck = valueCheck(checkCommission, commission.String(), found.String(), commissionProblem)
	}
	noInputs := failedCheck(checkNoInputs, NoInputs.Hex(), unreadableFound, noInputsProblem)
	if found, err := readContract(ctx, c, c.jury, c.court.PackNOINPUTS(), c.court.UnpackNOINPUTS); err == nil {
		noInputs = valueCheck(checkNoInputs, NoInputs.Hex(), common.Hash(found).Hex(), noInputsProblem)
	}
	return []DeploymentCheck{pin, commissionCheck, noInputs}
}

// valueCheck compares a rendered value with the one this build expects.
func valueCheck(name, expected, found, problem string) DeploymentCheck {
	if expected != found {
		return failedCheck(name, expected, found, problem)
	}
	return passedCheck(name, expected, found)
}

// Marketplace is the configured marketplace address.
func (c *Client) Marketplace() string { return c.market.Hex() }

const (
	deploymentRecordPrefix = "deployment-"
	// Values: the marketplace, the failed checks.
	deploymentFailedFormat = "the bonded market at %s fails its deployment check (%s): dispat marketplace verify-deployment lists each check; stake and bonded jobs are refused on it"
	recordFingerprintBytes = 8
)

// expectationFingerprint names this build's expected codes, so a check journaled by a build that expected other
// code, or checked less, is not taken as passed.
func expectationFingerprint() string {
	var hashes []string
	for _, expected := range []bindings.ExpectedCode{bindings.MarketplaceCode, bindings.StakeCode, bindings.JuryCode, bindings.EscrowCode, bindings.ReputationCode, bindings.SettlementCode} {
		hashes = append(hashes, expected.MaskedHash)
	}
	return common.Bytes2Hex(crypto.Keccak256([]byte(strings.Join(hashes, ",")))[:recordFingerprintBytes])
}

// CheckDeployment refuses a deployment that fails VerifyDeployment. The wiring and the code it reads cannot
// change once deployed, so a passed check is journaled per marketplace address and build and not read again.
func (c *Client) CheckDeployment(ctx context.Context) error {
	path, err := c.journalPath(deploymentRecordPrefix + c.chainID.String() + "-" + c.market.Hex() + "-" + expectationFingerprint())
	if err != nil {
		return err
	}
	_, err = os.Stat(path)
	if err == nil {
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	checks, err := c.VerifyDeployment(ctx)
	if err != nil {
		return err
	}
	var failed []string
	for _, check := range checks {
		if !check.IsPassed {
			failed = append(failed, check.Name)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf(deploymentFailedFormat, c.market.Hex(), strings.Join(failed, ", "))
	}
	return writeRecord(path, checks)
}
