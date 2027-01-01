// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package integration

import (
	"crypto/sha256"
	"encoding/json"
	"math/big"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	minedGroupName           = "checks"
	minedGroupFirst          = "first-check"
	minedGroupSecond         = "second-check"
	minedFirstCommand        = "echo ad2-first-member"
	minedSecondCommand       = "echo ad2-second-member"
	minedFailingFirstCommand = minedFirstCommand + "; exit 17"
	minedUnreachableCommand  = "echo ad2-unreachable-command"
	minedGroupGasCap         = "0.000000000002 S"
	minedGroupGasRefusal     = "Sonic requires a positive gas spending limit sufficient for this transaction"
	minedGroupRewardRefusal  = "Sonic funding exceeds the authorized run budget"
	minedGroupSharedArtifact = "coverage/member.out"
	minedGroupOriginalBytes  = "before the mined sweep"
	minedUnsupportedSonic    = "Sonic marketplace execution requires the standard Go build of dispat"
)

type minedGroupCase struct {
	name, budget, gasCap, refusal string
	shards                        int
	failsFirst, artifactConflict  bool
}

type minedGroupJob struct {
	Status       int
	CreatedBlock uint64
	Spec         struct {
		Run, Task [32]byte
		Partition uint32
		Reward    *big.Int
		Bonded    bool
	}
}

func TestMinedScriptGroupSettlesMembersIndependently(t *testing.T) {
	if harness.IsTinyGo() {
		bin, _ := harness.Build(t)
		n := newMinedGroupNetwork(t, minedGroupCase{}, bin)
		code, output := n.run(n.project, "run", minedGroupName, "--since", "all", "--package", "api")
		require.NotZero(t, code, output)
		require.Contains(t, output, minedUnsupportedSonic)
		require.Empty(t, readMinedGroupJobs(t, n))
		return
	}
	for _, fixture := range []minedGroupCase{
		{name: "two paid members"},
		{name: "failure leaves the later member payable", failsFirst: true},
		{name: "both members share the reward cap", budget: pinnedReward, refusal: minedGroupRewardRefusal},
		{name: "both members share the gas cap", gasCap: minedGroupGasCap, refusal: minedGroupGasRefusal},
		{name: "selected group shards each member", shards: 2},
		{name: "paid conflicting artifacts stay isolated", artifactConflict: true},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			n := newMinedGroupNetwork(t, fixture, "")
			miner := n.addPinned("alpha")
			if fixture.gasCap != "" {
				// The client alone settles the control, so its Open, Confirm and Accept all count.
				n.chain.Call(nil, "fake_failFrom", "market.accept", miner.wallet)
			}
			n.serve(miner)
			code, output := n.run(n.project, "run", minedGroupName, "--since", "all", "--package", "api")
			if fixture.failsFirst {
				require.Equal(t, 1, code, "%s\n%s", output, n.logs(miner))
				require.Contains(t, output, "miner reported command failure")
			}
			if fixture.refusal != "" {
				require.Equal(t, 1, code, "%s\n%s", output, n.logs(miner))
				require.Contains(t, output, fixture.refusal)
			}
			if fixture.artifactConflict {
				require.NotZero(t, code, "%s\n%s", output, n.logs(miner))
				require.Contains(t, output, minedGroupSharedArtifact)
				artifact, err := os.ReadFile(n.project.repo.Path(minedGroupSharedArtifact))
				require.NoError(t, err)
				require.Equal(t, minedGroupOriginalBytes, string(artifact))
			}
			if !fixture.failsFirst && fixture.refusal == "" && !fixture.artifactConflict {
				require.Equal(t, 0, code, "%s\n%s", output, n.logs(miner))
			}
			assertMinedGroupJobs(t, n, fixture, miner.wallet)
			calls := readDockerCalls(t, n.project.repo)
			require.Equal(t, max(1, fixture.shards), strings.Count(calls, minedFirstCommand))
			if fixture.refusal != "" {
				require.Equal(t, 1, n.count("market.accept"))
				require.NotContains(t, calls, minedSecondCommand)
				return
			}
			require.Equal(t, max(1, fixture.shards), strings.Count(calls, minedSecondCommand))
			require.NotContains(t, calls, minedUnreachableCommand)
			if !fixture.failsFirst && fixture.shards == 0 && !fixture.artifactConflict {
				// The same member still has its own local rule when selected directly.
				n.ok(n.project, "run", minedGroupSecond, "--since", "all", "--package", "api")
				require.Len(t, readMinedGroupJobs(t, n), 2)
				require.Equal(t, 2, strings.Count(readDockerCalls(t, n.project.repo), minedSecondCommand))
			}
		})
	}
}

