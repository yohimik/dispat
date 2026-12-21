// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package config

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/spf13/pflag"

	public "github.com/yohimik/dispat/pkg/models"
)

// NetworkFlag is the command-line flag that selects another entry of a named sonic block for one invocation.
const NetworkFlag = "network"

// The places a sonic block is written, as refusals and the network log name them.
const (
	ProjectSonicBlock = "execution.decentralized.sonic"
	MinerSonicBlock   = "miner.sonic"
)

const (
	mixedSonicFormsError               = "sonic: chainId, rpcEnv, signerEnv and marketplace cannot be combined with networks; state them in each networks entry"
	missingSonicNetworksErrorFormat    = "sonic.network %q needs sonic.networks to name it"
	missingSonicNetworkError           = "sonic.networks needs sonic.network to name the entry used without --network"
	invalidSonicNetworkNameErrorFormat = "sonic.networks name %q must be lowercase letters and digits, in words joined by single hyphens"
	unknownSonicNetworkErrorFormat     = "sonic.network %q is not an entry of sonic.networks (configured: %s)"
	sharedSonicNetworkErrorFormat      = "sonic.networks %q and %q name the same chainId and marketplace"
	sharedSonicSignerErrorFormat       = "sonic.networks %q and %q name the same chainId and signerEnv; a key signs for one marketplace per chain"
	sharedSonicSignerAcrossBlocksError = "execution.decentralized.sonic and miner.sonic name the same chainId and signerEnv with different marketplaces; a key signs for one marketplace per chain"
	invalidSonicNetworkErrorFormat     = "sonic.networks[%q]: %w"
	minerSignerWithNetworksError       = "signerEnv cannot be combined with sonic.networks; state signerEnv in each sonic.networks entry, the key that entry signs with"
	unknownNetworkFlagErrorFormat      = "--network %q is not an entry of %s.networks (configured: %s)"
	emptyNetworkFlagError              = "--network needs the name of a sonic.networks entry"
	sonicNetworkNameSeparator          = ", "
	sonicNetworkIdentityFormat         = "%d/%s"
)

var sonicNetworkName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// validateSonicForm checks the named form's own rules; each entry is then validated as a flat block is.
// minerSigner is miner.signerEnv, which would sign on every network and is refused beside named networks.
func validateSonicForm(c *public.SonicConfig, minerSigner string) error {
	if len(c.Networks) == 0 {
		return fmt.Errorf(missingSonicNetworksErrorFormat, c.Network)
	}
	if c.IsFlatFormWritten() {
		return errors.New(mixedSonicFormsError)
	}
	if c.Network == "" {
		return errors.New(missingSonicNetworkError)
	}
	if minerSigner != "" {
		return errors.New(minerSignerWithNetworksError)
	}
	names := sortedKeys(c.Networks)
	for _, name := range names {
		if !sonicNetworkName.MatchString(name) {
			return fmt.Errorf(invalidSonicNetworkNameErrorFormat, name)
		}
	}
	if _, ok := c.Networks[c.Network]; !ok {
		return fmt.Errorf(unknownSonicNetworkErrorFormat, c.Network, strings.Join(names, sonicNetworkNameSeparator))
	}
	return refuseSharedSonicNetworks(c.Networks, names)
}

// refuseSharedSonicNetworks refuses two names for one deployment: the names are local labels, and two of them
// for the same chain and marketplace would let one invocation's state pass for another's. It also refuses one key
// on two marketplaces of one chain, whose journal holds the jobs of one marketplace at a time; one key on two
// chains is allowed.
func refuseSharedSonicNetworks(networks map[string]public.SonicConfig, names []string) error {
	deployments := make(map[string]string, len(names))
	signers := make(map[string]string, len(names))
	for _, name := range names {
		network := networks[name]
		deployment := fmt.Sprintf(sonicNetworkIdentityFormat, network.ChainID, strings.ToLower(network.Marketplace))
		if earlier, ok := deployments[deployment]; ok {
			return fmt.Errorf(sharedSonicNetworkErrorFormat, earlier, name)
		}
		deployments[deployment] = name
		if network.SignerEnv == "" {
			continue
		}
		signer := fmt.Sprintf(sonicNetworkIdentityFormat, network.ChainID, network.SignerEnv)
		if earlier, ok := signers[signer]; ok {
			return fmt.Errorf(sharedSonicSignerErrorFormat, earlier, name)
		}
		signers[signer] = name
	}
	return nil
}

