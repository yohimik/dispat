//go:build !tinygo

package sonic

import (
	"context"
	"fmt"
	"regexp"
	"sync"

	"github.com/ethereum/go-ethereum/common"
)

// buildTreasury is dispat's own treasury wallet, stamped by the release build with
// -ldflags "-X github.com/yohimik/dispat/services/dispat/internal/sonic.buildTreasury=<address>" from
// DISPAT_TREASURY (scripts/treasury-ldflags.sh). Declared without a value: TinyGo's -X ignores a variable that
// has one, and an empty value is a build that names no treasury (a local build, a fork, a test).
var buildTreasury string

// treasuryAddressPattern is the one spelling a stamped treasury may take: 0x and 40 hexadecimal digits.
var treasuryAddressPattern = regexp.MustCompile(`^0x[0-9a-fA-F]{40}$`)

// processTreasuries holds, per chain and marketplace, whether this process compared the escrow's treasury with
// the build's treasury wallet: one attempt and one warning, however many clients connect.
var processTreasuries = newTreasuryBook()

const (
	// Values: the stamped value.
	buildTreasuryErrorFormat = "this build's treasury wallet %q is not a nonzero 0x-prefixed address of 40 hexadecimal digits: the binary was built with a malformed DISPAT_TREASURY"
	// Values: the escrow's treasury, the build's treasury wallet.
	foreignTreasuryFormat    = "this marketplace pays its commission to %s, not to this build's treasury %s: it is not the marketplace this build was released for"
	unreadTreasuryMessage    = "the marketplace's treasury could not be read; this build's treasury wallet is not compared"
	buildTreasuryMatchedText = "the marketplace pays this build's treasury wallet"
	// BuildTreasuryPaidMessage is verify-deployment's line for a deployment that pays this build's treasury wallet.
	BuildTreasuryPaidMessage = "the deployment pays this build's treasury wallet"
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

// treasuryEntry is what a process knows about one marketplace's treasury.
type treasuryEntry struct {
	isTried, isCompared bool
}

type treasuryBook struct {
	mu      sync.Mutex
	entries map[string]treasuryEntry
}

func newTreasuryBook() *treasuryBook { return &treasuryBook{entries: map[string]treasuryEntry{}} }

// update changes one marketplace's entry under the lock and returns the entry as it was before.
func (b *treasuryBook) update(key string, change func(*treasuryEntry)) treasuryEntry {
	b.mu.Lock()
	defer b.mu.Unlock()
	entry := b.entries[key]
	before := entry
	change(&entry)
	b.entries[key] = entry
	return before
}

func (c *Client) treasuryKey() string { return c.chainID.String() + "-" + c.market.Hex() }

// escrowTreasury is the escrow's commission recipient, read once per client: the deployment check and the
// treasury note share the read.
func (c *Client) escrowTreasury(ctx context.Context) (common.Address, error) {
	if c.treasury != nil {
		return *c.treasury, nil
	}
	treasury, err := readContract(ctx, c, c.escrow, c.rewards.PackTreasury(), c.rewards.UnpackTreasury)
	if err != nil {
		return common.Address{}, err
	}
	c.treasury = &treasury
	return treasury, nil
}

// noteBuildTreasury compares the marketplace's treasury with the treasury wallet this build names, once per
// process and marketplace. A build that names none reads nothing. It never refuses: an independent deployment is
// legitimate, and a rebuilt binary names whatever its builder set, so this is information for a user of a
// released build, not a security check. A failed read is logged at debug level and not repeated.
func (c *Client) noteBuildTreasury(ctx context.Context) {
	wallet, isNamed, err := BuildTreasury()
	if err == nil && !isNamed {
		return
	}
	if processTreasuries.update(c.treasuryKey(), func(entry *treasuryEntry) { entry.isTried = true }).isTried {
		return
	}
	if err != nil {
		c.cfg.Log.Warn().Str("marketplace", c.market.Hex()).Str("chainId", c.chainID.String()).Msg(err.Error())
		return
	}
	treasury, err := c.escrowTreasury(ctx)
	if err != nil {
		c.cfg.Log.Debug().Err(err).Str("marketplace", c.market.Hex()).Str("chainId", c.chainID.String()).Msg(unreadTreasuryMessage)
		return
	}
	c.compareTreasury(wallet, treasury)
}

// compareTreasury warns, once per process and marketplace, when the marketplace pays another treasury.
func (c *Client) compareTreasury(wallet, treasury common.Address) {
	if processTreasuries.update(c.treasuryKey(), func(entry *treasuryEntry) { entry.isCompared = true }).isCompared {
		return
	}
	log := c.cfg.Log
	if treasury == wallet {
		log.Debug().Str("marketplace", c.market.Hex()).Str("chainId", c.chainID.String()).Msg(buildTreasuryMatchedText)
		return
	}
	log.Warn().Str("marketplace", c.market.Hex()).Str("chainId", c.chainID.String()).Str("treasury", treasury.Hex()).Str("buildTreasury", wallet.Hex()).
		Msgf(foreignTreasuryFormat, treasury.Hex(), wallet.Hex())
}

// IsBuildTreasuryPaid is whether the escrow.treasury check of checks read this build's treasury wallet: false when
// the build names none, its stamp is malformed, or the check read no address. A deployment that pays another
// treasury, and a malformed stamp, were already warned about when the client connected; the treasury code never
// refuses, so neither ends a verification.
func IsBuildTreasuryPaid(checks []DeploymentCheck) bool {
	wallet, isNamed, err := BuildTreasury()
	if err != nil || !isNamed {
		return false
	}
	for _, check := range checks {
		if check.Name == checkEscrowTreasury && treasuryAddressPattern.MatchString(check.Found) {
			return common.HexToAddress(check.Found) == wallet
		}
	}
	return false
}
