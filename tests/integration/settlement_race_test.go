// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	settleAccept = "market.accept"
	settleReveal = "market.reveal"
	// settleWait bounds every wait of a settlement scenario; nothing waits for it to pass.
	settleWait = 3 * time.Minute
	settlePoll = 100 * time.Millisecond
	// settleRestartMarginSeconds is how late after its logged fallback time a restarted miner may settle: a bound
	// on a loaded runner, far below another fallback delay.
	settleRestartMarginSeconds = 15
	// The log lines of a settlement decision.
	settleDeferredMessage     = "Sonic settlement left to the job's client"
	settleFallbackMessage     = "settling Sonic job as fallback: its client has not"
	settleOtherPartyMessage   = "Sonic job settled by the other party"
	settleClientRetryMessage  = "Sonic acceptance not confirmed, reading the job again"
	settleUnpaidText          = "Sonic job ended without paying this miner's result"
	settleContractRefusal     = "InvalidJob()"
	settleOtherDigest         = "0x00000000000000000000000000000000000000000000000000000000000d1d1d"
	settleLogLevelFlag        = "--log-level"
	settleDebugLevel          = "debug"
	settleWarnLevel           = "warn"
	settleErrorLevel          = "error"
	settleUntilField          = "until"
	settleRankField           = "rank"
	settleSentField           = "sent"
	settleBlockTimestampField = "timestamp"
	// settleSkewSeconds is how far the chain's clock runs behind the nodes' in the skew scenario: past the fallback.
	settleSkewSeconds = 60
	// settleTimeoutSeconds moves the chain past a confirmed miner's one-minute disclosure window.
	settleTimeoutSeconds = 120
)

// settleMethods are the transactions that settle a job: each costs gas, and only one is needed.
var settleMethods = []string{settleAccept, "market.acceptJobs", "market.expire"}

// settleTransaction is a signed transaction the fake chain mined or holds.
type settleTransaction struct {
	Hash, From, Method, Reason string
	Block                      uint64
	Jobs                       []string
	IsReverted, IsEstimate     bool
}

func (tx settleTransaction) String() string {
	outcome := "applied"
	if tx.IsReverted {
		outcome = "reverted " + tx.Reason
	}
	return fmt.Sprintf("block %d %s from %s %s", tx.Block, tx.Method, tx.From, outcome)
}

// settleRace is a network whose settlement transactions a test orders through the fake chain, with every node
// logging its decisions.
type settleRace struct {
	*pinnedNetwork
	miners []*bondedNode
}

// newSettleRace is a pinned network of the named miners, all required to match, built with the given fallback.
func newSettleRace(t *testing.T, ldflags string, names ...string) *settleRace {
	t.Helper()
	n := newPinnedNetwork(t, pinnedNetworkOptions{matches: len(names), maximum: len(names), miners: names, binary: harness.BuildVariant(t, ldflags)})
	r := &settleRace{pinnedNetwork: n}
	for _, name := range names {
		r.miners = append(r.miners, n.addPinned(name))
	}
	return r
}

func (r *settleRace) nodes() []*bondedNode { return append([]*bondedNode{r.project}, r.miners...) }

// serve starts the miners' daemons.
func (r *settleRace) serve(miners ...*bondedNode) {
	for _, miner := range miners {
		r.start(miner, "miner", settleLogLevelFlag, settleDebugLevel)
	}
}

// run starts the project's report task in the background.
func (r *settleRace) run() {
	r.start(r.project, "run", "report", "--since", "all", "--package", "api", settleLogLevelFlag, settleDebugLevel)
}

// printed is everything the node printed: its running process so far, or its last one.
func (r *settleRace) printed(node *bondedNode) string {
	if node.proc != nil {
		return r.output(node)
	}
	return node.output
}

// fullLogs is everything each node printed and every transaction the chain mined, for a scenario that failed.
func (r *settleRace) fullLogs() string {
	var all strings.Builder
	for _, node := range r.nodes() {
		fmt.Fprintf(&all, "--- %s %s\n%s\n", r.role(node.wallet), node.wallet, r.printed(node))
	}
	fmt.Fprintf(&all, "--- chain\n%s\n", strings.Join(r.describe(r.transactions()), "\n"))
	return all.String()
}

