// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	bondedMarketAddress = "0x00000000000000000000000000000000000a0001"
	bondedChainID       = 146
	// Job statuses and case phases of the fake chain, as the contracts number them.
	bondedStatusAccepted      = 2
	bondedStatusCancelled     = 3
	bondedStatusChallengeable = 5
	bondedStatusDisputed      = 6
	bondedPhaseClaiming       = 2
	bondedPhaseFinal          = 5
	bondedClaimSeconds        = 3601
	// A 60 s job's commit window: its timeout and DispatMarketplace's one-hour jury margin.
	bondedCommitSeconds = 3660 + 1
	bondedRevealSeconds = 3601
	bondedAppealSeconds = 86401
	bondedRefusedText   = "openMarket is not enabled in this release"
)

// bondedRig is a project and miner configuration signing against one fake Sonic node.
type bondedRig struct {
	t                      *testing.T
	repo                   *harness.Repo
	chain                  *harness.FakeSonic
	env                    []string
	project, miner, config string
	projectKey, minerKey   string
}

func sonicWei(s int64) string {
	return "0x" + new(big.Int).Mul(big.NewInt(s), big.NewInt(1e18)).Text(16)
}

// sonicTenths is tenths of S in wei.
func sonicTenths(tenths int64) string {
	return "0x" + new(big.Int).Mul(big.NewInt(tenths), big.NewInt(1e17)).Text(16)
}

func bondedKey(t *testing.T) string {
	t.Helper()
	key := make([]byte, 32)
	_, err := rand.Read(key)
	require.NoError(t, err)
	key[0] &= 0x7f
	return "0x" + hex.EncodeToString(key)
}

func newBondedRig(t *testing.T, budget string) *bondedRig {
	t.Helper()
	chain := harness.StartFakeSonic(t)
	rig := &bondedRig{t: t, repo: harness.New(t), chain: chain, projectKey: bondedKey(t), minerKey: bondedKey(t)}
	chain.Call(&rig.project, "fake_wallet", rig.projectKey, sonicWei(1000))
	chain.Call(&rig.miner, "fake_wallet", rig.minerKey, sonicWei(1000))
	home := t.TempDir()
	require.NoError(t, os.Chmod(home, 0o700))
	rig.env = []string{"SONIC_RPC=" + chain.URL, "PROJECT_SIGNER=" + rig.projectKey, "MINER_SIGNER=" + rig.minerKey, "HOME=" + home, "XDG_CONFIG_HOME=" + home}
	rig.writeConfig(budget, false)
	return rig
}

func (rig *bondedRig) writeConfig(budget string, isShallowAllowed bool) {
	sonic := func(signer string) string {
		return fmt.Sprintf(`{"chainId":%d,"rpcEnv":"SONIC_RPC","signerEnv":"%s","marketplace":"%s"}`, bondedChainID, signer, bondedMarketAddress)
	}
	rig.repo.WriteConfig(fmt.Sprintf(`{"logFormat":"json","execution":{"decentralized":{"sonic":%s,"rewards":{"perTask":"1 S","maximumPerRun":"%s","maximumGasPerRun":"1 S"}}},
 "miner":{"name":"alpha","payoutWallet":"0x2222222222222222222222222222222222222222","sonic":%s,"economics":{"maximumGasPerAttempt":"1 S","allowShallowJuryPool":%t}}}`,
		sonic("PROJECT_SIGNER"), budget, sonic("MINER_SIGNER"), isShallowAllowed))
}

// isRefusedByTinyGo reports whether the binary under test is a TinyGo build, after it requires that build's
// refusal of a marketplace command: a TinyGo build has no Sonic client, and the scenario after it does not apply.
func (rig *bondedRig) isRefusedByTinyGo() bool {
	rig.t.Helper()
	if !harness.IsTinyGo() {
		return false
	}
	rig.refused(tinyGoSonicRefusal, "miner", "stake", "status")
	return true
}

// run runs a dispat command and returns its exit code and output.
func (rig *bondedRig) run(args ...string) (int, string) {
	result := rig.repo.CommandEnv(rig.env, args...)
	return result.Code, result.Stdout + result.Stderr
}

func (rig *bondedRig) ok(args ...string) string {
	rig.t.Helper()
	code, output := rig.run(args...)
	require.Equal(rig.t, 0, code, "%v: %s", args, output)
	return output
}

