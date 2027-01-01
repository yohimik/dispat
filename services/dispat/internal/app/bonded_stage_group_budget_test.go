// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
)

func TestBondedReleasePlanRefusesLaterGroupDespiteItsReserveBudget(t *testing.T) {
	root := t.TempDir()
	witness := filepath.Join(t.TempDir(), "before-all-ran")
	pkg := filepath.Join(root, "packages", "core")
	require.NoError(t, os.MkdirAll(pkg, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(pkg, "package.json"),
		[]byte(`{"name":"core","version":"1.0.0"}`), 0o600))
	// The early ordinary build fits in 10 S, including its 1.6 S reserve.
	// The grouped test's 7 S gross is valid configuration, but its reserve
	// would take the total to 12.6 S. The plan must still identify its placement.
	const configSource = `{
  "unsafeDisableLock": true,
  "scripts": {"build":"true", "one":"true", "two":"true",
              "checks":{"group":["one","two"]}, "witness":%q},
  "run": {"beforeAll":"witness"},
  "execution": {"decentralized": {
    "enabled":true, "releases":true, "openMarket":true, "visibility":"public",
    "verification":{"requiredMatches":2,"maximumMiners":2},
    "rewards":{"perTask":"2 S","maximumPerRun":"10 S","maximumGasPerRun":"1 S"},
    "sonic":{"chainId":146,"rpcEnv":"MISSING_BONDED_BUDGET_RPC",
             "signerEnv":"MISSING_BONDED_BUDGET_SIGNER","marketplace":"0x0000000000000000000000000000000000000001"}
  }},
  "spaces":{"libs":{"path":"packages","mining":{"placement":"miner","stages":{"test":{"reward":"7 S"}}},
    "flow":{"build":"build","test":"checks"}}}
}`
	t.Setenv("MISSING_BONDED_BUDGET_RPC", "")
	t.Setenv("MISSING_BONDED_BUDGET_SIGNER", "")
	cfgPath := filepath.Join(root, "dispat.json")
	require.NoError(t, os.WriteFile(cfgPath, []byte(fmt.Sprintf(configSource, fmt.Sprintf("touch %q", witness))), 0o600))
	fixtureGit(t, root, "init", "-q")
	fixtureGit(t, root, "config", "user.name", "Test")
	fixtureGit(t, root, "config", "user.email", "test@example.com")
	fixtureGit(t, root, "add", "-A")
	fixtureGit(t, root, "commit", "-qm", "fix(core): release fixture")
	cfg, err := config.Load(cfgPath, nil)
	require.NoError(t, err)
	a := newTestApp(root, cfg, zerolog.Nop())
	results, err := a.Release(t.Context(), ReleaseOptions{})
	assert.NoFileExists(t, witness, "the group refusal precedes the run-level hook")
	require.Nil(t, results, "planning refused before any stage was dispatched")
	require.EqualError(t, err, `a script group cannot be placed on bonded mining in this version (package "core", stage "test"). Use an ordered array or choose a non-bonded placement`)
}