// until waits for a state the processes reach, and fails with their whole output when they do not.
func (r *settleRace) until(what string, condition func() bool) {
	r.t.Helper()
	deadline := time.Now().Add(settleWait)
	for !condition() {
		if time.Now().After(deadline) {
			r.t.Fatalf("%s did not happen within %s:\n%s", what, settleWait, r.fullLogs())
		}
		time.Sleep(settlePoll)
	}
}

// kill stops the node's process at once, as a crash or a closed laptop does.
func (r *settleRace) kill(node *bondedNode) { r.pinnedNetwork.kill(node) }

// finish waits for the run to end and returns its exit code.
func (r *settleRace) finish() int {
	r.t.Helper()
	result := r.project.proc.WaitForDiagnostic(settleWait, func() { r.t.Log(r.fullLogs()) })
	r.project.proc, r.project.output = nil, result.Stdout+result.Stderr
	return result.Code
}

// finishInstalled requires the run to end 0 with the delivery installed.
func (r *settleRace) finishInstalled() {
	r.t.Helper()
	require.Equal(r.t, 0, r.finish(), "the run ends 0:\n%s", r.fullLogs())
	data, err := os.ReadFile(r.project.repo.Path("coverage/api.out"))
	require.NoError(r.t, err, "the delivery is installed")
	require.Equal(r.t, bondedE2EReport, string(data))
}

func (r *settleRace) transactions() []settleTransaction {
	var txs []settleTransaction
	r.chain.Call(&txs, "fake_transactions")
	return txs
}

func (r *settleRace) held() []settleTransaction {
	var txs []settleTransaction
	r.chain.Call(&txs, "fake_held")
	return txs
}

// settlements are the settlement transactions the chain mined for the job, oldest first.
func (r *settleRace) settlements(job string) []settleTransaction {
	var found []settleTransaction
	for _, tx := range r.transactions() {
		if isSettlementOf(tx, job) {
			found = append(found, tx)
		}
	}
	return found
}

func isSettlementOf(tx settleTransaction, job string) bool {
	if !containsFold(settleMethods, tx.Method) {
		return false
	}
	return containsFold(tx.Jobs, job)
}

func containsFold(values []string, value string) bool {
	for _, candidate := range values {
		if strings.EqualFold(candidate, value) {
			return true
		}
	}
	return false
}

// describe names each transaction's sender by its role.
func (r *settleRace) describe(txs []settleTransaction) []string {
	lines := make([]string, len(txs))
	for i, tx := range txs {
		tx.From = r.role(tx.From)
		lines[i] = tx.String()
	}
	return lines
}

func (r *settleRace) role(wallet string) string {
	if strings.EqualFold(wallet, r.project.wallet) {
		return "orchestrator"
	}
	for i, miner := range r.miners {
		if strings.EqualFold(wallet, miner.wallet) {
			return fmt.Sprintf("miner %d", i+1)
		}
	}
	return wallet
}

// isHeld reports whether the chain holds the wallet's accept, signed or at its estimate.
func (r *settleRace) isHeld(node *bondedNode, isEstimate bool) func() bool {
	return func() bool {
		for _, tx := range r.held() {
			if tx.Method == settleAccept && strings.EqualFold(tx.From, node.wallet) && tx.IsEstimate == isEstimate {
				return true
			}
		}
		return false
	}
}

// hasSettled reports whether the wallet's accept of the only job was mined.
func (r *settleRace) hasSettled(node *bondedNode) func() bool {
	return func() bool {
		job := r.job()
		for _, tx := range r.settlements(job) {
			if strings.EqualFold(tx.From, node.wallet) {
				return true
			}
		}
		return false
	}
}

// hasRevealed reports whether the miners' reveals of the only job were mined.
func (r *settleRace) hasRevealed(count int) func() bool {
	return func() bool { return len(r.reveals(r.job())) >= count }
}

func (r *settleRace) reveals(job string) []settleTransaction {
	var found []settleTransaction
	for _, tx := range r.transactions() {
		if tx.Method == settleReveal && containsFold(tx.Jobs, job) && !tx.IsReverted {
			found = append(found, tx)
		}
	}
	return found
}

// holdTransactions keeps the wallets' accepts in the mempool until released.
func (r *settleRace) holdTransactions(nodes ...*bondedNode) {
	for _, node := range nodes {
		r.chain.Call(nil, "fake_holdTransactions", settleAccept, node.wallet)
	}
}

