//go:build !tinygo

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	cliMainnetSonicEntry = `{"chainId":146,"rpcEnv":"NETWORK_TEST_MAINNET_RPC","signerEnv":"NETWORK_TEST_MAINNET_KEY","marketplace":"0x00000000000000000000000000000000000000aa"}`
	cliTestnetSonicEntry = `{"chainId":14601,"rpcEnv":"NETWORK_TEST_TESTNET_RPC","signerEnv":"NETWORK_TEST_TESTNET_KEY","marketplace":"0x00000000000000000000000000000000000000bb"}`
	cliNamedSonicBlock   = `{"network":"mainnet","networks":{"mainnet":` + cliMainnetSonicEntry + `,"testnet":` + cliTestnetSonicEntry + `}}`
)

// networkRoot writes a configuration with the given execution and miner objects and returns its folder.
func networkRoot(t *testing.T, execution, miner string) string {
	t.Helper()
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "packages"), 0o755))
	raw := `{"logFormat":"json","spaces":{"libs":{"path":"packages"}}`
	if execution != "" {
		raw += `,"execution":` + execution
	}
	if miner != "" {
		raw += `,"miner":` + miner
	}
	require.NoError(t, os.WriteFile(filepath.Join(root, "dispat.json"), []byte(raw+"}"), 0o644))
	return root
}

func runNetworkCommand(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Run(args, &stdout, &stderr)
	return code, stdout.String() + stderr.String()
}

func TestNetworkFlagIsRefusedWhereNoNamedNetworkAnswersIt(t *testing.T) {
	flatProject := `{"decentralized":{"sonic":` + cliMainnetSonicEntry + `}}`
	namedMiner := `{"sonic":` + cliNamedSonicBlock + `}`
	for name, tc := range map[string]struct {
		args          []string
		root, network string
		message       string
	}{
		"miner command, flat miner block": {args: []string{"miner", "jobs"}, root: networkRoot(t, "", `{"sonic":`+cliMainnetSonicEntry+`}`),
			message: `--network \"testnet\": no named networks are configured in miner.sonic`},
		"marketplace command, named miner block only": {args: []string{"marketplace", "jobs"}, root: networkRoot(t, "", namedMiner),
			message: `--network \"testnet\": no named networks are configured in execution.decentralized.sonic`},
		"marketplace command, flat project block": {args: []string{"marketplace", "duty"}, root: networkRoot(t, flatProject, namedMiner),
			message: `--network \"testnet\": no named networks are configured in execution.decentralized.sonic`},
		"marketplace estimate without a configuration": {args: []string{"marketplace", "estimate", "10 S"}, root: t.TempDir(),
			message: `--network \"testnet\": no named networks are configured in execution.decentralized.sonic`},
		"release of a project with a flat block": {args: []string{"release"}, root: networkRoot(t, flatProject, ""),
			message: `--network \"testnet\": no named networks are configured in execution.decentralized.sonic`},
		"run of a project without the marketplace": {args: []string{"run", "lint"}, root: networkRoot(t, "", ""),
			message: `--network \"testnet\": no named networks are configured in execution.decentralized.sonic`},
		"an unknown name lists the configured ones": {args: []string{"miner", "jobs"}, root: networkRoot(t, "", namedMiner), network: "devnet",
			message: `--network \"devnet\" is not an entry of miner.sonic.networks (configured: mainnet, testnet)`},
	} {
		t.Run(name, func(t *testing.T) {
			network := tc.network
			if network == "" {
				network = "testnet"
			}
			code, out := runNetworkCommand(t, append(tc.args, "--root", tc.root, "--network", network)...)
			require.Equal(t, 1, code, out)
			assert.Contains(t, out, tc.message)
		})
	}
}

func TestNetworkFlagBelongsToTheCommandsThatReadSonic(t *testing.T) {
	code, out := runNetworkCommand(t, "status", "--root", networkRoot(t, "", ""), "--network", "testnet")
	require.Equal(t, 2, code, out)
	assert.Contains(t, out, "--network is not a status flag")
	for _, cmd := range []string{cmdMiner, cmdMarketplace, cmdRelease, cmdRun} {
		assert.Contains(t, flagOwners("network"), cmd)
	}
}

