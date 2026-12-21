// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	// networkTestnetChainID is the second fake chain's id, as a testnet beside the fake mainnet.
	networkTestnetChainID = 14601
	networkTestnetName    = "testnet"
	networkTestnetRPCEnv  = "SONIC_TESTNET_RPC"
	// heldJournalMarketplace is another marketplace on the fake mainnet whose job the journal still holds.
	heldJournalMarketplace = "0x000000000000000000000000000000000000a0a0"
	heldJournalJob         = "0x0000000000000000000000000000000000000000000000000000000000000077"
)

// walletPattern finds the signer a Sonic account line names, in the spelling the journal's file names use.
var walletPattern = regexp.MustCompile(`"wallet":"(0x[0-9a-fA-F]{40})"`)

// namedSonicBlock is a sonic block whose default network is the fake mainnet and whose testnet is the second fake
// chain, each signed by its own key.
func namedSonicBlock(mainnetSigner, testnetSigner string) string {
	return fmt.Sprintf(`{"network":"mainnet","networks":{"mainnet":%s,"%s":{"chainId":%d,"rpcEnv":"%s","signerEnv":"%s","marketplace":"%s"}}}`,
		pinnedSonicBlock(mainnetSigner), networkTestnetName, networkTestnetChainID, networkTestnetRPCEnv, testnetSigner, bondedMarketAddress)
}

// joinTestnet funds a new testnet wallet for the node and gives it the testnet's endpoint and key.
func joinTestnet(t *testing.T, testnet *harness.FakeSonic, node *bondedNode, signerEnv string) string {
	t.Helper()
	key := bondedKey(t)
	var wallet string
	testnet.Call(&wallet, "fake_wallet", key, sonicWei(1000))
	node.env = append(node.env, networkTestnetRPCEnv+"="+testnet.URL, signerEnv+"="+key)
	return wallet
}

// The owner's walk-through: a project and its miners that are configured for mainnet run one job on testnet with
// --network, and the mainnet chain sees no transaction at all.
func TestNetworkFlagRunsAPinnedJobOnTheSelectedNetworkAlone(t *testing.T) {
	n := newPinnedNetwork(t, pinnedNetworkOptions{miners: []string{"alpha", "beta"}, sonic: namedSonicBlock("PROJECT_SIGNER", "PROJECT_TESTNET_SIGNER")})
	mainnet := n.chain
	testnet := harness.StartFakeSonicOnChain(t, networkTestnetChainID)
	n.minerSonic = namedSonicBlock("MINER_SIGNER", "MINER_TESTNET_SIGNER")
	first, second := n.addPinned("alpha"), n.addPinned("beta")
	client := joinTestnet(t, testnet, n.project, "PROJECT_TESTNET_SIGNER")
	wallets := []string{joinTestnet(t, testnet, first, "MINER_TESTNET_SIGNER"), joinTestnet(t, testnet, second, "MINER_TESTNET_SIGNER")}
	applied := mainnet.Methods()

	for _, miner := range []*bondedNode{first, second} {
		n.start(miner, "miner", "--network", networkTestnetName)
	}
	code, output := n.run(n.project, "run", "report", "--since", "all", "--package", "api", "--network", networkTestnetName)
	require.Equal(t, 0, code, "%s\n%s", output, n.logs(first, second))
	require.Contains(t, output, fmt.Sprintf(`"network":"%s","chainId":%d`, networkTestnetName, networkTestnetChainID))
	require.Contains(t, output, "--network overrides the configured sonic.network")
	require.Contains(t, n.output(first), fmt.Sprintf(`"block":"miner.sonic","network":"%s","chainId":%d`, networkTestnetName, networkTestnetChainID))

	require.Equal(t, applied, mainnet.Methods(), "the configured mainnet saw no transaction")
	var mainnetJobs []string
	mainnet.Call(&mainnetJobs, "fake_jobs")
	require.Empty(t, mainnetJobs)

	n.chain = testnet
	job := n.job()
	require.NotEmpty(t, job, "the job was opened on the testnet")
	require.Equal(t, bondedStatusAccepted, n.status(job))
	require.ElementsMatch(t, []string{sonicMilli(715), sonicMilli(585)}, []string{n.funds(wallets[0]).EscrowCredits, n.funds(wallets[1]).EscrowCredits},
		"the testnet keys, not the mainnet ones, were paid")
	require.Equal(t, 2, n.reputation(client).ClientScore, "the testnet key opened and paid the job")
}

// nodeHome is the folder a node's dispat keeps its user configuration in.
func nodeHome(t *testing.T, node *bondedNode) string {
	t.Helper()
	for _, variable := range node.env {
		if home, ok := strings.CutPrefix(variable, "XDG_CONFIG_HOME="); ok {
			return home
		}
	}
	t.Fatal("the node has no XDG_CONFIG_HOME")
	return ""
}

// A miner whose signer's journal on the chain still holds a job of another marketplace, as a command of that
// marketplace leaves it, stops at its start with the refusal, exits non-zero and signs nothing, instead of serving and failing each job at its first record.
func TestMinerStartIsRefusedByAJournalAnotherMarketplaceOnTheChainHolds(t *testing.T) {
	n := newPinnedNetwork(t, pinnedNetworkOptions{miners: []string{"alpha"}})
	miner := n.addPinned("alpha")
	signer := walletPattern.FindStringSubmatch(n.ok(miner, "miner", "reputation"))
	require.Len(t, signer, 2, "the miner's signer, as the journal spells it")
	journal := filepath.Join(nodeHome(t, miner), "dispat", "sonic")
	require.NoError(t, os.MkdirAll(journal, 0o700))
	signerPrefix := filepath.Join(journal, fmt.Sprintf("%d-%s", bondedChainID, signer[1]))
	require.NoError(t, os.WriteFile(signerPrefix+".marketplace", []byte(`"`+heldJournalMarketplace+`"`), 0o600))
	record := signerPrefix + "-" + heldJournalJob + ".reveal"
	require.NoError(t, os.WriteFile(record, []byte(`{}`), 0o600))
	applied := n.chain.Methods()

	code, output := n.run(miner, "miner")
	require.NotEqual(t, 0, code, output)
	message := "the Sonic journal " + journal + " holds 1 job records (" + filepath.Base(record) + ") and 0 unfinished jury cases of marketplace "
	require.Equal(t, 1, strings.Count(output, message), output)
	require.Contains(t, strings.ToLower(output), "of marketplace "+heldJournalMarketplace)
	require.Contains(t, strings.ToLower(output), "and this command uses marketplace "+bondedMarketAddress+": let them finish or time out with that marketplace, or sign with another key")
	require.NotContains(t, output, "miner started")
	require.Equal(t, applied, n.chain.Methods(), "nothing was signed")
}
