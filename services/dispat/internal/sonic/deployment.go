//go:build !tinygo

package sonic

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

const (
	codeReadError = "Sonic contract code unavailable at %s"
	// A library's runtime code holds its own address in the last bytes of a word.
	addressWordBytes = 32
	unreadableFound  = "no answer"
)

// DeploymentCheck is one property of the bonded market's deployment: what this build expects and what the chain
// holds.
type DeploymentCheck struct {
	Name, Expected, Found string
	IsPassed              bool
}

func addressCheck(name string, expected, found common.Address) DeploymentCheck {
	return DeploymentCheck{Name: name, Expected: expected.Hex(), Found: found.Hex(), IsPassed: expected == found && found != (common.Address{})}
}

func (c *Client) code(ctx context.Context, address common.Address) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, rpcTimeout)
	defer cancel()
	code, err := c.rpc.CodeAt(ctx, address, nil)
	if err != nil {
		return nil, fmt.Errorf(codeReadError, address.Hex())
	}
	return code, nil
}

// VerifyDeployment reads what the deploy script checks: the jury's runtime code hash against the vault's pinned
// DispatStake.JURY_CODE_HASH, the vault's, the jury's, the escrow's and the reputation's wiring to this
// marketplace, the escrow's treasury, and the marketplace's link to this build's DispatBondedSettlement.
func (c *Client) VerifyDeployment(ctx context.Context) ([]DeploymentCheck, error) {
	if err := c.bonded(ctx); err != nil {
		return nil, err
	}
	reads := []struct {
		name     string
		contract common.Address
		input    []byte
		decode   func([]byte) (common.Address, error)
		expected common.Address
	}{
		{"stake.marketplace", c.stake, c.vault.PackMarketplace(), c.vault.UnpackMarketplace, c.market},
		{"stake.jury", c.stake, c.vault.PackJury(), c.vault.UnpackJury, c.jury},
		{"jury.marketplace", c.jury, c.court.PackMarketplace(), c.court.UnpackMarketplace, c.market},
		{"jury.stake", c.jury, c.court.PackStake(), c.court.UnpackStake, c.stake},
		{"escrow.marketplace", c.escrow, c.rewards.PackMarketplace(), c.rewards.UnpackMarketplace, c.market},
		{"reputation.marketplace", c.reputation, c.history.PackMarketplace(), c.history.UnpackMarketplace, c.market},
	}
	var checks []DeploymentCheck
	for _, read := range reads {
		found, err := readContract(ctx, c, read.contract, read.input, read.decode)
		if err != nil {
			// A contract that is not the one this build expects may not answer at all: that is a failed check.
			checks = append(checks, DeploymentCheck{Name: read.name, Expected: read.expected.Hex(), Found: unreadableFound})
			continue
		}
		checks = append(checks, addressCheck(read.name, read.expected, found))
	}
	treasury, err := readContract(ctx, c, c.escrow, c.rewards.PackTreasury(), c.rewards.UnpackTreasury)
	if err != nil {
		return nil, err
	}
	isOwnContract := treasury == c.market || treasury == c.escrow || treasury == c.stake || treasury == c.jury
	checks = append(checks, DeploymentCheck{Name: "escrow.treasury", Expected: "an account outside the market", Found: treasury.Hex(), IsPassed: treasury != (common.Address{}) && !isOwnContract})
	pinned, err := readContract(ctx, c, c.stake, c.vault.PackJURYCODEHASH(), c.vault.UnpackJURYCODEHASH)
	if err != nil {
		return nil, err
	}
	juryCode, err := c.code(ctx, c.jury)
	if err != nil {
		return nil, err
	}
	found := crypto.Keccak256Hash(juryCode)
	checks = append(checks, DeploymentCheck{Name: "jury code hash", Expected: common.Hash(pinned).Hex(), Found: found.Hex(), IsPassed: len(juryCode) != 0 && found == pinned})
	link, err := c.settlementLink(ctx)
	if err != nil {
		return nil, err
	}
	return append(checks, link), nil
}

// settlementLink finds the library address at every link offset of the marketplace's runtime code and compares
// that library's runtime code, its own address zeroed, with this build's DispatBondedSettlement.
func (c *Client) settlementLink(ctx context.Context) (DeploymentCheck, error) {
	check := DeploymentCheck{Name: "settlement library", Expected: "DispatBondedSettlement of this build at every link"}
	market, err := c.code(ctx, c.market)
	if err != nil {
		return check, err
	}
	var library common.Address
	for i, offset := range bindings.SettlementLinkOffsets {
		if offset+common.AddressLength > len(market) {
			check.Found = "marketplace code shorter than this build's"
			return check, nil
		}
		linked := common.BytesToAddress(market[offset : offset+common.AddressLength])
		if i > 0 && linked != library {
			check.Found = "links to " + library.Hex() + " and " + linked.Hex()
			return check, nil
		}
		library = linked
	}
	check.Found = library.Hex()
	code, err := c.code(ctx, library)
	if err != nil {
		return check, err
	}
	expected := hexutil.MustDecode(bindings.SettlementRuntime)
	own := bindings.SettlementAddressOffset + addressWordBytes - common.AddressLength
	if len(code) != len(expected) || !bytes.Equal(code[own:own+common.AddressLength], library.Bytes()) {
		return check, nil
	}
	zeroed := bytes.Clone(code)
	copy(zeroed[own:own+common.AddressLength], make([]byte, common.AddressLength))
	check.IsPassed = bytes.Equal(zeroed, expected)
	return check, nil
}

// Marketplace is the configured marketplace address.
func (c *Client) Marketplace() string { return c.market.Hex() }

const (
	deploymentRecordPrefix = "deployment-"
	// Values: the marketplace, the failed checks.
	deploymentFailedFormat = "the bonded market at %s fails its deployment check (%s): dispat marketplace verify-deployment lists each check; stake and bonded jobs are refused on it"
)

// CheckDeployment refuses a deployment that fails VerifyDeployment. The wiring and the code it reads cannot
// change once deployed, so a passed check is journaled per marketplace address and not read again.
func (c *Client) CheckDeployment(ctx context.Context) error {
	path, err := c.journalPath(deploymentRecordPrefix + c.chainID.String() + "-" + c.market.Hex())
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); err == nil {
		return nil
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