// sonicBlock is one sonic block of the file and where it is written.
type sonicBlock struct {
	label  string
	config **public.SonicConfig
}

func sonicBlocks(c *File) []sonicBlock {
	var blocks []sonicBlock
	if c.Execution != nil && c.Execution.Decentralized != nil && c.Execution.Decentralized.Sonic != nil {
		blocks = append(blocks, sonicBlock{label: ProjectSonicBlock, config: &c.Execution.Decentralized.Sonic})
	}
	if c.Miner != nil && c.Miner.Sonic != nil {
		blocks = append(blocks, sonicBlock{label: MinerSonicBlock, config: &c.Miner.Sonic})
	}
	return blocks
}

// selectSonicNetworks replaces every named sonic block with the entry this invocation uses: the one --network
// names, else the block's own network. It is the one place the named form is resolved, so everything after the
// loader reads a flat block. A flat block is left as written; whether --network may be used with it is the
// command's question, because only the command knows which block it reads.
func selectSonicNetworks(c *File, flags *pflag.FlagSet) error {
	requested, isRequested := readNetworkFlag(flags)
	if isRequested && requested == "" {
		return errors.New(emptyNetworkFlagError)
	}
	c.SonicNetworks = nil
	for _, block := range sonicBlocks(c) {
		selection, err := selectSonicNetwork(block, requested)
		if err != nil {
			return err
		}
		c.SonicNetworks = append(c.SonicNetworks, selection)
	}
	return refuseOneSignerAcrossBlocks(c)
}

// refuseOneSignerAcrossBlocks refuses a file whose project and miner blocks, as this invocation resolves them, sign
// with one key for two marketplaces of one chain: the signer's journal holds one marketplace's jobs per chain, so the
// miner and the project would refuse each other at run time. The miner signs with miner.signerEnv where it is set.
func refuseOneSignerAcrossBlocks(c *File) error {
	if c.Execution == nil || c.Execution.Decentralized == nil || c.Execution.Decentralized.Sonic == nil ||
		c.Miner == nil || c.Miner.Sonic == nil {
		return nil
	}
	project, miner := c.Execution.Decentralized.Sonic, c.Miner.Sonic
	minerSigner := miner.SignerEnv
	if c.Miner.SignerEnv != "" {
		minerSigner = c.Miner.SignerEnv
	}
	if project.ChainID != miner.ChainID || project.SignerEnv == "" || project.SignerEnv != minerSigner ||
		strings.EqualFold(project.Marketplace, miner.Marketplace) {
		return nil
	}
	return errors.New(sharedSonicSignerAcrossBlocksError)
}

func selectSonicNetwork(block sonicBlock, requested string) (public.SonicNetworkSelection, error) {
	written := *block.config
	if !written.IsNamed() {
		return public.SonicNetworkSelection{Block: block.label, ChainID: written.ChainID, Marketplace: written.Marketplace}, nil
	}
	name := written.Network
	if requested != "" {
		name = requested
	}
	entry, ok := written.Networks[name]
	if !ok {
		return public.SonicNetworkSelection{}, fmt.Errorf(unknownNetworkFlagErrorFormat, name, block.label,
			strings.Join(sortedKeys(written.Networks), sonicNetworkNameSeparator))
	}
	*block.config = &entry
	return public.SonicNetworkSelection{
		Block: block.label, Name: name, ConfiguredName: written.Network, IsOverridden: name != written.Network,
		ChainID: entry.ChainID, Marketplace: entry.Marketplace,
	}, nil
}

// readNetworkFlag is the --network value the invocation passed, and nothing for a flag set that does not declare
// the flag or never set it.
func readNetworkFlag(flags *pflag.FlagSet) (string, bool) {
	if flags == nil {
		return "", false
	}
	flag := flags.Lookup(NetworkFlag)
	if flag == nil || !flag.Changed {
		return "", false
	}
	return flag.Value.String(), true
}

// FindSonicNetwork is the network the named block resolved to, if the file writes that block.
func FindSonicNetwork(c *File, block string) (public.SonicNetworkSelection, bool) {
	for _, selection := range c.SonicNetworks {
		if selection.Block == block {
			return selection, true
		}
	}
	return public.SonicNetworkSelection{}, false
}