func (rig *bondedRig) refused(text string, args ...string) {
	rig.t.Helper()
	code, output := rig.run(args...)
	require.Equal(rig.t, 1, code, "%v: %s", args, output)
	require.Contains(rig.t, output, text, args)
}

// challengeableJob places a 2 S job of the project, paid to two staked miners a minute ago.
func (rig *bondedRig) challengeableJob(id, paid string) {
	miners := []string{"0x0000000000000000000000000000000000000101", "0x0000000000000000000000000000000000000102"}
	for _, miner := range miners {
		rig.chain.Call(nil, "fake_deposit", miner, sonicWei(100))
	}
	rig.chain.Call(nil, "fake_addJob", map[string]any{"ID": id, "Client": rig.project, "Miners": miners, "Reward": sonicWei(2), "Status": bondedStatusChallengeable, "Result": paid, "DisclosedAgo": 60})
}

type bondedStake struct{ Free, Locked, Unbonding, Credits, Bond, SeatLocked string }

func (rig *bondedRig) stake(wallet string) bondedStake {
	var stake bondedStake
	rig.chain.Call(&stake, "fake_stake", wallet)
	return stake
}

func (rig *bondedRig) jobStatus(id string) int {
	var job struct{ Status int }
	rig.chain.Call(&job, "fake_job", id)
	return job.Status
}

// seatJuror seats the miner's juror wallet on all five seats of a challenged job and opens the vote.
func (rig *bondedRig) seatJuror(job string) {
	rig.chain.Call(nil, "fake_mine", 6)
	rig.ok("miner", "case", "draw", job)
	output := rig.ok("miner", "case", "claim-seat", job)
	require.Contains(rig.t, output, `"seats":5`)
	rig.chain.Call(nil, "fake_rewind", bondedClaimSeconds)
	rig.ok("marketplace", "case", "seat", job)
}

// rule has the juror commit a digest, reveal it after the commit window and rule the round.
func (rig *bondedRig) rule(job, digest string) {
	rig.ok("miner", "case", "vote", job, digest)
	rig.chain.Call(nil, "fake_rewind", bondedCommitSeconds)
	rig.ok("miner", "case", "vote", job)
	rig.chain.Call(nil, "fake_rewind", bondedRevealSeconds)
	rig.ok("marketplace", "case", "rule", job)
}

func TestBondedStakeAndJurorCommandsMoveTheVault(t *testing.T) {
	rig := newBondedRig(t, "50 S")
	if rig.isRefusedByTinyGo() {
		return
	}
	output := rig.ok("miner", "stake", "deposit", "20 S")
	require.Contains(t, output, `"message":"stake deposited"`)
	rig.refused("exceeds the free stake 20 S", "miner", "stake", "request-withdraw", "30 S")
	rig.refused("juror bond must be at least 1.1 S", "miner", "juror", "bond", "1 S")
	rig.ok("miner", "juror", "bond", "11 S")
	output = rig.ok("miner", "juror", "status", "--reward", "10 S")
	require.Contains(t, output, `"tickets":2`)
	require.Contains(t, output, `"seatLock":"5.5 S"`)
	output = rig.ok("miner", "stake", "status")
	require.Contains(t, output, `"free":"9 S"`)
	require.Contains(t, output, `"jurorBond":"11 S"`)
	rig.ok("miner", "stake", "request-withdraw", "9 S")
	rig.refused("stake withdraw has nothing to pay yet: 9 S unbonds at", "miner", "stake", "withdraw")
	rig.refused("usage: dispat miner stake", "miner", "stake", "deposit")
	rig.refused("usage: dispat marketplace stake withdraw", "marketplace", "stake", "deposit", "1 S")
	rig.refused("invalid Sonic command or arguments", "marketplace", "jobs", "--reward", "1 S")
	stake := rig.stake(rig.miner)
	require.Equal(t, sonicWei(9), stake.Unbonding)
	require.Equal(t, []string{"stake.deposit", "stake.setJurorBond", "stake.requestWithdraw"}, rig.chain.Methods(), "no refused command signed anything")
}

