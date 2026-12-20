//go:build !tinygo

package sonictest

import (
	"errors"
	"math/big"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

// Assignment phases, as DispatVerification.Phase orders them.
const (
	AssignmentMissing uint8 = iota
	AssignmentReserved
	AssignmentExecuting
	AssignmentCommitted
	AssignmentRevealed
	AssignmentTimedOut
	AssignmentFailed
)

// Escrow pool states, as DispatEscrow.State orders them.
const (
	poolMissing uint8 = iota
	poolOpen
	poolSettled
	poolCancelled
)

// Assignment is one miner's slot of a job.
type Assignment struct {
	Phase              uint8
	Deadline           uint64
	Commitment, Digest common.Hash
}

// Job is a marketplace job as the fake keeps it, with its verification round and its escrow pool.
type Job struct {
	Spec    bindings.MarketTypesJobSpec
	Client  common.Address
	GroupID common.Hash
	Status  uint8
	Result  [32]byte
	// DisclosedAt starts the challenge window of a challengeable or silenced job.
	DisclosedAt uint64
	// Miners is the commitment order.
	Miners       []common.Address
	Active       []common.Address
	Assignments  map[common.Address]*Assignment
	Closed       bool
	ClosedAt     uint64
	Disagreement bool
	CreatedBlock uint64
	Challenger   common.Address
	Silenced     bool
	// SettledAt starts the dispute window of a paid pinned job; Disputed are the miners its client disputed.
	SettledAt uint64
	Disputed  map[common.Address]bool
	// Locks is each miner's stake locked for the job.
	Locks map[common.Address]*big.Int
	// The escrow pool: its target is the reward.
	Balance, Contributed *big.Int
	PoolState            uint8
	Contributions        map[common.Address]*big.Int
}

func (job *Job) assignment(miner common.Address) *Assignment {
	if job.Assignments == nil {
		job.Assignments = map[common.Address]*Assignment{}
	}
	if job.Assignments[miner] == nil {
		job.Assignments[miner] = &Assignment{}
	}
	return job.Assignments[miner]
}

func (job *Job) isFunded() bool {
	return job.PoolState == poolOpen && job.Balance != nil && job.Balance.Cmp(job.Spec.Reward) == 0
}

func (job *Job) contribution(sponsor common.Address) *big.Int {
	if job.Contributions == nil || job.Contributions[sponsor] == nil {
		return new(big.Int)
	}
	return new(big.Int).Set(job.Contributions[sponsor])
}

func (job *Job) finalization() uint64 {
	if job.Spec.Bonded {
		return job.Spec.DisclosureWindow + acceptanceSeconds
	}
	return disclosureSeconds + acceptanceSeconds
}

func jurorFee(job *Job) *big.Int {
	fee := new(big.Int).Div(new(big.Int).Mul(job.Spec.Reward, big.NewInt(jurorFeeBPS)), big.NewInt(fullBPS))
	if fee.Cmp(minimumJurorFee) <= 0 {
		return new(big.Int).Set(minimumJurorFee)
	}
	return fee
}

func rankShare(job *Job, rank int) *big.Int {
	bps := int64(2500)
	switch {
	case job.Spec.Matches == 2 && rank == 0:
		bps = 5500
	case job.Spec.Matches == 2:
		bps = 4500
	case rank == 0:
		bps = 4000
	case rank == 1:
		bps = 3500
	}
	share := new(big.Int).Div(new(big.Int).Mul(job.Spec.Reward, big.NewInt(netBPS)), big.NewInt(fullBPS))
	return share.Div(share.Mul(share, big.NewInt(bps)), big.NewInt(fullBPS))
}

func stakeFor(job *Job, rank int) *big.Int {
	return new(big.Int).Mul(rankShare(job, rank), big.NewInt(int64(job.Spec.StakeMultiple)))
}

func (n *Node) isParty(job *Job, account common.Address) bool {
	return account == job.Client || account == job.Challenger || job.Assignments[account] != nil && job.Assignments[account].Phase != AssignmentMissing
}

func (n *Node) job(id common.Hash) *Job {
	if job := n.jobs[id]; job != nil {
		return job
	}
	return &Job{Spec: bindings.MarketTypesJobSpec{Reward: new(big.Int)}}
}

// validateSpec is DispatMarketplace.validateSpec.
func validateSpec(spec bindings.MarketTypesJobSpec, now uint64) error {
	invalid := reverted(invalidJob)
	if spec.Run == [32]byte{} || spec.Task == [32]byte{} || spec.Recipe == [32]byte{} || spec.Policy == [32]byte{} {
		return invalid
	}
	if spec.Timeout == 0 || spec.Timeout > maximumTimeoutSeconds || now+spec.Timeout+disclosureSeconds+acceptanceSeconds >= spec.ExpiresAt ||
		spec.ExpiresAt > now+maximumLifetimeSeconds || spec.MinimumReputation > 100 || spec.Attempt > 64 {
		return invalid
	}
	if spec.Reward.Sign() != 0 && spec.Reward.Cmp(big.NewInt(minimumRewardWei)) < 0 || spec.Matches == 0 || spec.Matches > spec.MaximumMiners ||
		spec.MaximumMiners > maximumAssignments || spec.Matches == 1 && spec.MaximumMiners != 1 {
		return invalid
	}
	if !spec.Bonded {
		if spec.StakeMultiple != 0 || spec.ChallengeWindow != 0 || spec.DisclosureWindow != 0 {
			return invalid
		}
		return nil
	}
	if spec.Matches == 1 || spec.MaximumMiners != spec.Matches || spec.MinimumReputation != 0 || spec.Reward.Cmp(minimumBondedReward) < 0 ||
		spec.StakeMultiple < minimumStakeMultiple || spec.Matches == maximumAssignments && spec.StakeMultiple < minimumTrioStakeMultiple ||
		spec.StakeMultiple > maximumStakeMultiple || spec.ChallengeWindow < minimumChallengeSeconds || spec.ChallengeWindow > maximumChallengeSeconds ||
		spec.DisclosureWindow < minimumBondedDisclosure || spec.DisclosureWindow > maximumBondedDisclosure ||
		now+spec.Timeout+spec.DisclosureWindow+acceptanceSeconds >= spec.ExpiresAt {
		return invalid
	}
	return nil
}

// prepareOpen opens one job funded by the call's value.
func (n *Node) prepareOpen(c call) (func(), error) {
	spec := *abi.ConvertType(c.args[0], new(bindings.MarketTypesJobSpec)).(*bindings.MarketTypesJobSpec)
	if spec.Reward == nil || c.value.Cmp(spec.Reward) > 0 {
		return nil, reverted(unfunded)
	}
	open, err := n.prepareJob(c.from, spec, c.value, newOpening())
	if err != nil {
		return nil, err
	}
	return open, nil
}

// prepareBatch is DispatMarketplace.openJobs (lines 135-145): one to 32 jobs, each funded in full by the client, the
// value exactly their rewards.
func (n *Node) prepareBatch(c call) (func(), error) {
	specs := *abi.ConvertType(c.args[0], new([]bindings.MarketTypesJobSpec)).(*[]bindings.MarketTypesJobSpec)
	if len(specs) == 0 || len(specs) > maximumBatchSize {
		return nil, reverted(invalidJob)
	}
	total := new(big.Int)
	opened := newOpening()
	var steps []func()
	for _, spec := range specs {
		if spec.Reward == nil {
			return nil, reverted(invalidJob)
		}
		total.Add(total, spec.Reward)
		if total.Cmp(c.value) > 0 {
			return nil, reverted(unfunded)
		}
		step, err := n.prepareJob(c.from, spec, spec.Reward, opened)
		if err != nil {
			return nil, err
		}
		steps = append(steps, step)
	}
	if total.Cmp(c.value) != 0 {
		return nil, reverted(invalidJob)
	}
	return func() {
		for _, step := range steps {
			step()
		}
	}, nil
}

// opening is what one openJob or openJobs transaction has already written when it opens its next job: the batch's
// own partitions and the juror bond its funded bonded jobs reserved.
type opening struct {
	partitions map[common.Hash]*Job
	reserving  *big.Int
}

func newOpening() *opening {
	return &opening{partitions: map[common.Hash]*Job{}, reserving: new(big.Int)}
}

// prepareJob is DispatMarketplace.open (lines 147-167): the job takes the ID keccak(chain, marketplace, client, spec)
// and must be the next attempt of its partition, whose previous attempt ended without a payout. A job funded in full
// reserves its juror bond at once (DispatMarketplace.reserve).
func (n *Node) prepareJob(client common.Address, spec bindings.MarketTypesJobSpec, deposit *big.Int, opened *opening) (func(), error) {
	if err := validateSpec(spec, n.now()); err != nil {
		return nil, err
	}
	encoded, err := abi.Arguments{{Type: n.contract[MarketAddress].Methods["openJob"].Inputs[0].Type}}.Pack(spec)
	if err != nil {
		return nil, err
	}
	id := crypto.Keccak256Hash(common.BigToHash(new(big.Int).SetUint64(n.chainID)).Bytes(), common.BytesToHash(MarketAddress.Bytes()).Bytes(), common.BytesToHash(client.Bytes()).Bytes(), encoded)
	group := crypto.Keccak256Hash(common.LeftPadBytes(client.Bytes(), 32), spec.Run[:], spec.Task[:])
	partition := crypto.Keccak256Hash(group[:], common.LeftPadBytes(big.NewInt(int64(spec.Partition)).Bytes(), 32))
	prior := opened.partitions[partition]
	if prior == nil {
		prior = n.jobs[n.lastAttempt[partition]]
	}
	priorAttempt, priorStatus := uint8(0), uint8(0)
	if prior != nil {
		priorAttempt, priorStatus = prior.Spec.Attempt, prior.Status
	}
	if priorStatus == StatusOpen || priorStatus == StatusAccepted || spec.Attempt != priorAttempt+1 || n.jobs[id] != nil {
		return nil, reverted(invalidJob)
	}
	job := &Job{Spec: spec, Client: client, Status: StatusOpen, CreatedBlock: n.head + 1, Locks: map[common.Address]*big.Int{},
		GroupID: group, Assignments: map[common.Address]*Assignment{}, Disputed: map[common.Address]bool{},
		Balance: new(big.Int).Set(deposit), Contributed: new(big.Int).Set(deposit), PoolState: poolOpen, Contributions: map[common.Address]*big.Int{client: new(big.Int).Set(deposit)}}
	isFunded := deposit.Cmp(spec.Reward) == 0
	var reservation *big.Int
	if spec.Bonded && isFunded {
		need, err := n.admit(admission{client: client, fee: jurorFee(job), createdBlock: job.CreatedBlock, pending: opened.reserving})
		if err != nil {
			return nil, err
		}
		reservation = need
		opened.reserving.Add(opened.reserving, need)
	}
	opened.partitions[partition] = job
	return func() {
		n.jobs[id] = job
		n.lastAttempt[partition] = id
		if isFunded {
			n.recordJobFunding(id, job)
			n.reserve(id, reservation)
		}
		n.emit(MarketAddress, "JobOpened", [32]byte(id), client, [32]byte(job.GroupID))
	}, nil
}

// recordJobFunding is DispatMarketplace.recordFunding: a funded paid job counts once for its client.
func (n *Node) recordJobFunding(id common.Hash, job *Job) {
	if job.Spec.Reward.Sign() == 0 {
		return
	}
	n.recordFunding(id, job.Client)
}

func (job *Job) requireOpen(now uint64) error {
	if job.Status != StatusOpen || now >= job.Spec.ExpiresAt {
		return reverted(invalidJob)
	}
	return nil
}

func (n *Node) requireAdmission(job *Job, miner common.Address, now uint64) error {
	if err := job.requireOpen(now); err != nil {
		return err
	}
	if job.Closed || len(job.Active) >= int(job.Spec.MaximumMiners) || len(job.Active) >= int(job.Spec.Matches) && !job.Disagreement ||
		now+job.Spec.Timeout+job.finalization() >= job.Spec.ExpiresAt {
		return reverted(notReady)
	}
	isUnstaked := job.Spec.Bonded && amount(n.vault.free, miner).Cmp(stakeFor(job, int(job.Spec.Matches)-1)) < 0
	isUnproven := n.minerScore(miner) < job.Spec.MinimumReputation
	if job.Client == miner || job.contribution(miner).Sign() != 0 || isUnproven || isUnstaked {
		return reverted(ineligible)
	}
	return nil
}

func (job *Job) isDisclosable(now uint64) bool {
	if job.Status != StatusOpen || now >= job.Spec.ExpiresAt-acceptanceSeconds {
		return false
	}
	return job.Closed || len(job.Miners) == int(job.Spec.MaximumMiners) || now >= job.Spec.ExpiresAt-job.finalization()
}

func (job *Job) timeoutAt(a *Assignment) (uint64, error) {
	if a.Phase == AssignmentExecuting || a.Phase == AssignmentFailed {
		return a.Deadline, nil
	}
	if a.Phase != AssignmentCommitted {
		return 0, reverted(invalidAssignment)
	}
	forced := job.Spec.ExpiresAt - acceptanceSeconds
	if !job.Closed {
		return forced, nil
	}
	return min(job.ClosedAt+job.finalization()-acceptanceSeconds, forced), nil
}

func (job *Job) matching(digest common.Hash) []common.Address {
	var ranked []common.Address
	for _, miner := range job.Miners {
		if job.assignment(miner).Digest == digest {
			ranked = append(ranked, miner)
		}
	}
	return ranked
}

func (job *Job) quorumDigest() common.Hash {
	for _, miner := range job.Miners {
		digest := job.assignment(miner).Digest
		if digest != (common.Hash{}) && len(job.matching(digest)) >= int(job.Spec.Matches) {
			return digest
		}
	}
	return common.Hash{}
}

func (job *Job) hasDisagreement() bool {
	var first common.Hash
	for _, miner := range job.Miners {
		digest := job.assignment(miner).Digest
		if digest == (common.Hash{}) {
			continue
		}
		if first == (common.Hash{}) {
			first = digest
		} else if digest != first {
			return true
		}
	}
	return false
}

func (job *Job) isAcceptable(digest common.Hash, now uint64) bool {
	if job.Status != StatusOpen || now >= job.Spec.ExpiresAt || digest == (common.Hash{}) || len(job.matching(digest)) < int(job.Spec.Matches) {
		return false
	}
	for _, miner := range job.Active {
		a := job.assignment(miner)
		due, _ := job.timeoutAt(a)
		if a.Phase != AssignmentRevealed && now < due {
			return false
		}
	}
	return true
}

// canSettleTimeouts reports whether settleTimeouts would revert.
func (job *Job) canSettleTimeouts(now uint64) error {
	for _, miner := range job.Active {
		a := job.assignment(miner)
		if a.Phase == AssignmentRevealed {
			continue
		}
		due, err := job.timeoutAt(a)
		if err != nil {
			return err
		}
		if now < due {
			return reverted(notReady)
		}
	}
	return nil
}

func (n *Node) settleTimeouts(id common.Hash, job *Job) {
	for i := len(job.Active) - 1; i >= 0; i-- {
		if job.assignment(job.Active[i]).Phase != AssignmentRevealed {
			n.removeTimedOut(id, job, i)
		}
	}
}

func (n *Node) removeTimedOut(id common.Hash, job *Job, index int) {
	miner := job.Active[index]
	a := job.assignment(miner)
	if a.Phase == AssignmentCommitted && len(job.Miners) == int(job.Spec.MaximumMiners) {
		n.chargeSilence(id, job, miner)
	}
	a.Phase = AssignmentTimedOut
	job.removeActive(index)
	n.releaseLock(job, miner)
	n.timeout(id, job.Client, miner)
	n.emit(MarketAddress, "AssignmentTimedOut", [32]byte(id), miner)
}

func (job *Job) removeActive(index int) {
	job.Active[index] = job.Active[len(job.Active)-1]
	job.Active = job.Active[:len(job.Active)-1]
}

func (n *Node) chargeSilence(id common.Hash, job *Job, miner common.Address) {
	lock := job.Locks[miner]
	if lock == nil || lock.Sign() == 0 {
		return
	}
	charge := minimum(jurorFee(job), lock)
	job.Locks[miner] = new(big.Int).Sub(lock, charge)
	n.slashStake(miner, charge, id)
	n.burnPot(id)
}

func (n *Node) releaseLock(job *Job, miner common.Address) {
	lock := job.Locks[miner]
	delete(job.Locks, miner)
	n.unlockStake(miner, lock)
}

func grossOf(owed *big.Int) *big.Int {
	return new(big.Int).Div(new(big.Int).Mul(owed, big.NewInt(fullBPS)), big.NewInt(netBPS))
}

// silentCharge is one juror fee plus the disclosers' shares grossed up by the commission, split among the silent
// committers and rounded up, at most the miner's lock.
func silentCharge(job *Job, rank int, owed *big.Int, silent int) *big.Int {
	share := new(big.Int).Add(grossOf(owed), big.NewInt(int64(silent-1)))
	charge := share.Div(share, big.NewInt(int64(silent))).Add(share, jurorFee(job))
	return minimum(charge, stakeFor(job, rank))
}

// silence reports whether endSilence would silence the job: every disclosed digest agrees and a committer stayed
// silent past the disclosure deadline.
func (job *Job) silence(now uint64) (owed *big.Int, silent int, disclosed common.Hash, isSilenced bool) {
	owed = new(big.Int)
	// Silence denies a quorum only when every slot committed.
	if !job.Closed || len(job.Miners) != int(job.Spec.MaximumMiners) {
		return owed, 0, disclosed, false
	}
	deadline := min(job.ClosedAt+job.Spec.DisclosureWindow, job.Spec.ExpiresAt-acceptanceSeconds)
	for rank, miner := range job.Miners {
		a := job.assignment(miner)
		switch {
		case a.Phase == AssignmentRevealed:
			if disclosed != (common.Hash{}) && a.Digest != disclosed {
				return owed, 0, disclosed, false
			}
			disclosed = a.Digest
			owed.Add(owed, rankShare(job, rank))
		case a.Phase == AssignmentCommitted && now >= deadline:
			silent++
		}
	}
	return owed, silent, disclosed, silent != 0 && owed.Sign() != 0
}

// endSilence is DispatBondedSettlement.endSilence: each silent committer pays its charge from its lock, the
// sponsors' escrow is refunded at once and the disclosers' compensation is held until the window ends.
func (n *Node) endSilence(id common.Hash, job *Job, now uint64) bool {
	owed, silent, disclosed, isSilenced := job.silence(now)
	if !isSilenced {
		return false
	}
	for rank, miner := range job.Miners {
		a := job.assignment(miner)
		if a.Phase != AssignmentCommitted {
			continue
		}
		lock := job.Locks[miner]
		if lock == nil {
			lock = new(big.Int)
		}
		charge := silentCharge(job, rank, owed, silent)
		delete(job.Locks, miner)
		n.slashStake(miner, charge, id)
		n.unlockStake(miner, new(big.Int).Sub(lock, charge))
		a.Phase = AssignmentTimedOut
		a.Deadline = 0
	}
	job.Active = nil
	job.Status = StatusSilenced
	job.Result = disclosed
	job.Silenced = true
	job.PoolState = poolCancelled
	job.DisclosedAt = min(now, job.Spec.ExpiresAt-acceptanceSeconds)
	n.emit(MarketAddress, "JobSilenced", [32]byte(id), [32]byte(disclosed), job.DisclosedAt+job.Spec.ChallengeWindow)
	return true
}

// isSilent is a committer the silence charged: endSilence cleared its deadline.
func isSilent(a *Assignment) bool {
	return a.Phase == AssignmentTimedOut && a.Deadline == 0
}

// payHeld is DispatBondedSettlement.payHeld: an upheld silenced result pays the disclosers' shares from the pot
// and the commission on them to the treasury; otherwise the silent committers get back their charge less a fee.
func (n *Node) payHeld(id common.Hash, job *Job, isUpheld bool) {
	owed, silent := new(big.Int), 0
	for rank, miner := range job.Miners {
		a := job.assignment(miner)
		if a.Phase == AssignmentRevealed {
			owed.Add(owed, rankShare(job, rank))
		} else if isSilent(a) {
			silent++
		}
	}
	fee := jurorFee(job)
	for rank, miner := range job.Miners {
		a := job.assignment(miner)
		switch {
		case isUpheld && a.Phase == AssignmentRevealed:
			n.payPot(id, miner, rankShare(job, rank))
			n.releaseLock(job, miner)
		case !isUpheld && isSilent(a):
			if charge := silentCharge(job, rank, owed, silent); charge.Cmp(fee) > 0 {
				n.payPot(id, miner, charge.Sub(charge, fee))
			}
		}
	}
	if isUpheld {
		commission := n.payPot(id, TreasuryAddress, new(big.Int).Sub(grossOf(owed), owed))
		amount(n.vault.credits, TreasuryAddress).Sub(amount(n.vault.credits, TreasuryAddress), commission)
		amount(n.escrowCredits, TreasuryAddress).Add(amount(n.escrowCredits, TreasuryAddress), commission)
	}
}

func (n *Node) hold(id common.Hash, job *Job, digest common.Hash, now uint64) {
	job.Status = StatusChallengeable
	job.Result = digest
	job.DisclosedAt = min(now, job.Spec.ExpiresAt)
	n.emit(MarketAddress, "JobChallengeable", [32]byte(id), [32]byte(digest), job.DisclosedAt+job.Spec.ChallengeWindow)
}

// isRefuted is DispatMarketplace.isRefuted: the first committers all disclosed the paid digest.
func (job *Job) isRefuted(digest common.Hash) bool {
	quorum := int(job.Spec.Matches)
	if len(job.Miners) < quorum {
		return false
	}
	for _, miner := range job.Miners[:quorum] {
		if job.assignment(miner).Digest != digest {
			return false
		}
	}
	return true
}

// pay is DispatMarketplace.pay (lines 535-559): a disagreement the reveals refute pays only the first committers
// and costs the client two points; each paid miner and the client score the task; an outvoted discloser is
// charged a timeout.
func (n *Node) pay(id common.Hash, job *Job, digest common.Hash, ranked []common.Address) {
	if job.Disagreement && job.isRefuted(digest) {
		ranked = ranked[:job.Spec.Matches]
		n.clientTimeout(id, job.Client)
		n.emit(MarketAddress, "DisagreementRefuted", [32]byte(id))
	}
	job.SettledAt = n.now()
	job.Status = StatusAccepted
	job.Result = digest
	n.settleShares(job, ranked, len(ranked))
	for _, miner := range ranked {
		n.success(job.GroupID, job.Client, miner, job.Spec.Reward)
	}
	for _, miner := range job.Active {
		if job.assignment(miner).Digest == digest {
			continue
		}
		n.timeout(id, job.Client, miner)
		n.emit(MarketAddress, "ResultOutvoted", [32]byte(id), miner)
	}
	n.emit(MarketAddress, "JobAccepted", [32]byte(id), [32]byte(digest))
}

func share(wei *big.Int, bps int64) *big.Int {
	whole := new(big.Int).Div(wei, big.NewInt(fullBPS))
	part := new(big.Int).Mod(wei, big.NewInt(fullBPS))
	whole.Mul(whole, big.NewInt(bps))
	return whole.Add(whole, part.Div(part.Mul(part, big.NewInt(bps)), big.NewInt(fullBPS)))
}

// settleShares is DispatEscrow.settleShares: the commission to the treasury and each ranked miner's share, the
// shares of unfilled slots and their commission refunded to the sponsors.
func (n *Node) settleShares(job *Job, ranked []common.Address, slots int) {
	pool := new(big.Int).Set(job.Balance)
	commission, remainder := n.commissionFor(job.GroupID, pool)
	net := new(big.Int).Sub(pool, commission)
	amounts := []*big.Int{new(big.Int).Set(net), new(big.Int), new(big.Int)}
	switch slots {
	case 2:
		amounts[1] = share(net, 4500)
	case 3:
		amounts[1], amounts[2] = share(net, 3500), share(net, 2500)
	}
	amounts[0].Sub(amounts[0], amounts[1]).Sub(amounts[0], amounts[2])
	unfilled := new(big.Int)
	for i := range slots {
		if i >= len(ranked) {
			unfilled.Add(unfilled, amounts[i])
			continue
		}
		amount(n.escrowCredits, ranked[i]).Add(amount(n.escrowCredits, ranked[i]), amounts[i])
	}
	if unfilled.Sign() == 0 {
		n.commissionRemainder[job.GroupID] = remainder
	} else {
		paid := new(big.Int).Sub(net, unfilled)
		commission.Div(commission.Mul(commission, paid), net)
	}
	amount(n.escrowCredits, TreasuryAddress).Add(amount(n.escrowCredits, TreasuryAddress), commission)
	job.Balance = pool.Sub(pool, commission).Sub(pool, new(big.Int).Sub(net, unfilled))
	job.PoolState = poolSettled
	if job.Balance.Sign() != 0 {
		job.PoolState = poolCancelled
	}
}

// commissionFor is DispatEscrow.commissionFor (lines 168-172): the sub-wei fraction of each settled job's
// commission carries to the next settlement of the same task group, so splitting a task never lowers its fee.
func (n *Node) commissionFor(group common.Hash, wei *big.Int) (commission, remainder *big.Int) {
	carried := n.commissionRemainder[group]
	if carried == nil {
		carried = new(big.Int)
	}
	fraction := new(big.Int).Mod(wei, big.NewInt(fullBPS))
	fraction.Mul(fraction, big.NewInt(commissionBPS)).Add(fraction, carried)
	commission = new(big.Int).Div(wei, big.NewInt(fullBPS))
	commission.Mul(commission, big.NewInt(commissionBPS)).Add(commission, new(big.Int).Div(fraction, big.NewInt(fullBPS)))
	return commission, fraction.Mod(fraction, big.NewInt(fullBPS))
}

// chargeMiners is DispatBondedSettlement.chargeMiners: a conviction takes a losing miner's whole lock, a neutral
// escalation splits one fee per seat of the first round among the miners who disclosed.
func (n *Node) chargeMiners(id common.Hash, job *Job, isEscalation, hasMajority bool, verdict common.Hash, fees *big.Int) {
	disclosed := 0
	for _, miner := range job.Miners {
		if job.assignment(miner).Digest != (common.Hash{}) {
			disclosed++
		}
	}
	charge := new(big.Int)
	if isEscalation && !hasMajority && disclosed != 0 {
		charge.Div(fees, big.NewInt(int64(disclosed)))
	}
	for _, miner := range job.Miners {
		lock := job.Locks[miner]
		if lock == nil || lock.Sign() == 0 {
			continue
		}
		digest := job.assignment(miner).Digest
		slashed := new(big.Int)
		switch {
		case hasMajority && digest != verdict:
			slashed.Set(lock)
		case digest != (common.Hash{}):
			slashed = minimum(new(big.Int).Set(charge), lock)
		}
		delete(job.Locks, miner)
		n.slashStake(miner, slashed, id)
		n.unlockStake(miner, new(big.Int).Sub(lock, slashed))
	}
}

// resolve is DispatBondedSettlement.resolve.
func (n *Node) resolve(id common.Hash, job *Job, current *juryCase) {
	verdict := common.Hash(current.Verdict)
	fee := jurorFee(job)
	seated := int64(len(current.rounds[0].seats))
	n.chargeMiners(id, job, job.Challenger == (common.Address{}), current.HasMajority, verdict, new(big.Int).Mul(fee, big.NewInt(seated)))
	if job.Silenced {
		n.payHeld(id, job, verdict == common.Hash(job.Result))
	}
	feesPaid := n.settleJurors(id, current)
	if job.Challenger != (common.Address{}) {
		n.payChallenger(id, job, current, feesPaid)
	}
	var winners []common.Address
	if current.HasMajority && !job.Silenced {
		winners = job.matching(verdict)
	}
	switch {
	case job.Silenced:
		job.Status = StatusExpired
		n.emit(MarketAddress, "JobExpired", [32]byte(id))
	case len(winners) != 0:
		job.Status = StatusAccepted
		job.Result = verdict
		n.settleShares(job, winners, int(job.Spec.Matches))
		n.emit(MarketAddress, "JobAccepted", [32]byte(id), [32]byte(verdict))
	default:
		job.Status = StatusCancelled
		job.PoolState = poolCancelled
		n.emit(MarketAddress, "JobCancelled", [32]byte(id))
	}
	n.burnPot(id)
}

func (n *Node) payChallenger(id common.Hash, job *Job, current *juryCase, feesPaid *big.Int) {
	bond := new(big.Int).Mul(jurorFee(job), big.NewInt(jurySize))
	isSponsor := job.Challenger == job.Client || job.contribution(job.Challenger).Sign() != 0
	switch {
	case current.Verdict != job.Result && isSponsor:
		n.payPot(id, job.Challenger, bond)
	case current.Verdict != job.Result:
		n.payPot(id, job.Challenger, bond.Mul(bond, big.NewInt(2)))
	case current.rounds[0].IsUnseated:
		n.payPot(id, job.Challenger, bond)
	case !current.IsUpheld && bond.Cmp(feesPaid) > 0:
		n.payPot(id, job.Challenger, bond.Sub(bond, feesPaid))
	}
}

func (n *Node) prepareMarket(c call) (func(), error) {
	switch c.name {
	case "openJob":
		return n.prepareOpen(c)
	case "openJobs":
		return n.prepareBatch(c)
	case "acceptJobs":
		return n.prepareAcceptJobs(c)
	}
	id := common.Hash(c.args[0].([32]byte))
	job := n.jobs[id]
	if job == nil && c.name == "dispute" {
		// DispatMarketplace.dispute reads an empty job, whose client is nobody (line 603).
		return nil, reverted(unauthorized)
	}
	if job == nil {
		return nil, reverted(invalidJob)
	}
	now := n.now()
	switch c.name {
	case "claim", "releaseClaim", "confirm", "commitResult", "reportFailure", "seal", "reveal":
		return n.prepareRound(c, id, job, now)
	case "accept":
		return n.prepareAccept(id, job, common.Hash(c.args[1].([32]byte)), now)
	case "recordDisagreement", "dispute", "excuseFailure", "withdrawFunding":
		return n.preparePinned(c, id, job, now)
	case "challenge":
		return n.prepareChallenge(c, id, job, now)
	case "escalate":
		if err := job.requireOpen(now); err != nil {
			return nil, err
		}
		if !job.Spec.Bonded || !job.isDisclosable(now) {
			return nil, reverted(notReady)
		}
		if _, _, _, isSilenced := job.silence(now); isSilenced {
			return func() { n.endSilence(id, job, now) }, nil
		}
		if err := job.canSettleTimeouts(now); err != nil {
			return nil, err
		}
		if job.quorumDigest() != (common.Hash{}) || !job.hasDisagreement() {
			return nil, reverted(notReady)
		}
		return func() {
			n.settleTimeouts(id, job)
			n.openCase(id, job, [32]byte{})
		}, nil
	case "finalize":
		isHeld := job.Status == StatusChallengeable || job.Status == StatusSilenced
		if !isHeld || now < job.DisclosedAt+job.Spec.ChallengeWindow {
			return nil, reverted(notReady)
		}
		return func() { n.finalize(id, job) }, nil
	case "expire":
		return n.prepareExpire(id, job, now)
	case "timeoutAssignment":
		return n.prepareTimeout(c, id, job, now)
	case "cancel":
		if err := job.requireOpen(now); err != nil {
			return nil, err
		}
		if job.Client != c.from {
			return nil, reverted(unauthorized)
		}
		if len(job.Active) != 0 {
			return nil, reverted(notReady)
		}
		return func() {
			job.Status, job.PoolState = StatusCancelled, poolCancelled
			n.release(id)
			n.recordCancellation(id, job.Client)
			n.emit(MarketAddress, "JobCancelled", [32]byte(id))
		}, nil
	case "resolve":
		current := n.cases[id]
		if job.Status != StatusDisputed || current == nil || current.Phase != PhaseFinal {
			return nil, reverted(notReady)
		}
		return func() { n.resolve(id, job, current) }, nil
	case "announceInputs":
		location := c.args[1].(string)
		if job.Status < StatusChallengeable {
			return nil, reverted(notReady)
		}
		if location == "" {
			return nil, reverted(invalidJob)
		}
		if c.from != job.Client && job.contribution(c.from).Sign() == 0 && job.assignment(c.from).Phase == AssignmentMissing {
			return nil, reverted(unauthorized)
		}
		return func() { n.emit(MarketAddress, "InputsAnnounced", [32]byte(id), c.from, location) }, nil
	}
	return nil, errors.New(unexpectedMutation + " " + c.name)
}

func (n *Node) finalize(id common.Hash, job *Job) {
	n.release(id)
	if job.Status == StatusSilenced {
		n.payHeld(id, job, true)
		n.burnPot(id)
		job.Status = StatusExpired
		n.emit(MarketAddress, "JobExpired", [32]byte(id))
		return
	}
	ranked := job.matching(common.Hash(job.Result))
	for _, miner := range ranked {
		n.releaseLock(job, miner)
	}
	n.pay(id, job, common.Hash(job.Result), ranked)
}

func (n *Node) prepareChallenge(c call, id common.Hash, job *Job, now uint64) (func(), error) {
	isSilenced := job.Status == StatusSilenced
	if job.Status != StatusChallengeable && !isSilenced || now >= job.DisclosedAt+job.Spec.ChallengeWindow {
		return nil, reverted(notReady)
	}
	a := job.assignment(c.from)
	if a.Phase != AssignmentMissing && !(isSilenced && isSilent(a)) {
		return nil, reverted(unauthorized)
	}
	if c.value.Cmp(new(big.Int).Mul(jurorFee(job), big.NewInt(jurySize))) != 0 {
		return nil, reverted(unfunded)
	}
	return func() {
		job.Challenger = c.from
		n.vault.pot(id).Add(n.vault.pot(id), c.value)
		n.openCase(id, job, job.Result)
	}, nil
}

func (n *Node) prepareExpire(id common.Hash, job *Job, now uint64) (func(), error) {
	if job.Status != StatusOpen || now < job.Spec.ExpiresAt {
		return nil, reverted(notReady)
	}
	if _, _, _, isSilenced := job.silence(now); job.Spec.Bonded && isSilenced {
		return func() { n.endSilence(id, job, now) }, nil
	}
	if err := job.canSettleTimeouts(now); err != nil {
		return nil, err
	}
	return func() {
		n.settleTimeouts(id, job)
		digest := job.quorumDigest()
		if job.Spec.Bonded {
			if digest != (common.Hash{}) {
				n.hold(id, job, digest, now)
				return
			}
			if job.hasDisagreement() {
				n.openCase(id, job, [32]byte{})
				return
			}
			for _, miner := range job.Miners {
				n.releaseLock(job, miner)
			}
			n.release(id)
		}
		if digest != (common.Hash{}) {
			n.pay(id, job, digest, job.matching(digest))
			return
		}
		job.Status, job.PoolState = StatusExpired, poolCancelled
		n.emit(MarketAddress, "JobExpired", [32]byte(id))
	}, nil
}

func (n *Node) prepareTimeout(c call, id common.Hash, job *Job, now uint64) (func(), error) {
	miner := c.args[1].(common.Address)
	if err := job.requireOpen(now); err != nil {
		return nil, err
	}
	if _, _, _, isSilenced := job.silence(now); job.Spec.Bonded && isSilenced {
		return func() { n.endSilence(id, job, now) }, nil
	}
	for index, active := range job.Active {
		if active != miner {
			continue
		}
		due, err := job.timeoutAt(job.assignment(miner))
		if err != nil {
			return nil, err
		}
		if now < due {
			return nil, reverted(notReady)
		}
		return func() { n.removeTimedOut(id, job, index) }, nil
	}
	return nil, reverted(invalidAssignment)
}

// prepareRound handles a miner's slot: claim, confirmation, commitment, failure, sealing and disclosure.
func (n *Node) prepareRound(c call, id common.Hash, job *Job, now uint64) (func(), error) {
	a := job.assignment(c.from)
	switch c.name {
	case "claim":
		if err := n.requireAdmission(job, c.from, now); err != nil {
			return nil, err
		}
		if !job.isFunded() {
			return nil, reverted(unfunded)
		}
		if a.Phase != AssignmentMissing && (a.Phase != AssignmentReserved || now < a.Deadline) {
			return nil, reverted(invalidAssignment)
		}
		return func() {
			n.recordJobFunding(id, job)
			a.Phase = AssignmentReserved
			a.Deadline = min(now+reservationSeconds, job.Spec.ExpiresAt-job.finalization()-job.Spec.Timeout)
		}, nil
	case "releaseClaim":
		if a.Phase != AssignmentReserved {
			return nil, reverted(invalidAssignment)
		}
		return func() { delete(job.Assignments, c.from) }, nil
	case "confirm":
		miner := c.args[1].(common.Address)
		if err := n.requireAdmission(job, miner, now); err != nil {
			return nil, err
		}
		reserved := job.assignment(miner)
		if job.Client != c.from {
			return nil, reverted(unauthorized)
		}
		if !job.isFunded() {
			return nil, reverted(unfunded)
		}
		if reserved.Phase != AssignmentReserved || now >= reserved.Deadline {
			return nil, reverted(invalidAssignment)
		}
		return func() {
			job.Active = append(job.Active, miner)
			reserved.Phase = AssignmentExecuting
			reserved.Deadline = now + job.Spec.Timeout
		}, nil
	case "commitResult":
		commitment := common.Hash(c.args[1].([32]byte))
		if a.Phase != AssignmentExecuting || now >= a.Deadline {
			return nil, reverted(invalidAssignment)
		}
		if commitment == (common.Hash{}) {
			return nil, reverted(invalidResult)
		}
		lock := stakeFor(job, len(job.Miners))
		if job.Spec.Bonded && (job.Status != StatusOpen || lock.Sign() == 0 || lock.Cmp(amount(n.vault.free, c.from)) > 0) {
			return nil, reverted(invalidAmount)
		}
		return func() {
			a.Phase, a.Commitment = AssignmentCommitted, commitment
			if job.Spec.Bonded {
				n.lockStake(c.from, lock)
				job.Locks[c.from] = lock
			}
			job.Miners = append(job.Miners, c.from)
		}, nil
	case "reportFailure":
		evidence := common.Hash(c.args[1].([32]byte))
		if err := job.requireOpen(now); err != nil {
			return nil, err
		}
		if a.Phase != AssignmentExecuting || now >= a.Deadline {
			return nil, reverted(invalidAssignment)
		}
		if evidence == (common.Hash{}) {
			return nil, reverted(invalidResult)
		}
		return func() { a.Phase, a.Commitment = AssignmentFailed, evidence }, nil
	case "seal":
		if err := job.requireOpen(now); err != nil {
			return nil, err
		}
		if job.Client != c.from {
			return nil, reverted(unauthorized)
		}
		if len(job.Miners) < int(job.Spec.Matches) || len(job.Active) != len(job.Miners) {
			return nil, reverted(notReady)
		}
		return func() { job.closeAdmission(now) }, nil
	case "reveal":
		digest, salt := common.Hash(c.args[1].([32]byte)), common.Hash(c.args[2].([32]byte))
		if err := job.requireOpen(now); err != nil {
			return nil, err
		}
		if !job.isDisclosable(now) {
			return nil, reverted(notReady)
		}
		if a.Phase != AssignmentCommitted {
			return nil, reverted(invalidAssignment)
		}
		if digest == (common.Hash{}) || salt == (common.Hash{}) || n.computeCommitment(id, c.from, digest, salt) != a.Commitment {
			return nil, reverted(invalidResult)
		}
		return func() {
			job.closeAdmission(now)
			a.Phase, a.Digest = AssignmentRevealed, digest
		}, nil
	}
	return nil, errors.New(unexpectedMutation + " " + c.name)
}

func (job *Job) closeAdmission(now uint64) {
	if job.Closed {
		return
	}
	job.Closed, job.ClosedAt = true, now
}

func (n *Node) computeCommitment(id common.Hash, miner common.Address, digest, salt common.Hash) common.Hash {
	return crypto.Keccak256Hash(common.LeftPadBytes(new(big.Int).SetUint64(n.chainID).Bytes(), 32), common.LeftPadBytes(MarketAddress.Bytes(), 32), id[:],
		common.LeftPadBytes(miner.Bytes(), 32), digest[:], salt[:])
}

func (n *Node) prepareEscrow(c call) (func(), error) {
	switch c.name {
	case "fund":
		// The marketplace reserves a bonded job's juror bond when its funding completes, or refuses the funding.
		job := n.jobs[common.Hash(c.args[0].([32]byte))]
		if job == nil || job.PoolState != poolOpen {
			return nil, reverted(invalidJob)
		}
		missing := new(big.Int).Sub(job.Spec.Reward, job.Balance)
		if c.value.Sign() == 0 || missing.Sign() == 0 {
			return nil, reverted("InvalidFunding()")
		}
		accepted := minimum(new(big.Int).Set(c.value), missing)
		isCompleting := accepted.Cmp(missing) == 0
		var reservation *big.Int
		if isCompleting {
			if err := job.requireOpen(n.now()); err != nil {
				return nil, err
			}
			need, err := n.admitFunded(job)
			if err != nil {
				return nil, err
			}
			reservation = need
		}
		return func() {
			job.Balance.Add(job.Balance, accepted)
			job.Contributed.Add(job.Contributed, accepted)
			if job.Contributions[c.from] == nil {
				job.Contributions[c.from] = new(big.Int)
			}
			job.Contributions[c.from].Add(job.Contributions[c.from], accepted)
			amount(n.escrowCredits, c.from).Add(amount(n.escrowCredits, c.from), new(big.Int).Sub(c.value, accepted))
			if isCompleting {
				n.reserve(common.Hash(c.args[0].([32]byte)), reservation)
			}
		}, nil
	case "refund":
		job := n.jobs[common.Hash(c.args[0].([32]byte))]
		if job == nil || job.PoolState != poolCancelled {
			return nil, reverted(invalidJob)
		}
		return n.prepareReturn(job, c.from)
	case "withdraw":
		recipient := c.args[0].(common.Address)
		credit := amount(n.escrowCredits, c.from)
		if recipient == (common.Address{}) || recipient == EscrowAddress {
			return nil, reverted("InvalidRecipient()")
		}
		if credit.Sign() == 0 {
			return nil, reverted(noCredit)
		}
		return func() {
			n.balance(recipient).Add(n.balance(recipient), credit)
			n.escrowCredits[c.from] = new(big.Int)
		}, nil
	}
	return nil, errors.New(unexpectedMutation + " " + c.name)
}
