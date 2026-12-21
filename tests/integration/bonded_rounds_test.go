// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	bondedStatusOpen      = 1
	bondedStatusExpired   = 4
	bondedStatusSilenced  = 7
	bondedDisclosureDelay = 601
	bondedSeedSeconds     = 86400
	bondedReleaseSeconds  = 15*86400 + 6*3600
	bondedTreasury        = "0x00000000000000000000000000000000000a0007"
	bondedDiscloser       = "0x0000000000000000000000000000000000000101"
	// The fake chain's stake vault, and the checks verify-deployment names.
	bondedFakeStakeAddress     = "0x00000000000000000000000000000000000a0002"
	bondedDeploymentCheckCount = 26
)

// sonicMilli is thousandths of S in wei, as the fake chain prints amounts.
func sonicMilli(milli int64) string {
	return "0x" + new(big.Int).Mul(big.NewInt(milli), big.NewInt(1e15)).Text(16)
}

type bondedFunds struct{ Free, Locked, Credits, Bond, Releasing, EscrowCredits, SeatLocked string }

func (rig *bondedRig) funds(wallet string) bondedFunds {
	var funds bondedFunds
	rig.chain.Call(&funds, "fake_stake", wallet)
	return funds
}

// silencedJob opens a 10 S two-miner job at stake multiple 3 in which a staked discloser reveals the paid digest
// and the rig's miner commits the honest one and stays silent; the project's escalation silences it.
func (rig *bondedRig) silencedJob(job, paid, honest string) {
	rig.t.Helper()
	rig.chain.Call(nil, "fake_openJob", map[string]any{"ID": job, "Client": rig.project, "Reward": sonicWei(10), "StakeMultiple": 3})
	for _, miner := range []string{bondedDiscloser, rig.miner} {
		rig.chain.Call(nil, "fake_deposit", miner, sonicWei(20))
	}
	rig.chain.Call(nil, "fake_join", job, bondedDiscloser, paid)
	rig.chain.Call(nil, "fake_join", job, rig.miner, honest)
	rig.chain.Call(nil, "fake_reveal", job, bondedDiscloser, paid)
	rig.refused("escalate needs", "marketplace", "case", "escalate", job)
	rig.chain.Call(nil, "fake_rewind", bondedDisclosureDelay)
	rig.ok("marketplace", "case", "escalate", job)
	require.Equal(rig.t, bondedStatusSilenced, rig.jobStatus(job))
}

// fakeJury seats five bonded wallets on the job's current round and has them reveal the given votes ("" is absent).
func (rig *bondedRig) fakeJury(job string, votes ...string) []string {
	rig.t.Helper()
	rig.chain.Call(nil, "fake_mine", 6)
	rig.ok("marketplace", "case", "draw", job)
	var jurors []string
	for i, vote := range votes {
		juror := fmt.Sprintf("0x%040x", 0xa100+i)
		jurors = append(jurors, juror)
		rig.chain.Call(nil, "fake_bond", juror, sonicWei(20))
		rig.chain.Call(nil, "fake_seat", job, juror, fmt.Sprintf("0x%064x", i+1))
		defer func() {
			if vote != "" {
				rig.chain.Call(nil, "fake_vote", job, juror, vote)
			}
		}()
	}
	rig.chain.Call(nil, "fake_rewind", bondedClaimSeconds)
	rig.ok("marketplace", "case", "seat", job)
	return jurors
}

func TestBondedSilencedJobRefundsAtOnceAndPaysTheDiscloserAfterTheWindow(t *testing.T) {
	rig := newBondedRig(t, "50 S")
	if rig.isRefusedByTinyGo() {
		return
	}
	job, paid, honest := "0x"+strings.Repeat("21", 32), "0x"+strings.Repeat("ba", 32), "0x"+strings.Repeat("90", 32)
	rig.silencedJob(job, paid, honest)
	require.Equal(t, sonicMilli(14000), rig.funds(rig.miner).Free, "the silent miner paid one 0.5 S fee and 5.5 S: 3.575 S grossed up by the commission")
	rig.ok("marketplace", "refund", job)
	require.Equal(t, sonicWei(10), rig.funds(rig.project).EscrowCredits, "the sponsor is refunded at once")
	rig.refused("is open until", "marketplace", "case", "finalize", job)
	rig.chain.Call(nil, "fake_rewind", 3600)
	rig.ok("marketplace", "case", "finalize", job)
	require.Equal(t, bondedStatusExpired, rig.jobStatus(job))
	require.Equal(t, sonicMilli(3575), rig.funds(bondedDiscloser).Credits, "the held compensation is paid at the window's end")
	require.Equal(t, sonicMilli(1925), rig.funds(bondedTreasury).EscrowCredits, "the commission on it goes to the treasury")
}