// holdEstimates stops the wallets at their accept's estimate, before they sign, until released.
func (r *settleRace) holdEstimates(nodes ...*bondedNode) {
	for _, node := range nodes {
		r.chain.Call(nil, "fake_holdEstimates", settleAccept, node.wallet)
	}
}

// release lets the wallets go on: their held transactions land in one block, in this order.
func (r *settleRace) release(nodes ...*bondedNode) []settleTransaction {
	wallets := make([]string, len(nodes))
	for i, node := range nodes {
		wallets[i] = node.wallet
	}
	var mined []settleTransaction
	r.chain.Call(&mined, "fake_release", wallets)
	return mined
}

// blockTime is a block's timestamp in Unix seconds.
func (r *settleRace) blockTime(block uint64) int64 {
	var header map[string]any
	r.chain.Call(&header, "eth_getBlockByNumber", fmt.Sprintf("0x%x", block), false)
	stamp, ok := new(big.Int).SetString(strings.TrimPrefix(header[settleBlockTimestampField].(string), "0x"), 16)
	require.True(r.t, ok, "block %d timestamp %v", block, header[settleBlockTimestampField])
	return stamp.Int64()
}

// requirePaid requires the job accepted once and each miner, in commitment order, paid its share once.
func (r *settleRace) requirePaid(job string, shares ...string) {
	r.t.Helper()
	require.Equal(r.t, bondedStatusAccepted, r.status(job))
	for i, wallet := range r.commitmentOrder(job) {
		require.Equal(r.t, shares[i], r.funds(wallet).EscrowCredits, "the miner of rank %d is paid once", i)
	}
	require.Equal(r.t, sonicMilli(700), r.funds(pinnedTreasury).EscrowCredits, "the treasury is paid once")
}

// requireOnePayout requires the job accepted once and its only miner paid its whole net share: 2 S less 0.7 S.
func (r *settleRace) requireOnePayout(job string) { r.requirePaid(job, sonicMilli(1300)) }

func (r *settleRace) commitmentOrder(job string) []string {
	var state struct{ Miners []string }
	r.chain.Call(&state, "fake_job", job)
	return state.Miners
}

// minerByWallet is the miner node of a wallet.
func (r *settleRace) minerByWallet(wallet string) *bondedNode {
	for _, miner := range r.miners {
		if strings.EqualFold(miner.wallet, wallet) {
			return miner
		}
	}
	r.t.Fatalf("no miner has wallet %s", wallet)
	return nil
}

// requireSettledBy requires exactly the given settlement transactions of the job, by role and in order.
func (r *settleRace) requireSettledBy(job string, expected ...string) []settleTransaction {
	r.t.Helper()
	settled := r.settlements(job)
	var senders []string
	for _, tx := range settled {
		senders = append(senders, r.role(tx.From))
	}
	require.Equal(r.t, expected, senders, "settlement transactions:\n%s", strings.Join(r.describe(settled), "\n"))
	return settled
}

// logEvents are the node's JSON log lines with the message.
func logEvents(output, message string) []map[string]any {
	var events []map[string]any
	for _, line := range strings.Split(output, "\n") {
		if !strings.Contains(line, message) {
			continue
		}
		var event map[string]any
		if json.Unmarshal([]byte(line), &event) == nil && event["message"] == message {
			events = append(events, event)
		}
	}
	return events
}

// deferredUntil is the fallback time a miner logged when it left the settlement to the job's client, in Unix
// seconds, or zero before it logged one.
func deferredUntil(t *testing.T, output string) int64 {
	t.Helper()
	events := logEvents(output, settleDeferredMessage)
	if len(events) == 0 {
		return 0
	}
	at, err := time.Parse(time.RFC3339, events[len(events)-1][settleUntilField].(string))
	require.NoError(t, err)
	return at.Unix()
}

// requireNoWarningAbout requires that the node logged no warning or error naming any of the values: a lost
// settlement race is not a failure.
func requireNoWarningAbout(t *testing.T, output string, values ...string) {
	t.Helper()
	for _, line := range strings.Split(output, "\n") {
		if !strings.Contains(line, `"level":"`+settleWarnLevel+`"`) && !strings.Contains(line, `"level":"`+settleErrorLevel+`"`) {
			continue
		}
		for _, value := range values {
			require.NotContains(t, strings.ToLower(line), strings.ToLower(value), "a lost settlement race is no warning")
		}
	}
}

