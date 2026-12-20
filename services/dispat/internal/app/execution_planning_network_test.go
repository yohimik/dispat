// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/pflag"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
)

// A distributed release reloads its own configuration from the captured files and refuses any difference, so the
// captured load has to select the network --network selected.
func TestPinnedPlanningReloadSelectsTheSameSonicNetwork(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "packages"), 0o755))
	path := filepath.Join(root, "dispat.json")
	entry := func(chain, marketplace string) string {
		return `{"chainId":` + chain + `,"rpcEnv":"RPC_` + chain + `","marketplace":"` + marketplace + `"}`
	}
	raw := `{"spaces":{"libs":{"path":"packages"}},"execution":{"decentralized":{"sonic":{"network":"mainnet","networks":{` +
		`"mainnet":` + entry("146", "0x00000000000000000000000000000000000000aa") + `,` +
		`"testnet":` + entry("14601", "0x00000000000000000000000000000000000000bb") + `}}}}}`
	require.NoError(t, os.WriteFile(path, []byte(raw), 0o644))
	flags := pflag.NewFlagSet("dispat", pflag.ContinueOnError)
	flags.String(config.NetworkFlag, "", "")
	require.NoError(t, flags.Set(config.NetworkFlag, "testnet"))
	original, err := config.LoadControl(path, flags, false)
	require.NoError(t, err)

	captured, err := (PlanningConfigInvocation{Network: "testnet", NetworkSet: true}).flagSet()
	require.NoError(t, err)
	reloaded, err := config.LoadControl(path, captured, false)
	require.NoError(t, err)
	require.NoError(t, comparePinnedConfig(original, reloaded))

	withoutNetwork, err := (PlanningConfigInvocation{}).flagSet()
	require.NoError(t, err)
	configured, err := config.LoadControl(path, withoutNetwork, false)
	require.NoError(t, err)
	require.Error(t, comparePinnedConfig(original, configured))
}
