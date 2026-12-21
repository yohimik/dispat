// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package config

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/pflag"
	"github.com/stretchr/testify/require"

	public "github.com/yohimik/dispat/pkg/models"
)

const (
	mainnetSonicEntry = `{"chainId":146,"rpcEnv":"SONIC_RPC","signerEnv":"SONIC_KEY","marketplace":"0x00000000000000000000000000000000000000aa"}`
	testnetSonicEntry = `{"chainId":14601,"rpcEnv":"SONIC_TESTNET_RPC","signerEnv":"SONIC_TESTNET_KEY","marketplace":"0x00000000000000000000000000000000000000bb"}`
	namedSonicBlock   = `{"network":"mainnet","networks":{"mainnet":` + mainnetSonicEntry + `,"testnet":` + testnetSonicEntry + `}}`
)

// sonicFile is a configuration whose project and miner both write the given sonic block.
func sonicFile(project, miner string) string {
	return `{"spaces":{"libs":{"path":"packages"}},"execution":{"decentralized":{"sonic":` + project + `}},"miner":{"sonic":` + miner + `}}`
}

func loadSonicFile(t *testing.T, raw string, network ...string) (*File, error) {
	t.Helper()
	root := writeRawFile(t, raw, "packages")
	flags := pflag.NewFlagSet("test", pflag.ContinueOnError)
	flags.String(NetworkFlag, "", "")
	for _, name := range network {
		require.NoError(t, flags.Set(NetworkFlag, name))
	}
	return Load(filepath.Join(root, "dispat.json"), flags)
}

func TestSonicNamedNetworksResolveToTheConfiguredEntryOrTheFlag(t *testing.T) {
	cfg, err := loadSonicFile(t, sonicFile(namedSonicBlock, namedSonicBlock))
	require.NoError(t, err)
	mainnet := public.SonicConfig{ChainID: 146, RPCEnv: "SONIC_RPC", SignerEnv: "SONIC_KEY", Marketplace: "0x00000000000000000000000000000000000000aa"}
	require.Equal(t, mainnet, *cfg.Execution.Decentralized.Sonic)
	require.Equal(t, mainnet, *cfg.Miner.Sonic)
	selection, ok := FindSonicNetwork(cfg, MinerSonicBlock)
	require.True(t, ok)
	require.Equal(t, public.SonicNetworkSelection{Block: MinerSonicBlock, Name: "mainnet", ConfiguredName: "mainnet", ChainID: 146, Marketplace: mainnet.Marketplace}, selection)

	cfg, err = loadSonicFile(t, sonicFile(namedSonicBlock, namedSonicBlock), "testnet")
	require.NoError(t, err)
	testnet := public.SonicConfig{ChainID: 14601, RPCEnv: "SONIC_TESTNET_RPC", SignerEnv: "SONIC_TESTNET_KEY", Marketplace: "0x00000000000000000000000000000000000000bb"}
	require.Equal(t, testnet, *cfg.Execution.Decentralized.Sonic, "credentials come from the selected entry alone")
	require.Equal(t, testnet, *cfg.Miner.Sonic)
	selection, ok = FindSonicNetwork(cfg, ProjectSonicBlock)
	require.True(t, ok)
	require.Equal(t, public.SonicNetworkSelection{Block: ProjectSonicBlock, Name: "testnet", ConfiguredName: "mainnet", IsOverridden: true, ChainID: 14601, Marketplace: testnet.Marketplace}, selection)
}

func TestSonicFlatBlockStaysAsWritten(t *testing.T) {
	cfg, err := loadSonicFile(t, sonicFile(mainnetSonicEntry, mainnetSonicEntry), "testnet")
	require.NoError(t, err, "the command, not the loader, refuses --network beside a flat block")
	selection, ok := FindSonicNetwork(cfg, ProjectSonicBlock)
	require.True(t, ok)
	require.False(t, selection.IsNamed())
	require.Equal(t, uint64(146), cfg.Miner.Sonic.ChainID)
}

// The names are local labels: a named block resolving to the values of a flat one must leave the effective
// configuration, and so every document built from it, byte for byte the same.
func TestSonicNamedFormResolvesToTheSameBytesAsTheFlatForm(t *testing.T) {
	flat, err := loadSonicFile(t, sonicFile(testnetSonicEntry, testnetSonicEntry))
	require.NoError(t, err)
	named, err := loadSonicFile(t, sonicFile(namedSonicBlock, namedSonicBlock), "testnet")
	require.NoError(t, err)
	flatBytes, err := json.Marshal(flat)
	require.NoError(t, err)
	namedBytes, err := json.Marshal(named)
	require.NoError(t, err)
	require.Equal(t, string(flatBytes), string(namedBytes))
	require.NotContains(t, string(namedBytes), "testnet")
}

