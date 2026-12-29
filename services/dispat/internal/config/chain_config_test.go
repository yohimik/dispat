// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/pflag"
	"github.com/stretchr/testify/require"
)

func neutralSonicSelector(legacy string) string {
	return strings.Replace(legacy, "{", `{"backend":"sonic",`, 1)
}

func neutralSonicFile(project, miner string) string {
	return `{"spaces":{"libs":{"path":"packages"}},"execution":{"decentralized":{"chain":` +
		project + `}},"miner":{"chain":` + miner + `}}`
}

func TestNeutralChainSelectorsMatchSonic(t *testing.T) {
	for _, tc := range []struct {
		name, block string
		flags       []string
	}{
		{"flat with flag left to caller", mainnetSonicEntry, []string{"testnet"}},
		{"named default", namedSonicBlock, nil},
		{"named override", namedSonicBlock, []string{"testnet"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old, err := loadSonicFile(t, sonicFile(tc.block, tc.block), tc.flags...)
			require.NoError(t, err)
			selector := neutralSonicSelector(tc.block)
			newConfig, err := loadSonicFile(t, neutralSonicFile(selector, selector), tc.flags...)
			require.NoError(t, err)
			require.Equal(t, old.Execution.Decentralized.Sonic, newConfig.Execution.Decentralized.Sonic)
			require.Equal(t, old.Miner.Sonic, newConfig.Miner.Sonic)
			require.Equal(t, old.SonicNetworks, newConfig.SonicNetworks)
			old.SourceFiles, newConfig.SourceFiles = nil, nil
			oldData, err := json.Marshal(old)
			require.NoError(t, err)
			newData, err := json.Marshal(newConfig)
			require.NoError(t, err)
			require.Equal(t, oldData, newData)
		})
	}
}

func TestNeutralChainSelectorsRefuseConflicts(t *testing.T) {
	for _, tc := range []struct {
		name, raw, message string
		flags              []string
	}{
		{"project mixed at role", `{"execution":{"decentralized":{"chain":` + neutralSonicSelector(mainnetSonicEntry) + `,"sonic":` + mainnetSonicEntry + `}}}`, "execution.decentralized cannot combine sonic and chain", nil},
		{"miner mixed at role", `{"miner":{"Sonic":` + mainnetSonicEntry + `,"Chain":` + neutralSonicSelector(mainnetSonicEntry) + `}}`, "miner cannot combine sonic and chain", nil},
		{"no backend", neutralSonicFile(mainnetSonicEntry, neutralSonicSelector(mainnetSonicEntry)), "chain.backend is required", nil},
		{"unsupported backend", neutralSonicFile(strings.Replace(neutralSonicSelector(mainnetSonicEntry), `"sonic"`, `"future"`, 1), neutralSonicSelector(mainnetSonicEntry)), `chain.backend "future" is unsupported`, nil},
		{"unknown key", neutralSonicFile(strings.Replace(neutralSonicSelector(mainnetSonicEntry), `"chainId"`, `"chainTypo"`, 1), neutralSonicSelector(mainnetSonicEntry)), "unknown key", nil},
		{"explicit backend required even with named entries", neutralSonicFile(neutralSonicSelector(mainnetSonicEntry), namedSonicBlock), "miner.chain.backend is required", nil},
		{"unknown override", neutralSonicFile(neutralSonicSelector(namedSonicBlock), neutralSonicSelector(namedSonicBlock)), `--network "other" is not an entry`, []string{"other"}},
		{"flat keys beside networks", neutralSonicFile(neutralSonicSelector(strings.Replace(namedSonicBlock, "{", `{"chainId":146,`, 1)), neutralSonicSelector(mainnetSonicEntry)), "cannot be combined with networks", nil},
		{"shared signer on different markets across spellings", strings.Replace(sonicFile(mainnetSonicEntry, strings.Replace(mainnetSonicEntry, "00aa", "00bb", 1)), `"miner":{"sonic":{`, `"miner":{"chain":{"backend":"sonic",`, 1), "different marketplaces", nil},
		{"miner flat signer beside named", strings.Replace(neutralSonicFile(neutralSonicSelector(namedSonicBlock), neutralSonicSelector(namedSonicBlock)), `"miner":{`, `"miner":{"signerEnv":"MINER_KEY",`, 1), "signerEnv cannot be combined with sonic.networks", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := tc.raw
			if !strings.Contains(raw, `"spaces"`) {
				raw = strings.Replace(raw, "{", `{"spaces":{"libs":{"path":"packages"}},`, 1)
			}
			_, err := loadSonicFile(t, raw, tc.flags...)
			require.ErrorContains(t, err, tc.message)
		})
	}
}

func TestNeutralChainAliasesUseTheSameTreeForYAMLAndTOML(t *testing.T) {
	for _, tc := range []struct{ extension, body, mixed string }{
		{"yaml", `spaces:
  libs:
    path: packages
miner:
  signerEnv: MINER_KEY
  chain:
    backend: sonic
    chainId: 14601
    rpcEnv: SONIC_RPC
    signerEnv: LEGACY_CHAIN_KEY
    marketplace: "0x00000000000000000000000000000000000000aa"
`, `  sonic:
    chainId: 14601
    rpcEnv: SONIC_RPC
    marketplace: "0x00000000000000000000000000000000000000aa"
`},
		{"toml", `[spaces.libs]
path = "packages"
[miner]
signerEnv = "MINER_KEY"
[miner.chain]
backend = "sonic"
chainId = 14601
rpcEnv = "SONIC_RPC"
signerEnv = "LEGACY_CHAIN_KEY"
marketplace = "0x00000000000000000000000000000000000000aa"
`, `[miner.sonic]
chainId = 14601
rpcEnv = "SONIC_RPC"
marketplace = "0x00000000000000000000000000000000000000aa"
`},
	} {
		t.Run(tc.extension, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.Mkdir(filepath.Join(dir, "packages"), 0700))
			path := filepath.Join(dir, "dispat."+tc.extension)
			require.NoError(t, os.WriteFile(path, []byte(tc.body), 0600))
			cfg, err := Load(path, pflag.NewFlagSet("test", pflag.ContinueOnError))
			require.NoError(t, err)
			require.Equal(t, uint64(14601), cfg.Miner.Sonic.ChainID)
			require.Equal(t, "MINER_KEY", cfg.Miner.SignerEnv)
			require.Equal(t, "LEGACY_CHAIN_KEY", cfg.Miner.Sonic.SignerEnv)
			require.NoError(t, os.WriteFile(path, []byte(tc.body+tc.mixed), 0600))
			_, err = Load(path, nil)
			require.ErrorContains(t, err, "miner cannot combine sonic and chain")
		})
	}
}

func TestNeutralChainEmptyObjectsKeepTheLoaderMeaning(t *testing.T) {
	empty := `{"spaces":{"libs":{"path":"packages"}},"miner":{"chain":{},"sonic":{}}}`
	cfg, err := loadSonicFile(t, empty)
	require.NoError(t, err)
	require.Nil(t, cfg.Miner)
	chain := `{"spaces":{"libs":{"path":"packages"}},"miner":{"chain":` + neutralSonicSelector(mainnetSonicEntry) + `,"sonic":{}}}`
	cfg, err = loadSonicFile(t, chain)
	require.NoError(t, err)
	require.NotNil(t, cfg.Miner.Sonic, "an empty object was pruned before decoding")
}