func TestBondedChallengeConvictsThroughTheJuryAndRepaysTheBond(t *testing.T) {
	rig := newBondedRig(t, "50 S")
	if rig.isRefusedByTinyGo() {
		return
	}
	rig.chain.Call(nil, "fake_bond", rig.miner, sonicWei(6))
	job, paid := "0x"+strings.Repeat("0c", 32), "0x"+strings.Repeat("ba", 32)
	rig.challengeableJob(job, paid)
	output := rig.ok("marketplace", "case", "status", job)
	require.Contains(t, output, `"status":"challengeable"`)
	rig.refused("is open until", "marketplace", "case", "finalize", job)
	rig.ok("marketplace", "case", "challenge", job)
	rig.refused("is not mined yet", "miner", "case", "draw", job)
	rig.seatJuror(job)
	rig.rule(job, "0x"+strings.Repeat("90", 32))
	rig.refused("waits until", "marketplace", "case", "close", job)
	rig.chain.Call(nil, "fake_rewind", bondedAppealSeconds)
	output = rig.ok("marketplace", "case", "next", job)
	require.Contains(t, output, `"step":"close"`)
	rig.ok("marketplace", "case", "resolve", job)
	require.Equal(t, bondedStatusCancelled, rig.jobStatus(job), "the conviction refunds the client")
	require.Equal(t, "0x0", rig.stake("0x0000000000000000000000000000000000000101").Locked, "the convicted quorum's lock is slashed")
	output = rig.ok("marketplace", "stake", "status")
	require.Contains(t, output, `"credits":"0.5 S"`, "the challenger's bond comes back")
	rig.ok("marketplace", "stake", "withdraw")
	output = rig.ok("miner", "stake", "status")
	require.Contains(t, output, `"credits":"0.5 S"`, "five voting seats earn a fee each")
}

func TestBondedFalseChallengeIsUpheldAndPaysTheQuorum(t *testing.T) {
	rig := newBondedRig(t, "50 S")
	if rig.isRefusedByTinyGo() {
		return
	}
	rig.chain.Call(nil, "fake_bond", rig.miner, sonicWei(6))
	job, paid := "0x"+strings.Repeat("0d", 32), "0x"+strings.Repeat("ba", 32)
	rig.challengeableJob(job, paid)
	rig.ok("marketplace", "case", "challenge", job)
	rig.seatJuror(job)
	rig.rule(job, paid)
	rig.chain.Call(nil, "fake_rewind", bondedAppealSeconds)
	rig.ok("miner", "case", "close", job)
	rig.ok("miner", "case", "resolve", job)
	require.Equal(t, bondedStatusAccepted, rig.jobStatus(job), "the upheld digest is paid")
	miner := rig.stake("0x0000000000000000000000000000000000000101")
	require.Equal(t, "0x0", miner.Locked)
	require.Equal(t, sonicWei(100), miner.Free, "the quorum's locks come back")
	require.Equal(t, "0x0", rig.stake(rig.project).Credits, "the false challenger's bond is lost")
}

func TestBondedEscalationAndUnseatedRoundsEndWithoutAJury(t *testing.T) {
	rig := newBondedRig(t, "50 S")
	if rig.isRefusedByTinyGo() {
		return
	}
	escalated := "0x" + strings.Repeat("0e", 32)
	rig.chain.Call(nil, "fake_addJob", map[string]any{"ID": escalated, "Client": rig.project, "Miners": []string{"0x0000000000000000000000000000000000000101", "0x0000000000000000000000000000000000000102"},
		"Reward": sonicWei(2), "Status": 1, "Disagrees": true, "Result": "0x" + strings.Repeat("aa", 32)})
	rig.ok("miner", "case", "escalate", escalated)
	require.Equal(t, bondedStatusDisputed, rig.jobStatus(escalated))
	rig.chain.Call(nil, "fake_mine", 6)
	rig.ok("marketplace", "case", "draw", escalated)
	rig.refused("this juror holds no ticket", "miner", "case", "claim-seat", escalated)
	rig.chain.Call(nil, "fake_rewind", bondedClaimSeconds)
	rig.ok("marketplace", "case", "seat", escalated)
	output := rig.ok("marketplace", "case", "status", escalated)
	require.Contains(t, output, `"unseated":true`)
	require.Contains(t, output, `"phase":"final"`)
	rig.ok("marketplace", "case", "resolve", escalated)
	require.Equal(t, bondedStatusCancelled, rig.jobStatus(escalated), "an unseated escalation is neutral: the sponsors are refunded")

	challenged, paid := "0x"+strings.Repeat("0f", 32), "0x"+strings.Repeat("ba", 32)
	rig.challengeableJob(challenged, paid)
	rig.ok("marketplace", "case", "challenge", challenged)
	rig.chain.Call(nil, "fake_mine", 6)
	rig.ok("miner", "case", "next", challenged)
	rig.chain.Call(nil, "fake_rewind", bondedClaimSeconds)
	output = rig.ok("miner", "case", "next", challenged)
	require.Contains(t, output, `"step":"seat"`)
	rig.ok("miner", "case", "next", challenged)
	require.Equal(t, bondedStatusAccepted, rig.jobStatus(challenged), "an unseated challenge upholds the paid digest")
	require.Equal(t, "0x0", rig.stake("0x0000000000000000000000000000000000000101").Locked)
}