func newMinedGroupNetwork(t *testing.T, fixture minedGroupCase, bin string) *pinnedNetwork {
	t.Helper()
	n := newPinnedNetwork(t, pinnedNetworkOptions{matches: 1, maximum: 1,
		budget: fixture.budget, miners: []string{"alpha"}, binary: bin})
	var cfg map[string]any
	require.NoError(t, json.Unmarshal([]byte(n.config), &cfg))
	// Force the failure and budget cases to exercise a sibling that was still queued.
	cfg["concurrency"] = 1
	first := any(minedFirstCommand)
	if fixture.failsFirst {
		first = []string{minedFailingFirstCommand, minedUnreachableCommand}
		patchMinedGroupDocker(t, n, `    *'exit 17'*) exit 17 ;;`)
	}
	cfg["scripts"] = map[string]any{
		minedGroupName:  map[string]any{"group": []string{minedGroupFirst, minedGroupSecond}},
		minedGroupFirst: first, minedGroupSecond: minedSecondCommand,
	}
	groupPolicy := map[string]any{"placement": "miner"}
	if fixture.shards != 0 {
		groupPolicy["shards"] = map[string]int{"count": fixture.shards}
	}
	cfg["mining"] = map[string]any{"scripts": map[string]any{
		minedGroupName: groupPolicy, minedGroupSecond: map[string]string{"placement": "local"},
	}}
	delete(cfg, "runOutputs")
	if fixture.artifactConflict {
		cfg["runArtifacts"] = map[string][]string{minedGroupName: {"coverage"}}
		n.project.repo.WriteFile(minedGroupSharedArtifact, minedGroupOriginalBytes)
		patchMinedGroupDocker(t, n, `    *ad2-first-member*|*ad2-second-member*)
	     command="$*"
	     while [ "$1" != --workdir ]; do shift; done
	     cd "$2"
	     case "$command" in *ad2-first-member*) printf first ;; *) printf second ;; esac > ../../coverage/member.out
	     ;;`)
	}
	if fixture.gasCap != "" {
		execution := cfg["execution"].(map[string]any)
		market := execution["decentralized"].(map[string]any)
		market["rewards"].(map[string]any)["maximumGasPerRun"] = fixture.gasCap
	}
	config, err := json.Marshal(cfg)
	require.NoError(t, err)
	n.project.repo.WriteConfig(string(config))
	n.project.repo.Commit("feat(api): add two script checks")
	n.project.repo.Git("push", n.source, "HEAD:refs/heads/main")
	return n
}

func patchMinedGroupDocker(t *testing.T, n *pinnedNetwork, branch string) {
	t.Helper()
	path := n.project.repo.Path("bin/docker")
	docker, err := os.ReadFile(path)
	require.NoError(t, err)
	const dispatch = `case "$*" in`
	require.Contains(t, string(docker), dispatch)
	require.NoError(t, os.WriteFile(path, []byte(strings.Replace(string(docker), dispatch, dispatch+"\n"+branch, 1)), 0o755))
}