func TestBondedSilentMinerChallengesAWrongDiscloserAndTheSeatTableShowsWhoLostWhat(t *testing.T) {
	rig := newBondedRig(t, "50 S")
	if rig.isRefusedByTinyGo() {
		return
	}
	job, paid, honest := "0x"+strings.Repeat("22", 32), "0x"+strings.Repeat("ba", 32), "0x"+strings.Repeat("90", 32)
	rig.silencedJob(job, paid, honest)
	rig.ok("miner", "case", "challenge", job, honest)
	rig.fakeJury(job, honest, honest, honest, paid, "")
	rig.chain.Call(nil, "fake_rewind", bondedCommitSeconds+bondedRevealSeconds)
	rig.ok("marketplace", "case", "rule", job)
	rig.chain.Call(nil, "fake_rewind", bondedAppealSeconds)
	rig.ok("marketplace", "case", "close", job)
	rig.ok("marketplace", "case", "resolve", job)
	require.Equal(t, sonicMilli(10500), rig.funds(rig.miner).Credits, "5.5 S of the 6 S charge back and twice the 2.5 S bond")
	require.Equal(t, sonicMilli(9275), rig.funds(bondedDiscloser).Free, "the wrong discloser lost its 10.725 S lock")
	output := rig.ok("marketplace", "case", "status", job)
	for _, outcome := range []string{"lock back and one fee", "lost the whole lock (11 fees)", "absent: lost 3 fees"} {
		require.Contains(t, output, `"outcome":"`+outcome+`"`)
	}
	require.Equal(t, 3, strings.Count(output, `"outcome":"lock back and one fee"`))
}

func TestBondedSeedsRescheduleAndLapseThroughTheCaseStepsAndTheClientDuty(t *testing.T) {
	rig := newBondedRig(t, "50 S")
	if rig.isRefusedByTinyGo() {
		return
	}
	job, paid := "0x"+strings.Repeat("23", 32), "0x"+strings.Repeat("ba", 32)
	rig.challengeableJob(job, paid)
	rig.ok("marketplace", "case", "challenge", job)
	rig.chain.Call(nil, "fake_mine", 300)
	output := rig.ok("miner", "case", "next", job)
	require.Contains(t, output, `"step":"reschedule"`, "a seed block past the hash horizon is rescheduled")
	rig.chain.Call(nil, "fake_rewind", bondedSeedSeconds)
	output = rig.ok("marketplace", "case", "status", job)
	require.Contains(t, output, `"next":"lapse"`)
	rig.ok("marketplace", "case", "next", job)
	output = rig.ok("marketplace", "case", "status", job)
	require.Contains(t, output, `"phase":"final"`)
	rig.ok("marketplace", "case", "resolve", job)
	require.Equal(t, bondedStatusAccepted, rig.jobStatus(job), "a lapsed challenge leaves the paid digest standing")
	require.Equal(t, "0x0", rig.funds(rig.project).Credits, "and its bond is lost")

	duty := "0x" + strings.Repeat("24", 32)
	rig.challengeableJob(duty, paid)
	rig.ok("miner", "case", "challenge", duty)
	home := strings.TrimPrefix(rig.env[3], "HOME=")
	journal := filepath.Join(home, "dispat", "sonic")
	require.NoError(t, os.MkdirAll(journal, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(journal, fmt.Sprintf("%d-%s-%s.opened", bondedChainID, checksumAddress(t, rig), duty)), []byte("1"), 0o600))
	rig.chain.Call(nil, "fake_rewind", bondedSeedSeconds)
	process := rig.repo.StartCommandEnv(rig.env, "marketplace", "duty")
	defer func() { process.Signal(os.Interrupt); process.WaitFor(10 * time.Second) }()
	isLapsed := func() bool {
		var current struct{ Phase int }
		rig.chain.Call(&current, "fake_case", duty)
		return current.Phase == bondedPhaseFinal
	}
	if !assert.Eventually(t, isLapsed, 20*time.Second, 200*time.Millisecond, "the client's duty lapses the seed nobody drew") {
		process.Signal(os.Interrupt)
		process.WaitFor(10 * time.Second)
		t.Fatal(dutyOutput(process))
	}
	require.Contains(t, dutyOutput(process), `"step":"lapse"`)
}

