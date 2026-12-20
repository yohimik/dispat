//go:build !tinygo

package sonictest

import (
	"errors"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

// The ReputationHistory library's constants (contracts/sonic/src/DispatMiners.sol lines 7-18).
const (
	maximumScorePoints     = 100
	singlePeerLimitPoints  = 20
	establishedLimitPoints = 50
	establishedPeerCount   = 2
	trustedPeerCount       = 5
	dailyPeerLimitPoints   = 5
	timeoutPenaltyPoints   = 2
	maximumTaskPoints      = 3
	daySeconds             = 86400
)

var scoreUnitWei = big.NewInt(1e18)

// peer is ReputationHistory.Peer; at is the time it last earned points, so a rewind moves its day with the chain.
type peer struct {
	at     uint64
	points uint8
}

// history is ReputationHistory.Account: one role's score of one address.
type history struct {
	stats     bindings.ReputationHistoryStats
	peers     map[common.Address]*peer
	completed map[common.Hash]bool
	penalized map[common.Hash]bool
}

// reputation is DispatReputation: a miner role and a client role per address, and each client's activity.
type reputation struct {
	miners, clients map[common.Address]*history
	activity        map[common.Address]*bindings.ClientActivityOutput
	funded          map[common.Hash]bool
	cancelled       map[common.Hash]bool
}

func newReputation() reputation {
	return reputation{miners: map[common.Address]*history{}, clients: map[common.Address]*history{},
		activity: map[common.Address]*bindings.ClientActivityOutput{}, funded: map[common.Hash]bool{}, cancelled: map[common.Hash]bool{}}
}

func historyOf(accounts map[common.Address]*history, address common.Address) *history {
	if accounts[address] == nil {
		accounts[address] = &history{peers: map[common.Address]*peer{}, completed: map[common.Hash]bool{}, penalized: map[common.Hash]bool{}}
	}
	return accounts[address]
}

func (r *reputation) activityOf(client common.Address) *bindings.ClientActivityOutput {
	if r.activity[client] == nil {
		r.activity[client] = &bindings.ClientActivityOutput{}
	}
	return r.activity[client]
}

// taskPoints is ReputationHistory.taskPoints: one point per whole S of the settled reward, at most three.
func taskPoints(rewardWei *big.Int) uint8 {
	points := new(big.Int).Div(rewardWei, scoreUnitWei)
	if points.Cmp(big.NewInt(maximumTaskPoints)) >= 0 {
		return maximumTaskPoints
	}
	return uint8(points.Uint64())
}

func scoreLimit(distinctPeers uint64) uint8 {
	switch {
	case distinctPeers < establishedPeerCount:
		return singlePeerLimitPoints
	case distinctPeers < trustedPeerCount:
		return establishedLimitPoints
	}
	return maximumScorePoints
}

// recordCompletion is ReputationHistory.recordCompletion (DispatMiners.sol lines 47-68): a task scores once per
// group, at most five points per counterparty and day, up to the limit its distinct counterparties allow.
func (h *history) recordCompletion(group common.Hash, counterparty common.Address, points uint8, now uint64) bool {
	if points == 0 || h.completed[group] {
		return false
	}
	h.completed[group] = true
	h.stats.CompletedTasks++
	p := h.peers[counterparty]
	if p == nil {
		p = &peer{}
		h.peers[counterparty] = p
	}
	if p.points == 0 {
		h.stats.DistinctPeers++
	}
	if p.at/daySeconds != now/daySeconds {
		p.points = 0
	}
	p.at = now
	earned := min(points, dailyPeerLimitPoints-p.points)
	p.points += earned
	if limit := scoreLimit(h.stats.DistinctPeers); h.stats.Score < limit {
		h.stats.Score = uint8(min(int(h.stats.Score)+int(earned), int(limit)))
	}
	return true
}

// recordTimeout is ReputationHistory.recordTimeout (DispatMiners.sol lines 76-83): two points once per job.
func (h *history) recordTimeout(job common.Hash) bool {
	if h.penalized[job] {
		return false
	}
	h.penalized[job] = true
	h.stats.TimedOutAssignments++
	h.stats.Score -= min(h.stats.Score, timeoutPenaltyPoints)
	return true
}

// success is DispatReputation.success: the miner and the client each score the task.
func (n *Node) success(group common.Hash, client, miner common.Address, rewardWei *big.Int) {
	points := taskPoints(rewardWei)
	r := &n.reputation
	if historyOf(r.miners, miner).recordCompletion(group, client, points, n.now()) {
		n.emit(ReputationAddress, "MinerCompleted", [32]byte(group), miner, client, historyOf(r.miners, miner).stats.Score)
	}
	if historyOf(r.clients, client).recordCompletion(group, miner, points, n.now()) {
		n.emit(ReputationAddress, "ClientCompleted", [32]byte(group), client, miner, historyOf(r.clients, client).stats.Score)
	}
}

// timeout is DispatReputation.timeout: a missed deadline or an outvoted result costs the miner two points.
func (n *Node) timeout(job common.Hash, client, miner common.Address) {
	if h := historyOf(n.reputation.miners, miner); h.recordTimeout(job) {
		n.emit(ReputationAddress, "MinerTimedOut", [32]byte(job), miner, client, h.stats.Score)
	}
}

// clientTimeout is DispatReputation.clientTimeout: a refuted disagreement costs the client two points.
func (n *Node) clientTimeout(job common.Hash, client common.Address) {
	if h := historyOf(n.reputation.clients, client); h.recordTimeout(job) {
		n.emit(ReputationAddress, "ClientTimedOut", [32]byte(job), client, h.stats.Score)
	}
}

// disputed is DispatReputation.disputed: the miner pays a timeout and the client's disputes count publicly.
func (n *Node) disputed(job common.Hash, client, miner common.Address) {
	n.timeout(job, client, miner)
	n.reputation.activityOf(client).Disputes++
	n.emit(ReputationAddress, "ClientDisputed", [32]byte(job), client)
}

// recordFunding is DispatProjects.recordFunding: a job counts as funded once, never after its cancellation.
func (n *Node) recordFunding(job common.Hash, client common.Address) {
	r := &n.reputation
	if r.funded[job] || r.cancelled[job] {
		return
	}
	r.funded[job] = true
	r.activityOf(client).FundedJobs++
	n.emit(ReputationAddress, "ClientFunded", [32]byte(job), client)
}

// recordCancellation is DispatProjects.recordCancellation.
func (n *Node) recordCancellation(job common.Hash, client common.Address) {
	r := &n.reputation
	if r.cancelled[job] {
		return
	}
	r.cancelled[job] = true
	r.activityOf(client).CancelledJobs++
	n.emit(ReputationAddress, "ClientCancelled", [32]byte(job), client)
}

// minerScore is DispatMiners.minerScore.
func (n *Node) minerScore(miner common.Address) uint8 {
	return historyOf(n.reputation.miners, miner).stats.Score
}

func (n *Node) readReputation(c call) ([]any, error) {
	r := &n.reputation
	switch c.name {
	case "marketplace":
		return []any{n.wiring[wiringReputationMarket]}, nil
	case "minerScore":
		return []any{n.minerScore(c.args[0].(common.Address))}, nil
	case "clientScore":
		return []any{historyOf(r.clients, c.args[0].(common.Address)).stats.Score}, nil
	case "minerHistory":
		return []any{historyOf(r.miners, c.args[0].(common.Address)).stats}, nil
	case "clientHistory":
		return []any{historyOf(r.clients, c.args[0].(common.Address)).stats}, nil
	case "clientActivity":
		activity := r.activityOf(c.args[0].(common.Address))
		return []any{activity.FundedJobs, activity.CancelledJobs, activity.Disputes}, nil
	}
	return nil, errors.New(unknownCallError + " " + c.name)
}

// rewind moves the reputation's recorded times into the past with the chain's.
func (r *reputation) rewind(back func(*uint64)) {
	for _, accounts := range []map[common.Address]*history{r.miners, r.clients} {
		for _, h := range accounts {
			for _, p := range h.peers {
				back(&p.at)
			}
		}
	}
}