func TestBondedJurorVoteSurvivesARestartWithoutASecondVote(t *testing.T) {
	rig := newBondedRig(t, "50 S")
	if rig.isRefusedByTinyGo() {
		return
	}
	rig.chain.Call(nil, "fake_bond", rig.miner, sonicWei(6))
	job, digest := "0x"+strings.Repeat("1a", 32), "0x"+strings.Repeat("90", 32)
	rig.challengeableJob(job, "0x"+strings.Repeat("ba", 32))
	rig.ok("marketplace", "case", "challenge", job)
	rig.seatJuror(job)
	rig.ok("miner", "case", "vote", job, digest)
	rig.refused("already journaled with another digest", "miner", "case", "vote", job, "no-inputs")
	rig.chain.Call(nil, "fake_rewind", bondedCommitSeconds)
	output := rig.ok("miner", "case", "vote", job)
	require.Contains(t, output, "journaled juror vote revealed")
	rig.refused("Sonic transaction rejected during estimation", "miner", "case", "vote", job)
	methods := strings.Join(rig.chain.Methods(), " ")
	require.Equal(t, 1, strings.Count(methods, "jury.commitVote"))
	require.Equal(t, 1, strings.Count(methods, "jury.revealVote"))
}

func TestBondedPoolCheckPrintsItsPreconditions(t *testing.T) {
	rig := newBondedRig(t, "50 S")
	if rig.isRefusedByTinyGo() {
		return
	}
	output := rig.repo.CommandEnv(rig.env, "marketplace", "pool").Stdout
	require.Contains(t, output, `"verdict":"refused"`)
	for i := range 70 {
		rig.chain.Call(nil, "fake_bond", fmt.Sprintf("0x%040x", 0x5000+i), sonicTenths(11))
	}
	rig.refused("holds 0 dependable seat-equivalents", "marketplace", "pool", "--reward", "2 S")
	rig.chain.Call(nil, "fake_rewind", 4*86400)
	output = rig.ok("marketplace", "pool", "--reward", "2 S")
	require.Contains(t, output, `"verdict":"deep"`)
	require.Contains(t, output, "no jury has sat yet")
	rig.refused("the juror pool's capacity is exhausted (ShallowPool)", "marketplace", "pool", "--reward", "300 S")
	rig.chain.Call(nil, "fake_bond", "0x0000000000000000000000000000000000009999", sonicWei(200))
	rig.refused("the largest wallet 181", "miner", "pool", "--reward", "2 S")
	rig.writeConfig("50 S", true)
	rig.refused("the largest wallet 181", "miner", "pool", "--reward", "2 S")
	require.Empty(t, rig.chain.Methods())
}

func TestBondedChallengeBondsCountAgainstTheRunBudget(t *testing.T) {
	rig := newBondedRig(t, "1 S")
	if rig.isRefusedByTinyGo() {
		return
	}
	job := "0x" + strings.Repeat("1b", 32)
	rig.challengeableJob(job, "0x"+strings.Repeat("ba", 32))
	rig.refused("a challenge bonds 0.5 S and keeps 1.1 S for an appeal", "marketplace", "case", "challenge", job)
	rig.writeConfig("1.6 S", false)
	rig.ok("marketplace", "case", "challenge", job)
	require.Equal(t, []string{"market.challenge"}, rig.chain.Methods())
}

