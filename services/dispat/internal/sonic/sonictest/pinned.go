//go:build !tinygo

package sonictest

import (
	"math/big"

	"github.com/ethereum/go-ethereum/common"
)

const (
	// disputeSeconds is DispatMarketplace.DISPUTE_SECONDS.
	disputeSeconds = 7 * 86400
	// maximumBatchSize is DispatMarketplace.MAXIMUM_BATCH_SIZE.
	maximumBatchSize = 32
	noCredit         = "NoCredit()"
)

// prepareAccept is DispatMarketplace.accept (lines 419-428): anyone settles a disclosed quorum once every other
// confirmed miner disclosed or is past its window; a pinned quorum is paid, a bonded one held.
func (n *Node) prepareAccept(id common.Hash, job *Job, digest common.Hash, now uint64) (func(), error) {
	if err := job.requireOpen(now); err != nil {
		return nil, err
	}
	if digest == (common.Hash{}) {
		return nil, reverted(invalidResult)
	}
	ranked := job.matching(digest)
	if len(ranked) < int(job.Spec.Matches) {
		return nil, reverted(notReady)
	}
	if err := job.canSettleTimeouts(now); err != nil {
		return nil, err
	}
	return func() {
		n.settleTimeouts(id, job)
		if job.Spec.Bonded {
			n.hold(id, job, digest, now)
			return
		}
		n.pay(id, job, digest, ranked)
	}, nil
}

// prepareAcceptJobs is DispatMarketplace.acceptJobs (lines 561-566): one to 32 acceptances that all succeed or
// none does.
func (n *Node) prepareAcceptJobs(c call) (func(), error) {
	ids, digests := c.args[0].([][32]byte), c.args[1].([][32]byte)
	if len(ids) == 0 || len(ids) > maximumBatchSize || len(ids) != len(digests) {
		return nil, reverted(invalidJob)
	}
	seen := map[common.Hash]bool{}
	var steps []func()
	for i, raw := range ids {
		id := common.Hash(raw)
		job := n.jobs[id]
		if job == nil || seen[id] {
			// A job accepted earlier in the batch is no longer open.
			return nil, reverted(invalidJob)
		}
		seen[id] = true
		step, err := n.prepareAccept(id, job, digests[i], n.now())
		if err != nil {
			return nil, err
		}
		steps = append(steps, step)
	}
	return func() {
		for _, step := range steps {
			step()
		}
	}, nil
}

// preparePinned handles the client's steps of a pinned job: a recorded disagreement, a dispute of a paid miner,
// an excused failure and a sponsor's withdrawal.
func (n *Node) preparePinned(c call, id common.Hash, job *Job, now uint64) (func(), error) {
	switch c.name {
	case "recordDisagreement":
		return n.prepareDisagreement(c, id, job, now)
	case "dispute":
		return n.prepareDispute(c, id, job, now)
	case "excuseFailure":
		return n.prepareExcuse(c, id, job, now)
	}
	return n.prepareWithdrawFunding(c, id, job, now)
}

// prepareDisagreement is DispatMarketplace.recordDisagreement (lines 349-359): with a full quorum committed and
// admission still open, the client opens the slot beyond the quorum.
func (n *Node) prepareDisagreement(c call, id common.Hash, job *Job, now uint64) (func(), error) {
	if err := job.requireOpen(now); err != nil {
		return nil, err
	}
	if job.Client != c.from {
		return nil, reverted(unauthorized)
	}
	quorum := int(job.Spec.Matches)
	if job.Closed || job.Disagreement || job.Spec.Matches == job.Spec.MaximumMiners || len(job.Active) != quorum || len(job.Miners) != quorum {
		return nil, reverted(notReady)
	}
	return func() {
		job.Disagreement = true
		n.emit(MarketAddress, "DisagreementRecorded", [32]byte(id))
	}, nil
}

// prepareDispute is DispatMarketplace.dispute (lines 601-614): within seven days of a pinned payout the client
// disputes a paid miner once; no money moves, the miner loses two points and the client's disputes count.
func (n *Node) prepareDispute(c call, id common.Hash, job *Job, now uint64) (func(), error) {
	miner, evidence := c.args[1].(common.Address), common.Hash(c.args[2].([32]byte))
	if job.Client != c.from {
		return nil, reverted(unauthorized)
	}
	if job.Spec.Bonded || job.Status != StatusAccepted || now >= job.SettledAt+disputeSeconds {
		return nil, reverted(notReady)
	}
	if evidence == (common.Hash{}) || job.assignment(miner).Digest != common.Hash(job.Result) {
		return nil, reverted(invalidResult)
	}
	if job.Disputed[miner] {
		return nil, reverted(invalidAssignment)
	}
	return func() {
		job.Disputed[miner] = true
		n.disputed(id, job.Client, miner)
		n.emit(MarketAddress, "ResultDisputed", [32]byte(id), miner, [32]byte(evidence))
	}, nil
}

// prepareExcuse is DispatMarketplace.excuseFailure (lines 629-641): the client lets a miner that reported a
// failure leave its slot without payment or penalty, at any time before the job ends.
func (n *Node) prepareExcuse(c call, id common.Hash, job *Job, now uint64) (func(), error) {
	miner := c.args[1].(common.Address)
	if err := job.requireOpen(now); err != nil {
		return nil, err
	}
	if job.Client != c.from {
		return nil, reverted(unauthorized)
	}
	if job.assignment(miner).Phase != AssignmentFailed {
		return nil, reverted(invalidAssignment)
	}
	for index, active := range job.Active {
		if active != miner {
			continue
		}
		return func() {
			job.removeActive(index)
			n.emit(MarketAddress, "FailureExcused", [32]byte(id), miner)
		}, nil
	}
	return nil, reverted(invalidAssignment)
}

// prepareWithdrawFunding is DispatMarketplace.withdrawFunding (lines 644-648) with DispatEscrow.release: a sponsor
// takes its deposit back while no miner holds a confirmed slot; a bonded job left unfunded releases its reservation.
func (n *Node) prepareWithdrawFunding(c call, id common.Hash, job *Job, now uint64) (func(), error) {
	if err := job.requireOpen(now); err != nil {
		return nil, err
	}
	if len(job.Active) != 0 {
		return nil, reverted(notReady)
	}
	if job.PoolState != poolOpen {
		return nil, reverted(invalidJob)
	}
	withdraw, err := n.prepareReturn(job, c.from)
	if err != nil {
		return nil, err
	}
	return func() {
		withdraw()
		if job.Spec.Bonded && !job.isFunded() {
			n.release(id)
		}
	}, nil
}

// prepareReturn is DispatEscrow.returnContribution (lines 117-130): a sponsor's share of what the pool still
// holds, which equals its contribution unless a partial settlement paid part of the pool.
func (n *Node) prepareReturn(job *Job, sponsor common.Address) (func(), error) {
	contribution := job.contribution(sponsor)
	if contribution.Sign() == 0 {
		return nil, reverted(noCredit)
	}
	return func() {
		returned := new(big.Int).Div(new(big.Int).Mul(contribution, job.Balance), job.Contributed)
		delete(job.Contributions, sponsor)
		job.Contributed.Sub(job.Contributed, contribution)
		job.Balance.Sub(job.Balance, returned)
		amount(n.escrowCredits, sponsor).Add(amount(n.escrowCredits, sponsor), returned)
	}, nil
}