// The selected entry's environment variables are the only ones read, and the log names the network without the
// endpoint the variable holds.
func TestNetworkFlagSelectsTheEntryAndItsCredentials(t *testing.T) {
	t.Setenv("NETWORK_TEST_MAINNET_RPC", "https://127.0.0.1:1")
	t.Setenv("NETWORK_TEST_TESTNET_RPC", "http://rpc.example/secret-token")
	t.Setenv("NETWORK_TEST_TESTNET_KEY", "")
	root := networkRoot(t, "", `{"sonic":`+cliNamedSonicBlock+`}`)
	code, out := runNetworkCommand(t, "miner", "jobs", "--root", root, "--network", "testnet")
	require.Equal(t, 1, code, out)
	assert.Contains(t, out, `"level":"warn","network":"testnet","configured":"mainnet"`)
	assert.Contains(t, out, `"message":"--network overrides the configured sonic.network"`)
	assert.Contains(t, out, `"level":"info","block":"miner.sonic","network":"testnet","chainId":14601,"marketplace":"0x00000000000000000000000000000000000000bb"`)
	assert.Contains(t, out, `"message":"Sonic network"`)
	assert.Contains(t, out, "Sonic RPC", "the testnet endpoint, not the mainnet one, was read and refused")
	assert.NotContains(t, out, "secret-token")
	assert.NotContains(t, out, "127.0.0.1")

	code, out = runNetworkCommand(t, "miner", "jobs", "--root", root)
	require.Equal(t, 1, code, out)
	assert.Contains(t, out, `"network":"mainnet","chainId":146`)
	assert.NotContains(t, out, "overrides the configured")
}

// A release opens marketplace jobs only with releases enabled and a run only with tasks enabled: the network is named
// for the command that opens jobs on it, and --network on a command that opens none warns, without changing how the
// command ends.
func TestNetworkFlagOnACommandThatOpensNoMarketplaceJobWarns(t *testing.T) {
	project := func(market string) string {
		return `{"decentralized":{` + market + `"rewards":{"maximumGasPerRun":"1 S"},"verification":{"mode":"quorum","requiredMatches":2,"maximumMiners":2},"sonic":` + cliNamedSonicBlock + `}}`
	}
	opensNone := `"--network \"testnet\" selects a Sonic network, but this command opens no marketplace job"`
	opens := `"block":"execution.decentralized.sonic","network":"testnet","chainId":14601`
	for name, tc := range map[string]struct {
		args      []string
		execution string
		isOpening bool
	}{
		"run of a project whose marketplace takes releases only":  {args: []string{"run", "lint"}, execution: project(`"enabled":true,"releases":true,`)},
		"release of a project whose marketplace takes tasks only": {args: []string{"release"}, execution: project(`"enabled":true,"tasks":true,`)},
		"run of a project whose marketplace is disabled":          {args: []string{"run", "lint"}, execution: project(`"tasks":true,`)},
		"run of a project whose marketplace takes tasks":          {args: []string{"run", "lint"}, execution: project(`"enabled":true,"tasks":true,`), isOpening: true},
		"release of a project whose marketplace takes releases":   {args: []string{"release"}, execution: project(`"enabled":true,"releases":true,`), isOpening: true},
	} {
		t.Run(name, func(t *testing.T) {
			root := networkRoot(t, tc.execution, "")
			withoutFlag, without := runNetworkCommand(t, append(tc.args, "--root", root)...)
			code, out := runNetworkCommand(t, append(tc.args, "--root", root, "--network", "testnet")...)
			require.Equal(t, withoutFlag, code, "the warning changes no exit status: %s\n%s", without, out)
			if tc.isOpening {
				assert.Contains(t, out, opens)
				assert.NotContains(t, out, "opens no marketplace job")
				return
			}
			assert.Equal(t, 1, strings.Count(out, opensNone), out)
			assert.Contains(t, out, `"level":"warn"`)
			assert.NotContains(t, out, `"message":"Sonic network"`)
		})
	}
}