func TestBondedLapsedAppealKeepsTheFirstRulingAndLosesItsBond(t *testing.T) {
	rig := newBondedRig(t, "50 S")
	if rig.isRefusedByTinyGo() {
		return
	}
	job, paid, honest := "0x"+strings.Repeat("25", 32), "0x"+strings.Repeat("ba", 32), "0x"+strings.Repeat("90", 32)
	rig.challengeableJob(job, paid)
	rig.ok("miner", "case", "challenge", job)
	rig.fakeJury(job, paid, paid, paid, honest, honest)
	rig.chain.Call(nil, "fake_rewind", bondedCommitSeconds+bondedRevealSeconds)
	rig.ok("marketplace", "case", "rule", job)
	rig.ok("miner", "case", "appeal", job)
	rig.chain.Call(nil, "fake_rewind", bondedSeedSeconds)
	output := rig.ok("marketplace", "case", "next", job)
	require.Contains(t, output, `"step":"lapse"`)
	rig.ok("marketplace", "case", "resolve", job)
	require.Equal(t, bondedStatusAccepted, rig.jobStatus(job), "the first ruling upheld the paid digest")
	require.Equal(t, "0x0", rig.funds(rig.miner).Credits, "the challenger's and the appellant's bonds are lost")
}

func TestBondedDeploymentVerificationGatesStakingAndNamesEachCheck(t *testing.T) {
	rig := newBondedRig(t, "50 S")
	if rig.isRefusedByTinyGo() {
		return
	}
	output := rig.ok("marketplace", "verify-deployment")
	require.Equal(t, bondedDeploymentCheckCount, strings.Count(output, `"passed":true`), output)
	require.Contains(t, output, "matches this build")
	rig.chain.Call(nil, "fake_rewire", "stake.jury", "0x0000000000000000000000000000000000000bad")
	code, output := rig.run("miner", "verify-deployment")
	require.Equal(t, 1, code, output)
	require.Contains(t, output, `"check":"stake.jury"`)
	require.Contains(t, output, `"passed":false`)
	rig.refused("fails its deployment check (stake.jury)", "miner", "stake", "deposit", "1 S")
	require.Empty(t, rig.chain.Methods(), "nothing is signed on a failing deployment")
}

// treasuryStampLDFlag stamps a treasury wallet into the build, as the release build does from DISPAT_TREASURY.
const treasuryStampLDFlag = "-X github.com/yohimik/dispat/services/dispat/internal/sonic.buildTreasury="

// verifyWithStamp runs verify-deployment with a build that carries the given treasury stamp.
func (rig *bondedRig) verifyWithStamp(stamp string) (int, string) {
	rig.t.Helper()
	result := rig.repo.CommandBinEnv(harness.BuildVariant(rig.t, treasuryStampLDFlag+stamp), rig.env, "marketplace", "verify-deployment")
	return result.Code, result.Stdout + result.Stderr
}

// A release build that carries the fake deployment's treasury says, after the checks, that the deployment pays it,
// and warns nothing.
func TestBondedDeploymentVerificationSaysWhenItPaysTheBuildsTreasury(t *testing.T) {
	rig := newBondedRig(t, "50 S")
	code, output := rig.verifyWithStamp(bondedTreasury)
	require.Equal(t, 0, code, output)
	require.Equal(t, 1, strings.Count(output, `"message":"the deployment pays this build's treasury wallet"`), output)
	require.Contains(t, output, "matches this build")
	require.NotContains(t, output, `"level":"warn"`)
}

// The treasury code never refuses: a build with a malformed stamp, which only a hand-made build can carry, warns once
// and verify-deployment ends as the checks say.
func TestBondedDeploymentVerificationGoesOnWithAMalformedTreasuryStamp(t *testing.T) {
	rig := newBondedRig(t, "50 S")
	code, output := rig.verifyWithStamp("0xnot-an-address")
	require.Equal(t, 0, code, output)
	require.Equal(t, 1, strings.Count(output, `"level":"warn"`), output)
	require.Contains(t, output, "the binary was built with a malformed DISPAT_TREASURY")
	require.Equal(t, bondedDeploymentCheckCount, strings.Count(output, `"passed":true`), output)
	require.Contains(t, output, "matches this build")
	require.NotContains(t, output, "pays this build's treasury wallet")
}