func TestTheClientDutyDrawsACaseAThirdWalletOpenedOnItsJob(t *testing.T) {
	rig := newBondedRig(t, "50 S")
	if rig.isRefusedByTinyGo() {
		return
	}
	job := "0x" + strings.Repeat("1c", 32)
	rig.challengeableJob(job, "0x"+strings.Repeat("ba", 32))
	// The miner's wallet plays the third party here; the project only journaled the job as its own.
	rig.ok("miner", "case", "challenge", job)
	rig.chain.Call(nil, "fake_mine", 6)
	home := strings.TrimPrefix(rig.env[3], "HOME=")
	journal := filepath.Join(home, "dispat", "sonic")
	require.NoError(t, os.MkdirAll(journal, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(journal, fmt.Sprintf("%d-%s-%s.opened", bondedChainID, checksumAddress(t, rig), job)), []byte("1"), 0o600))
	duty := rig.repo.StartCommandEnv(rig.env, "marketplace", "duty")
	defer func() { duty.Signal(os.Interrupt); duty.WaitFor(10 * time.Second) }()
	require.Eventually(t, func() bool {
		var current struct{ Phase int }
		rig.chain.Call(&current, "fake_case", job)
		return current.Phase == bondedPhaseClaiming
	}, 20*time.Second, 200*time.Millisecond, "the client's duty draws the seed: %s", dutyOutput(duty))
	require.Contains(t, strings.Join(rig.chain.Methods(), " "), "jury.draw")
}

func dutyOutput(duty *harness.Proc) string {
	stdout, stderr := duty.CapturedOutput()
	return stdout + stderr
}

// checksumAddress reads the project wallet as the journal spells it, from the binary's own stake status.
func checksumAddress(t *testing.T, rig *bondedRig) string {
	t.Helper()
	output := rig.ok("marketplace", "stake", "status")
	_, rest, found := strings.Cut(output, `"wallet":"`)
	require.True(t, found, output)
	address, _, _ := strings.Cut(rest, `"`)
	return address
}

func TestBondedModeRefusedBuildRefusesEveryBondedCommand(t *testing.T) {
	rig := newBondedRig(t, "50 S")
	if rig.isRefusedByTinyGo() {
		return
	}
	refused := harness.BuildVariant(t, harness.BondedRefusedLDFlag)
	for _, args := range [][]string{
		{"miner", "stake", "deposit", "1 S"}, {"miner", "stake", "status"}, {"miner", "juror", "bond", "2 S"}, {"miner", "pool"},
		{"miner", "case", "finalize", "0x" + strings.Repeat("01", 32)}, {"marketplace", "case", "challenge", "0x" + strings.Repeat("01", 32)},
		{"marketplace", "pool"}, {"marketplace", "stake", "withdraw"}, {"marketplace", "duty"},
	} {
		result := rig.repo.CommandBinEnv(refused, rig.env, args...)
		require.Equal(t, 1, result.Code, args)
		require.Contains(t, result.Stdout+result.Stderr, bondedRefusedText, args)
	}
	rig.ok("miner", "stake", "status")
	require.Empty(t, rig.chain.Methods())
}

func TestBondedOpenMarketConfigurationIsRefusedBeforeTheChain(t *testing.T) {
	rig := newBondedRig(t, "50 S")
	if rig.isRefusedByTinyGo() {
		return
	}
	open := func(visibility string, matches int) {
		rig.repo.WriteConfig(fmt.Sprintf(`{"logFormat":"json","execution":{"decentralized":{"enabled":true,"tasks":true,"openMarket":true,"visibility":"%s",
 "verification":{"requiredMatches":%d,"maximumMiners":%d},
 "sonic":{"chainId":%d,"rpcEnv":"SONIC_RPC","signerEnv":"PROJECT_SIGNER","marketplace":"%s"},"rewards":{"perTask":"2 S","maximumPerRun":"50 S","maximumGasPerRun":"1 S"}}}}`,
			visibility, matches, matches, bondedChainID, bondedMarketAddress))
	}
	open("private", 2)
	rig.refused("openMarket runs bonded jobs that jurors must re-execute, so it needs public visibility", "marketplace", "pool")
	open("public", 1)
	rig.refused("openMarket needs verification.requiredMatches of 2 or 3", "marketplace", "pool")
	open("public", 2)
	output := rig.repo.CommandEnv(rig.env, "marketplace", "estimate", "2 S", "2")
	require.Equal(t, 0, output.Code, output.Stdout+output.Stderr)
	require.Contains(t, output.Stdout, `"trustMode":"bonded open market"`)
	require.Empty(t, rig.chain.Methods())
}