func TestSettlementOrchestratorFirstSendsTheOnlyTransaction(t *testing.T) {
	r := newSettleRace(t, harness.BondedPacedLDFlag, "alpha")
	miner := r.miners[0]
	// Both accepts stay in the mempool until the test has seen what the miner decides.
	r.holdTransactions(r.project, miner)
	r.serve(miner)
	r.run()
	r.until("the orchestrator sends its accept", r.isHeld(r.project, false))
	r.until("the miner sends an accept or leaves it to the orchestrator", func() bool {
		return r.isHeld(miner, false)() || deferredUntil(t, r.printed(miner)) != 0
	})
	r.release(r.project)
	r.until("the orchestrator's accept lands", r.hasSettled(r.project))
	r.release(miner)
	r.finishInstalled()
	job := r.job()
	r.requireSettledBy(job, "orchestrator")
	r.requireOnePayout(job)
	require.NotZero(t, deferredUntil(t, r.printed(miner)), "the miner left the settlement to the orchestrator")
	require.Empty(t, logEvents(r.printed(miner), settleFallbackMessage), "and never settled as the fallback")
}

func TestSettlementMinerSettlesAfterTheFallbackWhenTheOrchestratorIsHeld(t *testing.T) {
	r := newSettleRace(t, harness.SettlementFallbackLDFlag, "alpha")
	miner := r.miners[0]
	// The orchestrator stalls before it signs anything, as a client whose poll or endpoint is behind.
	r.holdEstimates(r.project)
	r.serve(miner)
	r.run()
	r.until("the miner settles", r.hasSettled(miner))
	r.release(r.project)
	r.finishInstalled()
	job := r.job()
	settled := r.requireSettledBy(job, "miner 1")
	r.requireOnePayout(job)
	reveals := r.reveals(job)
	waited := r.blockTime(settled[0].Block) - r.blockTime(reveals[len(reveals)-1].Block)
	require.GreaterOrEqual(t, waited, settleFallbackSeconds(t), "the miner waits its fallback delay after the last reveal")
	require.Len(t, logEvents(r.printed(miner), settleFallbackMessage), 1, "and says it settles as the fallback")
}

func TestSettlementInOneBlockRevertsTheSecondAndBothSidesSucceed(t *testing.T) {
	r := newSettleRace(t, harness.SettlementFallbackLDFlag, "alpha")
	miner := r.miners[0]
	r.holdTransactions(r.project, miner)
	r.serve(miner)
	r.run()
	r.until("the orchestrator sends its accept", r.isHeld(r.project, false))
	r.until("the miner sends its accept while the orchestrator's is pending", r.isHeld(miner, false))
	// The second build of the testnet run: the miner's accept first in the block, the orchestrator's reverted.
	require.Len(t, r.release(miner, r.project), 2)
	r.finishInstalled()
	job := r.job()
	settled := r.requireSettledBy(job, "miner 1", "orchestrator")
	require.Equal(t, settled[0].Block, settled[1].Block, "both land in one block")
	require.False(t, settled[0].IsReverted)
	require.True(t, settled[1].IsReverted)
	require.Equal(t, settleContractRefusal, settled[1].Reason, "the contract refuses an accepted job")
	r.requireOnePayout(job)
	output := r.printed(r.project)
	events := logEvents(output, settleOtherPartyMessage)
	require.Len(t, events, 1, "the orchestrator logs once that the miner settled:\n%s", output)
	require.Equal(t, true, events[0][settleSentField], "after its own transaction reverted")
	requireNoWarningAbout(t, output, settled[1].Hash, job)
	requireNoWarningAbout(t, r.printed(miner), settled[1].Hash, job)
}