// A vault with the build's interface but other code (the reviewer's vault with a sweep, or a proxy) passes every
// wiring read; only the comparison of its runtime code with the build's tells it apart.
func TestBondedDeploymentVerificationComparesEveryContractsCode(t *testing.T) {
	rig := newBondedRig(t, "50 S")
	if rig.isRefusedByTinyGo() {
		return
	}
	rig.chain.Call(nil, "fake_setCode", bondedFakeStakeAddress, "0x6001")
	code, output := rig.run("marketplace", "verify-deployment")
	require.Equal(t, 1, code, output)
	require.Contains(t, output, `"check":"stake code hash"`)
	require.Contains(t, output, `"problem":"the stake vault's runtime code is not this build's DispatStake"`)
	require.Contains(t, output, "fails 2 of 26 checks (stake code hash, stake.marketplace immutable)")
	require.Equal(t, bondedDeploymentCheckCount-2, strings.Count(output, `"passed":true`), output)
	rig.refused("fails its deployment check (stake code hash, stake.marketplace immutable)", "miner", "stake", "deposit", "1 S")
	require.Empty(t, rig.chain.Methods(), "nothing is signed on a failing deployment")
}

func TestBondedJurorBondCutStaysSeatedAndIsReleasedAfterTheDelay(t *testing.T) {
	rig := newBondedRig(t, "50 S")
	if rig.isRefusedByTinyGo() {
		return
	}
	rig.ok("miner", "stake", "deposit", "20 S")
	rig.ok("miner", "juror", "bond", "11 S")
	rig.chain.Call(nil, "fake_mine", 1)
	old, paid := "0x"+strings.Repeat("26", 32), "0x"+strings.Repeat("ba", 32)
	rig.challengeableJob(old, paid)
	output := rig.repo.CommandEnv(rig.env, "marketplace", "pool", old, "--reward", "2 S").Stdout
	require.Contains(t, output, `"wallets":1`)
	output = rig.ok("miner", "juror", "unbond")
	require.Contains(t, output, `"releasingBond":"11 S"`)
	output = rig.repo.CommandEnv(rig.env, "marketplace", "pool", old, "--reward", "2 S").Stdout
	require.Contains(t, output, `"otherTickets":10`, "the cut bond still judges the job created before the cut")
	output = rig.repo.CommandEnv(rig.env, "marketplace", "pool", "--reward", "2 S").Stdout
	require.Contains(t, output, `"wallets":0`, "and no longer counts for a new job")
	rig.ok("marketplace", "case", "challenge", old)
	rig.chain.Call(nil, "fake_mine", 6)
	rig.ok("marketplace", "case", "draw", old)
	output = rig.ok("miner", "case", "claim-seat", old)
	require.Contains(t, output, `"seats":5`, "the releasing bond is still lockable by the old job's seats")
	rig.refused("juror release of 11 S is due at", "miner", "juror", "release")
	rig.chain.Call(nil, "fake_rewind", bondedReleaseSeconds)
	rig.refused("open bonded jobs reserve all of the pool's lockable juror bond", "miner", "juror", "release")
	// The old job's 17.6 S reservation, backed by another juror's bond, leaves the cut bond releasable (R5).
	rig.chain.Call(nil, "fake_bond", "0x0000000000000000000000000000000000005e5e", sonicMilli(17600))
	rig.ok("miner", "juror", "release")
	funds := rig.funds(rig.miner)
	require.Equal(t, sonicMilli(5500), funds.Releasing, "the five seats keep 5.5 S until their case ends")
	require.Equal(t, sonicMilli(14500), funds.Free)
}

func TestBondedTrioBelowStakeMultipleFiveIsRefusedBeforeTheChain(t *testing.T) {
	rig := newBondedRig(t, "50 S")
	rig.repo.WriteConfig(fmt.Sprintf(`{"logFormat":"json","execution":{"decentralized":{"enabled":true,"tasks":true,"openMarket":true,"visibility":"public",
 "verification":{"requiredMatches":3,"maximumMiners":3},"bonded":{"stakeMultiple":4},
 "sonic":{"chainId":%d,"rpcEnv":"SONIC_RPC","signerEnv":"PROJECT_SIGNER","marketplace":"%s"},"rewards":{"perTask":"2 S","maximumPerRun":"50 S","maximumGasPerRun":"1 S"}}}}`,
		bondedChainID, bondedMarketAddress))
	rig.refused("at least 5 for a three-miner quorum", "marketplace", "pool")
	require.Empty(t, rig.chain.Methods())
}