func TestSonicNamedFormRefusals(t *testing.T) {
	entry := func(chain, marketplace string) string {
		return `{"chainId":` + chain + `,"rpcEnv":"RPC_` + chain + `","marketplace":"` + marketplace + `"}`
	}
	signed := func(chain, marketplace, signer string) string {
		return `{"chainId":` + chain + `,"rpcEnv":"RPC_` + chain + `","signerEnv":"` + signer + `","marketplace":"` + marketplace + `"}`
	}
	market, otherMarket := "0x00000000000000000000000000000000000000aa", "0x00000000000000000000000000000000000000bb"
	for name, tc := range map[string]struct{ block, minerSigner, message string }{
		"flat keys beside networks": {block: `{"chainId":146,"network":"mainnet","networks":{"mainnet":` + mainnetSonicEntry + `}}`,
			message: "sonic: chainId, rpcEnv, signerEnv and marketplace cannot be combined with networks; state them in each networks entry"},
		"network without networks": {block: `{"network":"mainnet"}`, message: `sonic.network "mainnet" needs sonic.networks to name it`},
		"networks without network": {block: `{"networks":{"mainnet":` + mainnetSonicEntry + `}}`,
			message: "sonic.networks needs sonic.network to name the entry used without --network"},
		"uppercase name": {block: `{"network":"Main","networks":{"Main":` + mainnetSonicEntry + `}}`,
			message: `sonic.networks name "Main" must be lowercase letters and digits, in words joined by single hyphens`},
		"unknown default": {block: `{"network":"testnet","networks":{"mainnet":` + mainnetSonicEntry + `}}`,
			message: `sonic.network "testnet" is not an entry of sonic.networks (configured: mainnet)`},
		"one deployment under two names": {block: `{"network":"a","networks":{"a":` + entry("146", market) + `,"b":` + entry("146", "0x"+strings.ToUpper(market[2:])) + `}}`,
			message: `sonic.networks "a" and "b" name the same chainId and marketplace`},
		"one key on two marketplaces of one chain": {block: `{"network":"a","networks":{"a":` + signed("146", market, "SONIC_KEY") + `,"b":` + signed("146", otherMarket, "SONIC_KEY") + `}}`,
			message: `sonic.networks "a" and "b" name the same chainId and signerEnv; a key signs for one marketplace per chain`},
		"entry without rpcEnv": {block: `{"network":"mainnet","networks":{"mainnet":` + mainnetSonicEntry + `,"testnet":{"chainId":14601,"marketplace":"` + market + `"}}}`,
			message: `sonic.networks["testnet"]: Sonic requires a positive chainId and valid RPC and signer environment variable names`},
		"entry with a bad marketplace": {block: `{"network":"mainnet","networks":{"mainnet":` + entry("146", "0x0") + `}}`,
			message: `sonic.networks["mainnet"]: sonic.marketplace requires a nonzero 20-byte Ethereum address`},
		"nested networks": {block: `{"network":"mainnet","networks":{"mainnet":{"networks":{"inner":` + mainnetSonicEntry + `}}}}`,
			message: `unknown key "miner.sonic.networks.mainnet.networks"`},
		"miner signer beside networks": {block: namedSonicBlock, minerSigner: "MINER_KEY",
			message: "miner: signerEnv cannot be combined with sonic.networks; state signerEnv in each sonic.networks entry, the key that entry signs with"},
	} {
		t.Run(name, func(t *testing.T) {
			miner := `{"sonic":` + tc.block + `}`
			if tc.minerSigner != "" {
				miner = `{"signerEnv":"` + tc.minerSigner + `","sonic":` + tc.block + `}`
			}
			_, err := loadSonicFile(t, `{"spaces":{"libs":{"path":"packages"}},"miner":`+miner+`}`)
			require.ErrorContains(t, err, tc.message)
		})
	}
	_, err := loadSonicFile(t, sonicFile(`{"network":"mainnet","networks":{"mainnet":`+mainnetSonicEntry+`}}`, mainnetSonicEntry))
	require.NoError(t, err)
	_, err = loadSonicFile(t, sonicFile(mainnetSonicEntry, `{"network":"mainnet","networks":{"mainnet":`+signed("146", market, "SONIC_KEY")+`,"testnet":`+signed("14601", otherMarket, "SONIC_KEY")+`}}`))
	require.NoError(t, err, "one key on a testnet and a mainnet is the user's choice")
}

