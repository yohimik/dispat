//go:build !tinygo

package sonictest

import (
	"errors"
	"math/big"
	"reflect"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

// Job statuses, as DispatMarketplace.Status orders them.
const (
	StatusOpen uint8 = iota + 1
	StatusAccepted
	StatusCancelled
	StatusExpired
	StatusChallengeable
	StatusDisputed
	StatusSilenced
)

// Case phases, as DispatJury.Phase orders them.
const (
	PhaseNone uint8 = iota
	PhaseSeeding
	PhaseClaiming
	PhaseVoting
	PhaseRuled
	PhaseFinal
)

const (
	jurySize           = 5
	appealSize         = 2*jurySize + 1
	maximumDraws       = 3
	drawDelayBlocks    = 5
	claimSeconds       = 3600
	revealSeconds      = 3600
	appealSeconds      = 86400
	maximumVoting      = 86400 + 3600
	juryMarginSeconds  = 86400
	jurorLockMultiple  = 11
	unbondingSeconds   = 21 * 86400
	commissionBPS      = 3500
	jurorFeeBPS        = 500
	fullBPS            = 10000
	netBPS             = fullBPS - commissionBPS
	notReady           = "NotReady()"
	unauthorized       = "Unauthorized()"
	invalidAmount      = "InvalidAmount()"
	invalidTicket      = "InvalidTicket()"
	invalidVote        = "InvalidVote()"
	unfunded           = "Unfunded()"
	unexpectedMutation = "fake Sonic node: unexpected transaction"
)

var (
	minimumJurorFee  = big.NewInt(1e17)
	minimumJurorBond = new(big.Int).Mul(big.NewInt(11), big.NewInt(1e17))
	noInputs         = crypto.Keccak256Hash([]byte("dispat.jury.no-inputs"))
)

// Job is a marketplace job as the fake keeps it.
type Job struct {
	Spec   bindings.MarketTypesJobSpec
	Client common.Address
	Status uint8
	Result [32]byte
	// DisclosedAt starts the challenge window of a challengeable or silenced job.
	DisclosedAt  uint64
	Miners       []common.Address
	CreatedBlock uint64
	Challenger   common.Address
	// Disagrees lets escalate open a case: two disclosed digests differ past the disclosure deadline.
	Disagrees bool
	// Locks is each miner's stake locked for the job.
	Locks map[common.Address]*big.Int
}

type checkpoint struct {
	since uint64
	bond  *big.Int
}

type vault struct {
	free, locked, unbonding, credits, bond, seatLocked map[common.Address]*big.Int
	unbondingAt                                        map[common.Address]*uint64
	history                                            map[common.Address][]checkpoint
	pots                                               map[common.Hash]*big.Int
	burned                                             *big.Int
}

func newVault() vault {
	return vault{free: map[common.Address]*big.Int{}, locked: map[common.Address]*big.Int{}, unbonding: map[common.Address]*big.Int{}, credits: map[common.Address]*big.Int{},
		bond: map[common.Address]*big.Int{}, seatLocked: map[common.Address]*big.Int{}, unbondingAt: map[common.Address]*uint64{}, history: map[common.Address][]checkpoint{},
		pots: map[common.Hash]*big.Int{}, burned: new(big.Int)}
}

func amount(values map[common.Address]*big.Int, account common.Address) *big.Int {
	if values[account] == nil {
		values[account] = new(big.Int)
	}
	return values[account]
}

func (v *vault) pot(id common.Hash) *big.Int {
	if v.pots[id] == nil {
		v.pots[id] = new(big.Int)
	}
	return v.pots[id]
}

func (v *vault) bondBefore(account common.Address, block uint64) *big.Int {
	bond := new(big.Int)
	for _, change := range v.history[account] {
		if change.since < block {
			bond = change.bond
		}
	}
	return new(big.Int).Set(bond)
}

type vote struct{ commitment, digest common.Hash }

type juryRound struct {
	bindings.DispatJuryRound
	seats   []bindings.DispatJurySeat
	claimed map[common.Hash]bool
	votes   map[common.Address]*vote
}

type juryCase struct {
	bindings.DispatJuryCase
	rounds [2]*juryRound
}

func (c *juryCase) size() int {
	if c.Round == 1 {
		return appealSize
	}
	return jurySize
}

func (c *juryCase) seatLock() *big.Int { return new(big.Int).Mul(c.Fee, big.NewInt(jurorLockMultiple)) }

func jurorFee(job *Job) *big.Int {
	fee := new(big.Int).Div(new(big.Int).Mul(job.Spec.Reward, big.NewInt(jurorFeeBPS)), big.NewInt(fullBPS))
	if fee.Cmp(minimumJurorFee) < 0 {
		return new(big.Int).Set(minimumJurorFee)
	}
	return fee
}

func stakeFor(job *Job, rank int64) *big.Int {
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
	share.Div(share.Mul(share, big.NewInt(bps)), big.NewInt(fullBPS))
	return share.Mul(share, big.NewInt(int64(job.Spec.StakeMultiple)))
}

func (n *Node) isParty(job *Job, account common.Address) bool {
	if account == job.Client || account == job.Challenger {
		return true
	}
	for _, miner := range job.Miners {
		if miner == account {
			return true
		}
	}
	return false
}

func ticketKey(seed, id common.Hash, round uint8, juror common.Address, ticket *big.Int) common.Hash {
	var word [32]byte
	word[31] = round
	return crypto.Keccak256Hash(seed[:], id[:], word[:], common.LeftPadBytes(juror.Bytes(), 32), common.LeftPadBytes(ticket.Bytes(), 32))
}

func voteCommitment(id common.Hash, round uint8, juror common.Address, digest, salt common.Hash) common.Hash {
	var word [32]byte
	word[31] = round
	return crypto.Keccak256Hash(common.LeftPadBytes(big.NewInt(ChainID).Bytes(), 32), common.LeftPadBytes(JuryAddress.Bytes(), 32), id[:], word[:],
		common.LeftPadBytes(juror.Bytes(), 32), digest[:], salt[:])
}

func zeroOutputs(outputs abi.Arguments) []any {
	values := make([]any, len(outputs))
	for i, output := range outputs {
		if output.Type.GetType() == reflect.TypeFor[*big.Int]() {
			values[i] = new(big.Int)
			continue
		}
		values[i] = reflect.New(output.Type.GetType()).Elem().Interface()
	}
	return values
}

func (n *Node) job(id common.Hash) *Job {
	if job := n.jobs[id]; job != nil {
		return job
	}
	return &Job{Spec: bindings.MarketTypesJobSpec{Reward: new(big.Int)}}
}

func (n *Node) read(c call) ([]any, error) {
	account := func(i int) common.Address { return c.args[i].(common.Address) }
	id := func() common.Hash { return c.args[0].([32]byte) }
	switch c.to {
	case MarketAddress:
		switch c.name {
		case "escrow":
			return []any{EscrowAddress}, nil
		case "reputation":
			return []any{ReputationAddress}, nil
		case "stake":
			return []any{StakeAddress}, nil
		case "jury":
			return []any{JuryAddress}, nil
		case "COMMISSION_BPS":
			return []any{big.NewInt(commissionBPS)}, nil
		case "getJob":
			job := n.job(id())
			return []any{bindings.DispatMarketplaceJob{Spec: job.Spec, Client: job.Client, Status: job.Status, Result: job.Result}}, nil
		case "disclosedAt":
			return []any{n.job(id()).DisclosedAt}, nil
		case "jurorFee":
			return []any{jurorFee(n.job(id()))}, nil
		case "stakeFor":
			return []any{stakeFor(n.job(id()), c.args[1].(*big.Int).Int64())}, nil
		case "createdBlock":
			return []any{n.job(id()).CreatedBlock}, nil
		case "isParty":
			return []any{n.isParty(n.job(id()), account(1))}, nil
		}
	case StakeAddress:
		v := &n.vault
		switch c.name {
		case "free":
			return []any{new(big.Int).Set(amount(v.free, account(0)))}, nil
		case "locked":
			return []any{new(big.Int).Set(amount(v.locked, account(0)))}, nil
		case "unbonding":
			return []any{new(big.Int).Set(amount(v.unbonding, account(0)))}, nil
		case "credits":
			return []any{new(big.Int).Set(amount(v.credits, account(0)))}, nil
		case "jurorBond":
			return []any{new(big.Int).Set(amount(v.bond, account(0)))}, nil
		case "seatLocked":
			return []any{new(big.Int).Set(amount(v.seatLocked, account(0)))}, nil
		case "unbondingAt":
			if at := v.unbondingAt[account(0)]; at != nil {
				return []any{*at}, nil
			}
			return []any{uint64(0)}, nil
		case "bondBefore":
			return []any{v.bondBefore(account(0), c.args[1].(*big.Int).Uint64())}, nil
		case "MINIMUM_JUROR_BOND":
			return []any{new(big.Int).Set(minimumJurorBond)}, nil
		case "UNBONDING_SECONDS":
			return []any{uint64(unbondingSeconds)}, nil
		}
	case JuryAddress:
		switch c.name {
		case "JURY_SIZE":
			return []any{uint8(jurySize)}, nil
		case "APPEAL_SIZE":
			return []any{uint8(appealSize)}, nil
		case "JUROR_LOCK_MULTIPLE":
			return []any{big.NewInt(jurorLockMultiple)}, nil
		case "NO_INPUTS":
			return []any{[32]byte(noInputs)}, nil
		case "getCase":
			if current := n.cases[id()]; current != nil {
				return []any{current.DispatJuryCase}, nil
			}
			return []any{bindings.DispatJuryCase{Fee: new(big.Int)}}, nil
		case "getRound", "getSeats":
			r := n.round(id(), c.args[1].(uint8))
			if c.name == "getRound" {
				return []any{r.DispatJuryRound}, nil
			}
			return []any{append([]bindings.DispatJurySeat{}, r.seats...)}, nil
		case "voteCommitment":
			return []any{[32]byte(voteCommitment(id(), c.args[1].(uint8), account(2), c.args[3].([32]byte), c.args[4].([32]byte)))}, nil
		case "ticketKey":
			r := n.round(id(), c.args[1].(uint8))
			return []any{[32]byte(ticketKey(r.Seed, id(), c.args[1].(uint8), account(2), c.args[3].(*big.Int)))}, nil
		}
	case EscrowAddress, ReputationAddress:
		if c.name == "COMMISSION_BPS" {
			return []any{big.NewInt(commissionBPS)}, nil
		}
		return zeroOutputs(n.contract[c.to].Methods[c.name].Outputs), nil
	}
	return nil, errors.New(unknownCallError + " " + c.name)
}

func (n *Node) round(id common.Hash, round uint8) *juryRound {
	current := n.cases[id]
	if current == nil || int(round) >= len(current.rounds) || current.rounds[round] == nil {
		return &juryRound{}
	}
	return current.rounds[round]
}

// prepare checks a transaction as the contract would and returns its changes.
func (n *Node) prepare(c call) (func(), error) {
	switch c.to {
	case StakeAddress:
		return n.prepareStake(c)
	case MarketAddress:
		return n.prepareMarket(c)
	case JuryAddress:
		return n.prepareJury(c)
	}
	return nil, errors.New(unexpectedMutation)
}

func (n *Node) prepareStake(c call) (func(), error) {
	v := &n.vault
	free := amount(v.free, c.from)
	switch c.name {
	case "deposit":
		if c.value.Sign() == 0 {
			return nil, reverted(invalidAmount)
		}
		return func() {
			free.Add(free, c.value)
			n.emit(StakeAddress, "Deposited", c.from, c.value)
		}, nil
	case "requestWithdraw":
		requested := c.args[0].(*big.Int)
		if requested.Sign() == 0 || requested.Cmp(free) > 0 {
			return nil, reverted(invalidAmount)
		}
		return func() {
			free.Sub(free, requested)
			amount(v.unbonding, c.from).Add(amount(v.unbonding, c.from), requested)
			at := n.now() + unbondingSeconds
			v.unbondingAt[c.from] = &at
			n.emit(StakeAddress, "WithdrawalRequested", c.from, requested, at)
		}, nil
	case "withdraw":
		recipient := c.args[0].(common.Address)
		matured := new(big.Int)
		if at := v.unbondingAt[c.from]; at != nil && n.now() >= *at {
			matured.Set(amount(v.unbonding, c.from))
		}
		paid := new(big.Int).Add(matured, amount(v.credits, c.from))
		if recipient == (common.Address{}) || paid.Sign() == 0 {
			return nil, reverted(invalidAmount)
		}
		return func() {
			amount(v.unbonding, c.from).Sub(amount(v.unbonding, c.from), matured)
			v.credits[c.from] = new(big.Int)
			n.balance(recipient).Add(n.balance(recipient), paid)
			n.emit(StakeAddress, "Withdrawn", c.from, recipient, paid)
		}, nil
	case "setJurorBond":
		bond := c.args[0].(*big.Int)
		current := amount(v.bond, c.from)
		if bond.Cmp(current) == 0 || bond.Sign() != 0 && bond.Cmp(minimumJurorBond) < 0 || bond.Cmp(amount(v.seatLocked, c.from)) < 0 {
			return nil, reverted(invalidAmount)
		}
		if bond.Cmp(current) > 0 && new(big.Int).Sub(bond, current).Cmp(free) > 0 {
			return nil, reverted(invalidAmount)
		}
		return func() {
			free.Add(free, current).Sub(free, bond)
			v.bond[c.from] = new(big.Int).Set(bond)
			changes := v.history[c.from]
			if len(changes) > 0 && changes[len(changes)-1].since == n.head {
				changes[len(changes)-1].bond = new(big.Int).Set(bond)
			} else {
				v.history[c.from] = append(changes, checkpoint{since: n.head, bond: new(big.Int).Set(bond)})
			}
			n.emit(StakeAddress, "JurorBonded", c.from, bond)
		}, nil
	}
	return nil, errors.New(unexpectedMutation + " " + c.name)
}

func (n *Node) prepareMarket(c call) (func(), error) {
	if c.name == "openJob" {
		return n.prepareOpen(c)
	}
	id := common.Hash(c.args[0].([32]byte))
	job := n.jobs[id]
	if job == nil {
		return nil, reverted("InvalidJob()")
	}
	now := n.now()
	isHeld := job.Status == StatusChallengeable || job.Status == StatusSilenced
	switch c.name {
	case "challenge":
		if !isHeld || now >= job.DisclosedAt+job.Spec.ChallengeWindow {
			return nil, reverted(notReady)
		}
		for _, miner := range job.Miners {
			if miner == c.from && job.Status != StatusSilenced {
				return nil, reverted(unauthorized)
			}
		}
		if c.value.Cmp(new(big.Int).Mul(jurorFee(job), big.NewInt(jurySize))) != 0 {
			return nil, reverted(unfunded)
		}
		return func() {
			job.Challenger = c.from
			n.vault.pot(id).Add(n.vault.pot(id), c.value)
			n.openCase(id, job, job.Result)
		}, nil
	case "escalate":
		if job.Status != StatusOpen || !job.Spec.Bonded || !job.Disagrees {
			return nil, reverted(notReady)
		}
		return func() { n.openCase(id, job, [32]byte{}) }, nil
	case "finalize":
		if !isHeld || now < job.DisclosedAt+job.Spec.ChallengeWindow {
			return nil, reverted(notReady)
		}
		return func() {
			job.Status = StatusAccepted
			n.releaseLocks(job)
		}, nil
	case "expire":
		if job.Status != StatusOpen || now < job.Spec.ExpiresAt {
			return nil, reverted(notReady)
		}
		return func() {
			job.Status = StatusExpired
			n.releaseLocks(job)
		}, nil
	case "resolve":
		current := n.cases[id]
		if job.Status != StatusDisputed || current == nil || current.Phase != PhaseFinal {
			return nil, reverted(notReady)
		}
		return func() { n.resolve(id, job, current) }, nil
	case "announceInputs":
		location := c.args[1].(string)
		if job.Status != StatusChallengeable && job.Status != StatusDisputed {
			return nil, reverted(notReady)
		}
		if location == "" || !n.isParty(job, c.from) || c.from == job.Challenger && c.from != job.Client {
			return nil, reverted(unauthorized)
		}
		return func() { n.emit(MarketAddress, "InputsAnnounced", [32]byte(id), c.from, location) }, nil
	}
	return nil, errors.New(unexpectedMutation + " " + c.name)
}

// prepareOpen opens a funded job under the ID DispatMarketplace derives: keccak(chain, marketplace, client, spec).
func (n *Node) prepareOpen(c call) (func(), error) {
	spec := *abi.ConvertType(c.args[0], new(bindings.MarketTypesJobSpec)).(*bindings.MarketTypesJobSpec)
	if spec.Reward == nil || c.value.Cmp(spec.Reward) != 0 {
		return nil, reverted(unfunded)
	}
	id := crypto.Keccak256Hash(common.BigToHash(big.NewInt(ChainID)).Bytes(), common.BytesToHash(MarketAddress.Bytes()).Bytes(), common.BytesToHash(c.from.Bytes()).Bytes(), c.input[4:])
	if n.jobs[id] != nil {
		return nil, reverted("InvalidJob()")
	}
	return func() {
		n.jobs[id] = &Job{Spec: spec, Client: c.from, Status: StatusOpen, CreatedBlock: n.head, Locks: map[common.Address]*big.Int{}}
	}, nil
}

func (n *Node) releaseLocks(job *Job) {
	for miner, lock := range job.Locks {
		amount(n.vault.locked, miner).Sub(amount(n.vault.locked, miner), lock)
		amount(n.vault.free, miner).Add(amount(n.vault.free, miner), lock)
	}
	job.Locks = nil
}

// resolve ends a disputed job by the final verdict: an upheld digest pays the quorum, a conviction burns the
// quorum's locks and repays the challenger's bond, a neutral escalation refunds the sponsors. Each seat's lock is
// released and every voting seat earns one fee; the fake does not model the slashes of losing seats.
func (n *Node) resolve(id common.Hash, job *Job, current *juryCase) {
	isConvicted := current.Paid != [32]byte{} && current.HasMajority && current.Verdict != current.Paid
	switch {
	case isConvicted:
		job.Status = StatusCancelled
		for miner, lock := range job.Locks {
			amount(n.vault.locked, miner).Sub(amount(n.vault.locked, miner), lock)
			n.vault.burned.Add(n.vault.burned, lock)
		}
		job.Locks = nil
		amount(n.vault.credits, job.Challenger).Add(amount(n.vault.credits, job.Challenger), n.vault.pot(id))
	case current.Paid != [32]byte{}:
		job.Status = StatusAccepted
		n.releaseLocks(job)
	default:
		job.Status = StatusCancelled
		n.releaseLocks(job)
	}
	n.vault.pots[id] = new(big.Int)
	for _, r := range current.rounds {
		if r == nil {
			continue
		}
		for _, seat := range r.seats {
			amount(n.vault.seatLocked, seat.Juror).Sub(amount(n.vault.seatLocked, seat.Juror), current.seatLock())
			if r.votes[seat.Juror] != nil && r.votes[seat.Juror].digest != (common.Hash{}) {
				amount(n.vault.credits, seat.Juror).Add(amount(n.vault.credits, seat.Juror), current.Fee)
			}
		}
	}
	current.IsSettled = true
}

func (n *Node) openCase(id common.Hash, job *Job, paid [32]byte) {
	job.Status = StatusDisputed
	voting := min(job.Spec.Timeout+juryMarginSeconds, maximumVoting)
	current := &juryCase{DispatJuryCase: bindings.DispatJuryCase{Fee: jurorFee(job), Paid: paid, CreatedBlock: job.CreatedBlock, VotingSeconds: voting}}
	n.cases[id] = current
	n.startRound(id, current)
}

func (n *Node) startRound(id common.Hash, current *juryCase) {
	current.rounds[current.Round] = &juryRound{DispatJuryRound: bindings.DispatJuryRound{DrawsLeft: maximumDraws, DrawBlock: n.head + drawDelayBlocks},
		claimed: map[common.Hash]bool{}, votes: map[common.Address]*vote{}}
	current.Phase = PhaseSeeding
}

func (n *Node) prepareJury(c call) (func(), error) {
	id := common.Hash(c.args[0].([32]byte))
	current := n.cases[id]
	if current == nil {
		return nil, reverted(notReady)
	}
	r := current.rounds[current.Round]
	job := n.job(id)
	now, block := n.now(), n.head+1
	switch c.name {
	case "draw":
		if current.Phase != PhaseSeeding || block <= r.DrawBlock {
			return nil, reverted(notReady)
		}
		return func() {
			r.Seed = crypto.Keccak256Hash(new(big.Int).SetUint64(r.DrawBlock).Bytes())
			r.ClaimEnd = now + claimSeconds
			current.Phase = PhaseClaiming
			n.emit(JuryAddress, "SeedDrawn", [32]byte(id), current.Round, r.Seed, r.ClaimEnd)
		}, nil
	case "claimSeat":
		return n.prepareClaim(c, id, current, r, job, now)
	case "seatJury":
		if current.Phase != PhaseClaiming || now < r.ClaimEnd {
			return nil, reverted(notReady)
		}
		return func() {
			if len(r.seats) < current.size() {
				n.unseat(current, r)
				return
			}
			for _, seat := range r.seats {
				n.emit(JuryAddress, "JurorDrawn", [32]byte(id), current.Round, seat.Juror)
			}
			current.Phase = PhaseVoting
			r.CommitEnd = r.ClaimEnd + current.VotingSeconds
			r.RevealEnd = r.CommitEnd + revealSeconds
		}, nil
	case "commitVote":
		commitment := common.Hash(c.args[1].([32]byte))
		if current.Phase != PhaseVoting || now >= r.CommitEnd {
			return nil, reverted(notReady)
		}
		if !isSeated(r, c.from) || commitment == (common.Hash{}) || r.votes[c.from] != nil {
			return nil, reverted(invalidVote)
		}
		return func() { r.votes[c.from] = &vote{commitment: commitment} }, nil
	case "revealVote":
		digest, salt := common.Hash(c.args[1].([32]byte)), common.Hash(c.args[2].([32]byte))
		if current.Phase != PhaseVoting || now < r.CommitEnd || now >= r.RevealEnd {
			return nil, reverted(notReady)
		}
		cast := r.votes[c.from]
		if digest == (common.Hash{}) || cast == nil || cast.digest != (common.Hash{}) || cast.commitment != voteCommitment(id, current.Round, c.from, digest, salt) {
			return nil, reverted(invalidVote)
		}
		return func() {
			cast.digest = digest
			n.emit(JuryAddress, "VoteRevealed", [32]byte(id), current.Round, c.from, [32]byte(digest))
		}, nil
	case "rule":
		if current.Phase != PhaseVoting || now < r.RevealEnd {
			return nil, reverted(notReady)
		}
		return func() { n.rule(current, r, now) }, nil
	case "appeal":
		if current.Phase != PhaseRuled || now >= current.AppealEnd {
			return nil, reverted(notReady)
		}
		if c.value.Cmp(new(big.Int).Mul(current.Fee, big.NewInt(appealSize))) != 0 || isSeated(current.rounds[0], c.from) {
			return nil, reverted(unauthorized)
		}
		return func() {
			current.Appellant = c.from
			current.Round = 1
			current.AppealEnd = now
			n.vault.pot(id).Add(n.vault.pot(id), c.value)
			n.startRound(id, current)
		}, nil
	case "close":
		if current.Phase != PhaseRuled || now < current.AppealEnd {
			return nil, reverted(notReady)
		}
		return func() { finish(current, current.FirstHasMajority, current.FirstVerdict) }, nil
	}
	return nil, errors.New(unexpectedMutation + " " + c.name)
}

func (n *Node) prepareClaim(c call, id common.Hash, current *juryCase, r *juryRound, job *Job, now uint64) (func(), error) {
	ticket := c.args[1].(*big.Int)
	if current.Phase != PhaseClaiming || now >= r.ClaimEnd {
		return nil, reverted(notReady)
	}
	if c.from == current.Appellant && current.Round == 1 || n.isParty(job, c.from) {
		return nil, reverted(unauthorized)
	}
	lock := current.seatLock()
	usable := n.vault.bondBefore(c.from, current.CreatedBlock)
	if bond := amount(n.vault.bond, c.from); bond.Cmp(usable) < 0 {
		usable = new(big.Int).Set(bond)
	}
	claim := crypto.Keccak256Hash(id[:], []byte{current.Round}, c.from.Bytes(), ticket.Bytes())
	if ticket.Cmp(usable.Div(usable, lock)) >= 0 || r.claimed[claim] {
		return nil, reverted(invalidTicket)
	}
	key := ticketKey(r.Seed, id, current.Round, c.from, ticket)
	isFull := len(r.seats) == current.size()
	if isFull && key.Big().Cmp(new(big.Int).SetBytes(r.seats[len(r.seats)-1].Key[:])) >= 0 {
		return nil, reverted(invalidTicket)
	}
	locked := amount(n.vault.seatLocked, c.from)
	if new(big.Int).Sub(amount(n.vault.bond, c.from), locked).Cmp(lock) < 0 {
		return nil, reverted(invalidAmount)
	}
	return func() {
		r.claimed[claim] = true
		if isFull {
			last := r.seats[len(r.seats)-1]
			amount(n.vault.seatLocked, last.Juror).Sub(amount(n.vault.seatLocked, last.Juror), lock)
			r.seats = r.seats[:len(r.seats)-1]
		}
		locked.Add(locked, lock)
		seat := bindings.DispatJurySeat{Juror: c.from, Key: key}
		at := len(r.seats)
		for at > 0 && new(big.Int).SetBytes(r.seats[at-1].Key[:]).Cmp(key.Big()) > 0 {
			at--
		}
		r.seats = append(r.seats[:at], append([]bindings.DispatJurySeat{seat}, r.seats[at:]...)...)
		n.emit(JuryAddress, "SeatClaimed", [32]byte(id), current.Round, c.from, ticket)
	}, nil
}

func isSeated(r *juryRound, juror common.Address) bool {
	if r == nil {
		return false
	}
	for _, seat := range r.seats {
		if seat.Juror == juror {
			return true
		}
	}
	return false
}

func (n *Node) unseat(current *juryCase, r *juryRound) {
	r.IsUnseated = true
	for _, seat := range r.seats {
		amount(n.vault.seatLocked, seat.Juror).Sub(amount(n.vault.seatLocked, seat.Juror), current.seatLock())
	}
	r.seats = nil
	if current.Round == 1 {
		current.IsUpheld = current.FirstIsUpheld
		finish(current, current.FirstHasMajority, current.FirstVerdict)
		return
	}
	finish(current, current.Paid != [32]byte{}, current.Paid)
}

func finish(current *juryCase, hasMajority bool, digest [32]byte) {
	current.Phase = PhaseFinal
	current.HasMajority = hasMajority
	current.Verdict = digest
}

func (n *Node) rule(current *juryCase, r *juryRound, now uint64) {
	hasMajority, digest, isUpheld := tally(current, r)
	current.IsUpheld = isUpheld
	if current.Round == 1 {
		finish(current, hasMajority, digest)
		return
	}
	current.Phase = PhaseRuled
	current.FirstHasMajority, current.FirstVerdict, current.FirstIsUpheld = hasMajority, digest, isUpheld
	current.HasMajority, current.Verdict = hasMajority, digest
	current.AppealEnd = now + appealSeconds
}

// tally is DispatJury.tally: a strict majority of seats for a digest that is neither the paid one nor NO_INPUTS
// convicts; anything else upholds the paid digest.
func tally(current *juryCase, r *juryRound) (bool, [32]byte, bool) {
	paid := common.Hash(current.Paid)
	counts := map[common.Hash]int{}
	upholding := 0
	for _, seat := range r.seats {
		cast := r.votes[seat.Juror]
		if cast == nil || cast.digest == (common.Hash{}) {
			continue
		}
		counts[cast.digest]++
		if paid != (common.Hash{}) && (cast.digest == paid || cast.digest == noInputs) {
			upholding++
		}
	}
	var hasMajority bool
	var digest common.Hash
	for candidate, count := range counts {
		if 2*count > len(r.seats) && candidate != noInputs {
			hasMajority, digest = true, candidate
		}
	}
	if paid == (common.Hash{}) {
		return hasMajority, digest, false
	}
	if hasMajority && digest != paid {
		return true, digest, false
	}
	return true, paid, 2*upholding > len(r.seats)
}
