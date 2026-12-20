//go:build !tinygo

package sonic

import (
	"fmt"
	"regexp"

	"github.com/ethereum/go-ethereum/common"
)

// buildTreasury is dispat's own treasury wallet, stamped by the release build with
// -ldflags "-X github.com/yohimik/dispat/services/dispat/internal/sonic.buildTreasury=<address>" from
// DISPAT_TREASURY (scripts/treasury-ldflags.sh). Declared without a value: TinyGo's -X ignores a variable that
// has one, and an empty value is a build that names no treasury (a local build, a fork, a test).
var buildTreasury string

// treasuryAddressPattern is the one spelling a stamped treasury may take: 0x and 40 hexadecimal digits.
var treasuryAddressPattern = regexp.MustCompile(`^0x[0-9a-fA-F]{40}$`)

const (
	// Values: the stamped value.
	buildTreasuryErrorFormat = "this build's treasury wallet %q is not a nonzero 0x-prefixed address of 40 hexadecimal digits: the binary was built with a malformed DISPAT_TREASURY"
	// Values: the commission recipient.
	independentTreasuryFormat = "an independent deployment: its commission goes to %s"
	buildTreasuryMessage      = "the deployment pays this build's treasury wallet"
)

// BuildTreasury returns the treasury wallet this build names and whether it names one. A stamped value that is
// not a nonzero address is an error, so a malformed stamp is never read as "no treasury".
func BuildTreasury() (common.Address, bool, error) {
	if buildTreasury == "" {
		return common.Address{}, false, nil
	}
	address := common.HexToAddress(buildTreasury)
	if !treasuryAddressPattern.MatchString(buildTreasury) || address == (common.Address{}) {
		return common.Address{}, false, fmt.Errorf(buildTreasuryErrorFormat, buildTreasury)
	}
	return address, true, nil
}

// TreasuryNote says whom a checked deployment's commission pays, against the treasury wallet this build names.
// It is information: an independent deployment is a legitimate one.
type TreasuryNote struct {
	Treasury        common.Address
	IsShown         bool
	IsBuildTreasury bool
}

// Message is the note's line.
func (n TreasuryNote) Message() string {
	if n.IsBuildTreasury {
		return buildTreasuryMessage
	}
	return fmt.Sprintf(independentTreasuryFormat, n.Treasury.Hex())
}

// NoteTreasury compares the commission recipient the escrow.treasury check read with this build's treasury
// wallet. Nothing is shown when the build names no treasury or the check read no address.
func NoteTreasury(checks []DeploymentCheck) (TreasuryNote, error) {
	wallet, isNamed, err := BuildTreasury()
	if err != nil || !isNamed {
		return TreasuryNote{}, err
	}
	for _, check := range checks {
		if check.Name != checkEscrowTreasury || !treasuryAddressPattern.MatchString(check.Found) {
			continue
		}
		treasury := common.HexToAddress(check.Found)
		return TreasuryNote{Treasury: treasury, IsShown: true, IsBuildTreasury: treasury == wallet}, nil
	}
	return TreasuryNote{}, nil
}