func TestSettlementMinerSettlesAloneWhenTheOrchestratorIsKilledAfterTheReveal(t *testing.T) {
	r := newSettleRace(t, harness.SettlementFallbackLDFlag, "alpha")
	miner := r.miners[0]
	r.holdEstimates(r.project)
	r.serve(miner)
	r.run()
	r.until("the miner reveals", r.hasRevealed(1))
	r.kill(r.project)
	queries := r.logQueries()
	r.until("the miner settles", r.hasSettled(miner))
	// A public endpoint rate-limits eth_getLogs: the waiting miner's settlement reads no logs at all.
	require.Zero(t, r.logQueries()-queries, "eth_getLogs while the miner waited its fallback")
	job := r.job()
	settled := r.requireSettledBy(job, "miner 1")
	r.requireOnePayout(job)
	reveals := r.reveals(job)
	waited := r.blockTime(settled[0].Block) - r.blockTime(reveals[len(reveals)-1].Block)
	require.GreaterOrEqual(t, waited, settleFallbackSeconds(t), "the miner gave the orchestrator its fallback delay")
	// With the client gone the paid miner still releases its encrypted artifacts for the client to collect.
	r.until("the paid miner releases its artifacts", func() bool { return r.deliveries() == 1 })
	r.requireSettledBy(job, "miner 1")
}

func TestSettlementRestartedMinerLeavesTheJobToTheOrchestratorAgain(t *testing.T) {
	r := newSettleRace(t, harness.BondedPacedLDFlag, "alpha")
	miner := r.miners[0]
	r.holdEstimates(r.project)
	r.serve(miner)
	r.run()
	r.until("the orchestrator reaches its accept", r.isHeld(r.project, true))
	r.until("the miner leaves the settlement to the orchestrator", func() bool { return deferredUntil(t, r.printed(miner)) != 0 })
	first := deferredUntil(t, r.printed(miner))
	r.kill(miner)
	r.serve(miner)
	r.until("the restarted miner leaves the settlement to the orchestrator", func() bool { return deferredUntil(t, r.printed(miner)) != 0 })
	require.GreaterOrEqual(t, deferredUntil(t, r.printed(miner)), first, "a restarted miner counts its delay from what it sees again")
	r.release(r.project)
	r.finishInstalled()
	job := r.job()
	r.requireSettledBy(job, "orchestrator")
	r.requireOnePayout(job)
	require.Empty(t, logEvents(r.printed(miner), settleFallbackMessage), "the restarted miner never settles as the fallback")
}

func TestSettlementRestartedMinerSettlesAfterItsFallbackWhenTheOrchestratorIsGone(t *testing.T) {
	r := newSettleRace(t, harness.BondedPacedLDFlag, "alpha")
	miner := r.miners[0]
	r.holdEstimates(r.project)
	r.serve(miner)
	r.run()
	r.until("the orchestrator reaches its accept", r.isHeld(r.project, true))
	r.until("the miner leaves the settlement to the orchestrator", func() bool { return deferredUntil(t, r.printed(miner)) != 0 })
	first := deferredUntil(t, r.printed(miner))
	r.kill(r.project)
	r.kill(miner)
	queries := r.logQueries()
	r.serve(miner)
	r.until("the restarted miner settles", r.hasSettled(miner))
	require.Zero(t, r.logQueries()-queries, "eth_getLogs while the restarted miner waited its fallback")
	job := r.job()
	settled := r.requireSettledBy(job, "miner 1")
	r.requireOnePayout(job)
	restarted := deferredUntil(t, r.printed(miner))
	require.GreaterOrEqual(t, restarted, first, "the restarted miner leaves the job to the orchestrator again")
	require.GreaterOrEqual(t, r.blockTime(settled[0].Block), restarted, "and settles once its fallback time passed")
	require.LessOrEqual(t, r.blockTime(settled[0].Block), restarted+settleRestartMarginSeconds, "and not later")
	r.until("the paid miner releases its artifacts", func() bool { return r.deliveries() == 1 })
}