func readMinedGroupJobs(t *testing.T, n *pinnedNetwork) []minedGroupJob {
	t.Helper()
	var ids []string
	n.chain.Call(&ids, "fake_jobs")
	jobs := make([]minedGroupJob, 0, len(ids))
	for _, id := range ids {
		var job minedGroupJob
		n.chain.Call(&job, "fake_job", id)
		jobs = append(jobs, job)
	}
	return jobs
}

func assertMinedGroupJobs(t *testing.T, n *pinnedNetwork, fixture minedGroupCase, wallet string) {
	t.Helper()
	jobs := readMinedGroupJobs(t, n)
	shards := max(1, fixture.shards)
	first := sha256.Sum256([]byte("api:" + minedGroupFirst))
	second := sha256.Sum256([]byte("api:" + minedGroupSecond))
	expected := map[[32]byte]int{first: bondedStatusAccepted, second: bondedStatusAccepted}
	paidMembers := int64(2)
	if fixture.failsFirst {
		expected[first] = bondedStatusCancelled
		require.Equal(t, 1, n.count("market.excuseFailure"))
		require.Equal(t, sonicWei(2), n.funds(n.project.wallet).EscrowCredits)
		paidMembers--
	}
	if fixture.refusal != "" {
		delete(expected, second)
		paidMembers--
	}
	require.Len(t, jobs, len(expected)*shards)
	partitions := map[[32]byte][]uint32{}
	blocks := map[[32]byte]uint64{}
	for _, job := range jobs {
		status, ok := expected[job.Spec.Task]
		require.True(t, ok, "job used the member's task identity")
		require.Equal(t, status, job.Status)
		require.False(t, job.Spec.Bonded)
		require.Equal(t, jobs[0].Spec.Run, job.Spec.Run, "every member spends in the same run")
		require.NotNil(t, job.Spec.Reward)
		require.Equal(t, sonicMilli(2000/int64(shards)), "0x"+job.Spec.Reward.Text(16))
		partitions[job.Spec.Task] = append(partitions[job.Spec.Task], job.Spec.Partition)
		blocks[job.Spec.Task] = job.CreatedBlock
	}
	for member := range expected {
		indices := make([]uint32, shards)
		for i := range indices {
			indices[i] = uint32(i)
		}
		require.ElementsMatch(t, indices, partitions[member])
	}
	if fixture.failsFirst {
		require.Less(t, blocks[first], blocks[second], "the failing job opened before its sibling")
	}
	require.Equal(t, sonicMilli(1300*paidMembers), n.funds(wallet).EscrowCredits)
	require.Equal(t, sonicMilli(700*paidMembers), n.funds(pinnedTreasury).EscrowCredits)
}

func TestMinedScriptGroupRefusesUnpublishedPublicMembers(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{})
	var cfg map[string]any
	published, err := os.ReadFile(n.project.repo.Path("dispat.json"))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(published, &cfg))
	cfg["concurrency"] = 1
	cfg["scripts"] = map[string]any{
		minedGroupName:   map[string]any{"group": []string{minedGroupFirst, minedGroupSecond}},
		minedGroupFirst:  minedFirstCommand,
		minedGroupSecond: minedSecondCommand,
	}
	cfg["mining"] = map[string]any{"scripts": map[string]any{minedGroupName: map[string]string{"placement": "miner"}}}
	cfg["runOutputs"] = map[string][]string{minedGroupName: {"coverage"}}
	override, err := json.Marshal(cfg)
	require.NoError(t, err)
	const overridePath = "alternate.json"
	n.project.repo.WriteFile(overridePath, string(override))
	code, output := n.run(n.project, "run", minedGroupName, "--config", overridePath, "--since", "all", "--package", "api")
	require.Equal(t, 1, code, output)
	const refusal = "cannot prove public source ownership of miner command or image"
	require.Equal(t, 2, strings.Count(output, refusal), output)
	require.Empty(t, n.jobIDs())
	require.NotContains(t, output, minedFirstCommand)
	require.NotContains(t, output, minedSecondCommand)
}