// A network name is a label in words of lowercase letters and digits joined by single hyphens.
func TestSonicNetworkNamesAreHyphenatedWords(t *testing.T) {
	block := func(name string) string {
		return sonicFile(mainnetSonicEntry, `{"network":"`+name+`","networks":{"`+name+`":`+mainnetSonicEntry+`}}`)
	}
	for _, name := range []string{"-", "--x", "a-", "a--b", "-a"} {
		_, err := loadSonicFile(t, block(name))
		require.ErrorContains(t, err, `sonic.networks name "`+name+`" must be lowercase letters and digits, in words joined by single hyphens`, name)
	}
	for _, name := range []string{"0", "testnet-2", "mainnet"} {
		_, err := loadSonicFile(t, block(name))
		require.NoError(t, err, name)
	}
}

func TestNetworkFlagRefusesANameNoBlockConfigures(t *testing.T) {
	_, err := loadSonicFile(t, sonicFile(namedSonicBlock, mainnetSonicEntry), "devnet")
	require.ErrorContains(t, err, `--network "devnet" is not an entry of execution.decentralized.sonic.networks (configured: mainnet, testnet)`)
	_, err = loadSonicFile(t, sonicFile(namedSonicBlock, mainnetSonicEntry), "")
	require.ErrorContains(t, err, "--network needs the name of a sonic.networks entry")
	onlyMainnet := `{"network":"mainnet","networks":{"mainnet":` + mainnetSonicEntry + `}}`
	_, err = loadSonicFile(t, sonicFile(namedSonicBlock, onlyMainnet), "testnet")
	require.ErrorContains(t, err, `--network "testnet" is not an entry of miner.sonic.networks (configured: mainnet)`,
		"one invocation is on one network: every named block of the file must answer the flag")
}

// The project's and the miner's blocks of one file, as this invocation resolves them, cannot sign with one key for two
// marketplaces of one chain: the journal holds one marketplace's jobs per chain and key.
func TestOneKeyOnTwoMarketplacesOfOneChainAcrossBlocksIsRefused(t *testing.T) {
	const message = "execution.decentralized.sonic and miner.sonic name the same chainId and signerEnv with different marketplaces; a key signs for one marketplace per chain"
	other := `{"chainId":146,"rpcEnv":"SONIC_RPC","signerEnv":"SONIC_KEY","marketplace":"0x00000000000000000000000000000000000000cc"}`
	_, err := loadSonicFile(t, sonicFile(mainnetSonicEntry, other))
	require.ErrorContains(t, err, message)

	sameMarketplace := `{"chainId":146,"rpcEnv":"SONIC_RPC","signerEnv":"SONIC_KEY","marketplace":"0x00000000000000000000000000000000000000AA"}`
	_, err = loadSonicFile(t, sonicFile(mainnetSonicEntry, sameMarketplace))
	require.NoError(t, err, "one marketplace in both blocks")
	otherKey := `{"chainId":146,"rpcEnv":"SONIC_RPC","signerEnv":"MINER_KEY","marketplace":"0x00000000000000000000000000000000000000cc"}`
	_, err = loadSonicFile(t, sonicFile(mainnetSonicEntry, otherKey))
	require.NoError(t, err, "two keys")

	minerSigner := `{"spaces":{"libs":{"path":"packages"}},"execution":{"decentralized":{"sonic":` + mainnetSonicEntry +
		`}},"miner":{"signerEnv":"SONIC_KEY","sonic":` + otherKey + `}}`
	_, err = loadSonicFile(t, minerSigner)
	require.ErrorContains(t, err, message, "miner.signerEnv is the key the miner signs with")

	testnetMiner := `{"chainId":14601,"rpcEnv":"SONIC_TESTNET_RPC","signerEnv":"SONIC_TESTNET_KEY","marketplace":"0x00000000000000000000000000000000000000cc"}`
	_, err = loadSonicFile(t, sonicFile(namedSonicBlock, testnetMiner))
	require.NoError(t, err, "the project's default network is the mainnet")
	_, err = loadSonicFile(t, sonicFile(namedSonicBlock, testnetMiner), "testnet")
	require.ErrorContains(t, err, message, "--network selects the project's testnet entry")
}