func TestSettlementOfTwoMinersWithoutTheOrchestratorIsSentByTheFirstRankedAlone(t *testing.T) {
	r := newSettleRace(t, harness.BondedPacedLDFlag, "alpha", "beta")
	r.holdEstimates(r.project)
	r.serve(r.miners...)
	r.run()
	r.until("both miners reveal", r.hasRevealed(2))
	r.kill(r.project)
	job := r.job()
	order := r.commitmentOrder(job)
	first, second := r.minerByWallet(order[0]), r.minerByWallet(order[1])
	r.until("the first-ranked miner settles", r.hasSettled(first))
	// A miner releases its artifacts only once it read the job paid: the second has nothing left to send.
	r.until("both miners release their artifacts", func() bool { return r.deliveries() == 2 })
	r.requireSettledBy(job, r.role(first.wallet))
	r.requirePaid(job, sonicMilli(715), sonicMilli(585))
	deferrals := logEvents(r.printed(second), settleDeferredMessage)
	require.NotEmpty(t, deferrals, "the second miner leaves the settlement to the others")
	require.Equal(t, float64(1), deferrals[0][settleRankField], "and waits its rank")
	require.Greater(t, deferredUntil(t, r.printed(second)), deferredUntil(t, r.printed(first)), "after the first")
	require.Empty(t, logEvents(r.printed(second), settleFallbackMessage), "and never settles")
}

func TestSettlementOfAnotherDigestStaysAFailureOnBothSides(t *testing.T) {
	r := newSettleRace(t, harness.SettlementFallbackLDFlag, "alpha")
	miner := r.miners[0]
	r.holdTransactions(r.project, miner)
	r.serve(miner)
	r.run()
	r.until("the orchestrator sends its accept", r.isHeld(r.project, false))
	r.until("the miner sends its accept", r.isHeld(miner, false))
	job := r.job()
	r.chain.Call(nil, "fake_settleAs", job, settleOtherDigest)
	r.release(miner, r.project)
	require.Equal(t, 1, r.finish(), "a job paid for another result fails the run:\n%s", r.fullLogs())
	require.Contains(t, r.printed(r.project), settleUnpaidText)
	r.until("the miner reports the unpaid result", func() bool { return strings.Contains(r.printed(miner), settleUnpaidText) })
	settled := r.requireSettledBy(job, "miner 1", "orchestrator")
	for _, tx := range settled {
		require.True(t, tx.IsReverted, tx.String())
	}
	require.Equal(t, "0x0", r.funds(miner.wallet).EscrowCredits, "nobody pays the miner")
	for _, node := range r.nodes() {
		require.Empty(t, logEvents(r.printed(node), settleOtherPartyMessage), "another digest is not the other party's settlement")
	}
}

func TestSettlementOrchestratorRetriesARevertedAcceptOfAnOpenJob(t *testing.T) {
	r := newSettleRace(t, harness.BondedPacedLDFlag, "alpha")
	miner := r.miners[0]
	r.chain.Call(nil, "fake_revertNext", settleAccept, r.project.wallet)
	r.serve(miner)
	r.run()
	r.finishInstalled()
	job := r.job()
	settled := r.requireSettledBy(job, "orchestrator", "orchestrator")
	require.True(t, settled[0].IsReverted, "the first accept ran out of gas")
	require.False(t, settled[1].IsReverted, "the orchestrator's retry settles")
	r.requireOnePayout(job)
	output := r.printed(r.project)
	require.NotEmpty(t, logEvents(output, settleClientRetryMessage), "the failure is reported as today:\n%s", output)
	require.Empty(t, logEvents(output, settleOtherPartyMessage), "and not taken for the other party's settlement")
}

func TestSettlementOrchestratorRetriesAnAcceptTheEndpointRejected(t *testing.T) {
	r := newSettleRace(t, harness.BondedPacedLDFlag, "alpha")
	miner := r.miners[0]
	r.chain.Call(nil, "fake_rejectNext", settleAccept, r.project.wallet)
	r.serve(miner)
	r.run()
	r.finishInstalled()
	job := r.job()
	r.requireSettledBy(job, "orchestrator")
	r.requireOnePayout(job)
	output := r.printed(r.project)
	require.NotEmpty(t, logEvents(output, settleClientRetryMessage), "the rejection is reported as today:\n%s", output)
	require.Empty(t, logEvents(output, settleOtherPartyMessage), "and not taken for the other party's settlement")
}

func TestSettlementOfABondedJobInOneBlockHoldsItOnce(t *testing.T) {
	// A release build's delays: the second-ranked miner's turn comes 15 s after the first's, long after the release.
	n := newBondedNetwork(t, bondedNetworkOptions{})
	r := &settleRace{pinnedNetwork: &pinnedNetwork{bondedNetwork: n}, miners: []*bondedNode{n.addMiner("alpha"), n.addMiner("beta")}}
	r.holdTransactions(r.nodes()...)
	r.serve(r.miners...)
	r.run()
	r.until("the orchestrator sends its accept", r.isHeld(r.project, false))
	r.until("a miner sends its accept while the orchestrator's is pending", func() bool {
		return r.isHeld(r.miners[0], false)() || r.isHeld(r.miners[1], false)()
	})
	job := r.job()
	order := r.commitmentOrder(job)
	first, second := r.minerByWallet(order[0]), r.minerByWallet(order[1])
	r.until("the first-ranked miner sends its accept", r.isHeld(first, false))
	mined := r.release(first, r.project, second)
	require.NotEmpty(t, mined)
	r.until("the job is challengeable", n.hasStatus(bondedStatusChallengeable))
	settled := r.settlements(job)
	require.GreaterOrEqual(t, len(settled), 2, "the orchestrator's held accept landed with the miner's")
	applied := 0
	for _, tx := range settled {
		require.Equal(t, mined[0].Block, tx.Block, "no settlement after the colliding block:\n%s", strings.Join(r.describe(settled), "\n"))
		if !tx.IsReverted {
			applied++
		}
	}
	require.Equal(t, 1, applied, "one accept holds the job")
	require.True(t, strings.EqualFold(first.wallet, settled[0].From), "the first-ranked miner's accept holds it")
	n.chain.Call(nil, "fake_rewind", bondedClaimSeconds)
	r.finishInstalled()
	require.Equal(t, bondedStatusAccepted, r.status(job))
	require.Equal(t, 1, n.count("market.finalize"))
	for _, miner := range r.miners {
		require.NotEqual(t, "0x0", n.funds(miner.wallet).EscrowCredits, "each miner is paid its share")
	}
	output := r.printed(r.project)
	require.Len(t, logEvents(output, settleOtherPartyMessage), 1, "the orchestrator's reverted accept is the miner's settlement:\n%s", output)
	requireNoWarningAbout(t, output, settled[1].Hash)
}

func (r *settleRace) logQueries() int {
	var count int
	r.chain.Call(&count, "fake_logQueries")
	return count
}

func TestSettlementWithTheChainClockBehindTheMinersStillLeavesItToTheOrchestrator(t *testing.T) {
	r := newSettleRace(t, harness.BondedPacedLDFlag, "alpha")
	miner := r.miners[0]
	// Every block the chain mines from now on is stamped a minute behind the nodes' clocks, more than the fallback.
	r.chain.Call(nil, "fake_setClockBehind", settleSkewSeconds)
	r.holdTransactions(r.project, miner)
	r.serve(miner)
	r.run()
	r.until("the orchestrator sends its accept", r.isHeld(r.project, false))
	r.until("the miner sends an accept or leaves it to the orchestrator", func() bool {
		return r.isHeld(miner, false)() || deferredUntil(t, r.printed(miner)) != 0
	})
	require.False(t, r.isHeld(miner, false)(), "a miner whose clock runs ahead of the chain still waits its delay")
	r.release(r.project)
	r.until("the orchestrator's accept lands", r.hasSettled(r.project))
	r.release(miner)
	r.finishInstalled()
	job := r.job()
	r.requireSettledBy(job, "orchestrator")
	r.requireOnePayout(job)
}

func TestSettlementOfAQuorumAcceptableThroughATimeoutLeavesItToTheOrchestrator(t *testing.T) {
	for _, firstName := range []string{"beta", "gamma"} {
		t.Run(firstName+" first", func(t *testing.T) {
			thirdName := "gamma"
			if firstName == "gamma" {
				thirdName = "beta"
			}
			n := newPinnedNetwork(t, pinnedNetworkOptions{matches: 2, maximum: 3, miners: []string{"alpha", "beta", "gamma"}, binary: harness.BuildVariant(t, harness.BondedPacedLDFlag)})
			silent := n.addPinned("alpha", bondedE2EBadReport)
			first, third := n.addPinned(firstName), n.addPinned(thirdName)
			r := &settleRace{pinnedNetwork: n, miners: []*bondedNode{silent, first, third}}
			matching := r.miners[1:]
			n.chain.Call(nil, "fake_failFrom", settleReveal, silent.wallet)
			r.holdTransactions(r.nodes()...)
			// The third miner can claim only after the project records the initial pair's disagreement.
			r.serve(silent)
			r.serve(first)
			r.run()
			var job string
			r.until("the project records the initial pair's disagreement", func() bool {
				job = r.job()
				if job == "" {
					return false
				}
				for _, tx := range r.transactions() {
					if tx.Method == "market.recordDisagreement" && !tx.IsReverted &&
						strings.EqualFold(tx.From, r.project.wallet) && containsFold(tx.Jobs, job) {
						return true
					}
				}
				return false
			})
			r.serve(third)
			r.until("the matching pair reveals", r.hasRevealed(2))
			const (
				committedPhase = 3
				revealedPhase  = 4
				timedOutPhase  = 5
				// isAcceptable(bytes32,bytes32) and the width of one ABI word in hex.
				isAcceptableSelector = "0x7376cb1a"
				abiWordHexDigits     = 64
			)
			type assignment struct {
				Phase  int
				Digest string
			}
			assignments := func() map[string]assignment {
				var state struct{ Assignments map[string]assignment }
				n.chain.Call(&state, "fake_job", job)
				byWallet := make(map[string]assignment, len(state.Assignments))
				for wallet, slot := range state.Assignments {
					byWallet[strings.ToLower(wallet)] = slot
				}
				return byWallet
			}
			silentWallet := strings.ToLower(silent.wallet)
			firstWallet, secondWallet := strings.ToLower(matching[0].wallet), strings.ToLower(matching[1].wallet)
			beforeTimeout := assignments()
			require.Equal(t, committedPhase, beforeTimeout[silentWallet].Phase, "alpha committed and did not reveal")
			require.Equal(t, revealedPhase, beforeTimeout[firstWallet].Phase)
			require.Equal(t, revealedPhase, beforeTimeout[secondWallet].Phase)
			digest := beforeTimeout[firstWallet].Digest
			require.Equal(t, digest, beforeTimeout[secondWallet].Digest, "the revealed pair matches")
			acceptable := func() string {
				var answer string
				input := isAcceptableSelector + strings.TrimPrefix(job, "0x") + strings.TrimPrefix(digest, "0x")
				n.chain.Call(&answer, "eth_call", map[string]string{"to": bondedMarketAddress, "input": input}, "latest")
				return answer
			}
			require.Equal(t, fmt.Sprintf("0x%0*x", abiWordHexDigits, 0), acceptable(), "the unrevealed assignment still blocks acceptance")
			n.chain.Call(nil, "fake_rewind", settleTimeoutSeconds)
			require.Equal(t, fmt.Sprintf("0x%0*x", abiWordHexDigits, 1), acceptable(), "the timeout makes the quorum acceptable")
			r.until("the orchestrator sends its accept", r.isHeld(r.project, false))
			for _, miner := range matching {
				r.until("each matching miner sends an accept or leaves it to the orchestrator", func() bool {
					return r.isHeld(miner, false)() || deferredUntil(t, r.printed(miner)) != 0
				})
			}
			r.release(r.project)
			r.until("the orchestrator's accept lands", r.hasSettled(r.project))
			r.release(r.miners...)
			r.finishInstalled()
			r.requireSettledBy(job, "orchestrator")
			require.Equal(t, timedOutPhase, assignments()[silentWallet].Phase, "settlement records alpha's timeout")
			var ranked []string
			for _, wallet := range r.commitmentOrder(job) {
				wallet = strings.ToLower(wallet)
				if wallet != silentWallet {
					ranked = append(ranked, wallet)
				}
			}
			require.ElementsMatch(t, []string{firstWallet, secondWallet}, ranked)
			require.Equal(t, sonicMilli(715), r.funds(ranked[0]).EscrowCredits)
			require.Equal(t, sonicMilli(585), r.funds(ranked[1]).EscrowCredits)
			require.Equal(t, "0x0", r.funds(silent.wallet).EscrowCredits, "the silent miner is paid nothing")
		})
	}
}

// settleFallbackSeconds is the fallback delay of a SettlementFallbackLDFlag build in whole seconds.
func settleFallbackSeconds(t *testing.T) int64 {
	fallback, err := time.ParseDuration(harness.SettlementFallback)
	require.NoError(t, err)
	return int64(fallback / time.Second)
}
