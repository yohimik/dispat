//go:build !tinygo

package sonictest

import (
	"errors"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

type vote struct{ commitment, digest common.Hash }

type juryRound struct {
	bindings.DispatJuryRound
	seats   []bindings.DispatJurySeat
	claimed map[common.Hash]bool
	votes   map[common.Address]*vote
}

func (r *juryRound) digest(juror common.Address) common.Hash {
	if cast := r.votes[juror]; cast != nil {
		return cast.digest
	}
	return common.Hash{}
}

// revealedSeats is DispatJury.revealedSeats: the seats that revealed a digest, NO_INPUTS being none.
func (r *juryRound) revealedSeats() int {
	count := 0
	for _, seat := range r.seats {
		if digest := r.digest(seat.Juror); digest != (common.Hash{}) && digest != noInputs {
			count++
		}
	}
	return count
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

func ticketKey(seed, id common.Hash, round uint8, juror common.Address, ticket *big.Int) common.Hash {
	var word [32]byte
	word[31] = round
	return crypto.Keccak256Hash(seed[:], id[:], word[:], common.LeftPadBytes(juror.Bytes(), 32), common.LeftPadBytes(ticket.Bytes(), 32))
}

func (n *Node) voteCommitment(id common.Hash, round uint8, juror common.Address, digest, salt common.Hash) common.Hash {
	var word [32]byte
	word[31] = round
	return crypto.Keccak256Hash(common.LeftPadBytes(new(big.Int).SetUint64(n.chainID).Bytes(), 32), common.LeftPadBytes(JuryAddress.Bytes(), 32), id[:], word[:],
		common.LeftPadBytes(juror.Bytes(), 32), digest[:], salt[:])
}

func (n *Node) round(id common.Hash, round uint8) *juryRound {
	current := n.cases[id]
	if current == nil || int(round) >= len(current.rounds) || current.rounds[round] == nil {
		return &juryRound{}
	}
	return current.rounds[round]
}

// openCase is DispatJury.open, called by the marketplace.
func (n *Node) openCase(id common.Hash, job *Job, paid [32]byte) {
	job.Status = StatusDisputed
	voting := min(job.Spec.Timeout+juryMarginSeconds, maximumVoting)
	current := &juryCase{DispatJuryCase: bindings.DispatJuryCase{Fee: jurorFee(job), Paid: paid, CreatedBlock: job.CreatedBlock, VotingSeconds: voting}}
	n.cases[id] = current
	n.startRound(id, current, min(n.now(), job.Spec.ExpiresAt+job.Spec.ChallengeWindow))
	n.emit(MarketAddress, "JobDisputed", [32]byte(id), job.Challenger)
}

func (n *Node) startRound(id common.Hash, current *juryCase, openedAt uint64) {
	r := &juryRound{claimed: map[common.Hash]bool{}, votes: map[common.Address]*vote{}}
	r.DrawBlock = n.head + drawDelayBlocks
	r.SeedDeadline = openedAt + seedSeconds
	current.rounds[current.Round] = r
	current.Phase = PhaseSeeding
	n.emit(JuryAddress, "CaseOpened", [32]byte(id), current.Round, r.DrawBlock)
}

func (n *Node) prepareJury(c call) (func(), error) {
	id := common.Hash(c.args[0].([32]byte))
	current := n.cases[id]
	if current == nil {
		return nil, reverted(notReady)
	}
	r := current.rounds[current.Round]
	now, block := n.now(), n.head+1
	switch c.name {
	case "draw":
		return n.prepareDraw(id, current, r, now, block)
	case "claimSeat":
		return n.prepareClaimSeat(c, id, current, r, now)
	case "seatJury":
		if current.Phase != PhaseClaiming || now < r.ClaimEnd {
			return nil, reverted(notReady)
		}
		return func() {
			if len(r.seats) < current.size() {
				n.unseat(id, current, r)
				return
			}
			n.seat(id, current, r)
		}, nil
	case "commitVote":
		return n.prepareCommit(c, id, current, r, now)
	case "revealVote":
		digest, salt := common.Hash(c.args[1].([32]byte)), common.Hash(c.args[2].([32]byte))
		if current.Phase != PhaseVoting || now < r.CommitEnd || now >= r.RevealEnd {
			return nil, reverted(notReady)
		}
		cast := r.votes[c.from]
		if digest == (common.Hash{}) || cast == nil || cast.digest != (common.Hash{}) || cast.commitment != n.voteCommitment(id, current.Round, c.from, digest, salt) {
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
		return func() { n.rule(id, current, r) }, nil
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
			n.startRound(id, current, now)
		}, nil
	case "close":
		if current.Phase != PhaseRuled || now < current.AppealEnd {
			return nil, reverted(notReady)
		}
		return func() { n.finish(id, current, current.FirstHasMajority, current.FirstVerdict) }, nil
	}
	return nil, errors.New(unexpectedMutation + " " + c.name)
}

// prepareDraw is DispatJury.draw: past the seed deadline the round lapses, a block past the hash horizon
// reschedules the draw, otherwise the draw block's hash seeds the round.
func (n *Node) prepareDraw(id common.Hash, current *juryCase, r *juryRound, now, block uint64) (func(), error) {
	if current.Phase != PhaseSeeding {
		return nil, reverted(notReady)
	}
	if now >= r.SeedDeadline {
		return func() { n.lapse(id, current, r) }, nil
	}
	if block <= r.DrawBlock {
		return nil, reverted(notReady)
	}
	if block-r.DrawBlock > blockhashHorizon {
		return func() {
			r.DrawBlock = n.head + drawDelayBlocks
			r.Reschedules++
			n.emit(JuryAddress, "SeedRescheduled", [32]byte(id), current.Round, r.DrawBlock, r.Reschedules)
		}, nil
	}
	return func() {
		r.Seed = crypto.Keccak256Hash(new(big.Int).SetUint64(r.DrawBlock).Bytes())
		r.ClaimEnd = now + claimSeconds
		current.Phase = PhaseClaiming
		n.emit(JuryAddress, "SeedDrawn", [32]byte(id), current.Round, r.Seed, r.ClaimEnd)
	}, nil
}

func (n *Node) lapse(id common.Hash, current *juryCase, r *juryRound) {
	r.IsLapsed = true
	n.emit(JuryAddress, "SeedLapsed", [32]byte(id), current.Round)
	if current.Round == 1 {
		current.IsUpheld = current.FirstIsUpheld
		n.finish(id, current, current.FirstHasMajority, current.FirstVerdict)
		return
	}
	current.IsUpheld = current.Paid != [32]byte{}
	n.finish(id, current, current.IsUpheld, current.Paid)
}

func (n *Node) prepareClaimSeat(c call, id common.Hash, current *juryCase, r *juryRound, now uint64) (func(), error) {
	ticket := c.args[1].(*big.Int)
	if current.Phase != PhaseClaiming || now >= r.ClaimEnd {
		return nil, reverted(notReady)
	}
	// Only a ticket that sat in the first round is barred from the appeal; the wallet's other tickets may sit.
	isAppealBarred := current.Round == 1 && (c.from == current.Appellant || hasSat(current.rounds[0], ticketKey(current.rounds[0].Seed, id, 0, c.from, ticket)))
	if isAppealBarred || n.isParty(n.job(id), c.from) {
		return nil, reverted(unauthorized)
	}
	lock := current.seatLock()
	usable := minimum(n.vault.bondBefore(c.from, current.CreatedBlock), n.vault.lockableBond(c.from))
	claim := crypto.Keccak256Hash(id[:], []byte{current.Round}, c.from.Bytes(), ticket.Bytes())
	if ticket.Cmp(new(big.Int).Div(usable, lock)) >= 0 || r.claimed[claim] {
		return nil, reverted(invalidTicket)
	}
	key := ticketKey(r.Seed, id, current.Round, c.from, ticket)
	isFull := len(r.seats) == current.size()
	if isFull && key.Big().Cmp(new(big.Int).SetBytes(r.seats[len(r.seats)-1].Key[:])) >= 0 {
		return nil, reverted(invalidTicket)
	}
	evicted := new(big.Int)
	if isFull && r.seats[len(r.seats)-1].Juror == c.from {
		evicted.Set(r.seats[len(r.seats)-1].Locked)
	}
	taken, err := n.vault.seatLockable(c.from, evicted, lock)
	if err != nil {
		return nil, err
	}
	return func() {
		r.claimed[claim] = true
		if isFull {
			last := r.seats[len(r.seats)-1]
			n.vault.unlockSeat(last.Juror, last.Locked)
			r.seats = r.seats[:len(r.seats)-1]
		}
		n.vault.lockSeat(c.from, taken)
		n.insertSeat(r, bindings.DispatJurySeat{Juror: c.from, Locked: taken, Key: key})
		n.emit(JuryAddress, "SeatClaimed", [32]byte(id), current.Round, c.from, ticket)
	}, nil
}

func (n *Node) insertSeat(r *juryRound, seat bindings.DispatJurySeat) {
	index := len(r.seats)
	for index > 0 && new(big.Int).SetBytes(r.seats[index-1].Key[:]).Cmp(new(big.Int).SetBytes(seat.Key[:])) > 0 {
		index--
	}
	r.seats = append(r.seats[:index], append([]bindings.DispatJurySeat{seat}, r.seats[index:]...)...)
}

// prepareCommit is DispatJury.commitVote: the first commit after the claim window seats a full jury.
func (n *Node) prepareCommit(c call, id common.Hash, current *juryCase, r *juryRound, now uint64) (func(), error) {
	commitment := common.Hash(c.args[1].([32]byte))
	isSeating := current.Phase == PhaseClaiming && now >= r.ClaimEnd && len(r.seats) == current.size()
	commitEnd := r.CommitEnd
	if isSeating {
		commitEnd = r.ClaimEnd + current.VotingSeconds
	}
	if current.Phase != PhaseVoting && !isSeating || now >= commitEnd {
		return nil, reverted(notReady)
	}
	if !isSeated(r, c.from) || commitment == (common.Hash{}) || r.votes[c.from] != nil {
		return nil, reverted(invalidVote)
	}
	return func() {
		if isSeating {
			n.seat(id, current, r)
		}
		r.votes[c.from] = &vote{commitment: commitment}
		n.emit(JuryAddress, "VoteCommitted", [32]byte(id), current.Round, c.from)
	}, nil
}

func (n *Node) seat(id common.Hash, current *juryCase, r *juryRound) {
	for _, seat := range r.seats {
		n.emit(JuryAddress, "JurorDrawn", [32]byte(id), current.Round, seat.Juror)
	}
	current.Phase = PhaseVoting
	r.CommitEnd = r.ClaimEnd + current.VotingSeconds
	r.RevealEnd = r.CommitEnd + revealSeconds
}

// hasSat is DispatJury.hasSat: whether a seat of the round holds the ticket's key; keys are unique per wallet and
// ticket.
func hasSat(r *juryRound, key common.Hash) bool {
	if r == nil {
		return false
	}
	for _, seat := range r.seats {
		if seat.Key == key {
			return true
		}
	}
	return false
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

func (n *Node) unseat(id common.Hash, current *juryCase, r *juryRound) {
	r.IsUnseated = true
	for _, seat := range r.seats {
		n.vault.unlockSeat(seat.Juror, seat.Locked)
	}
	r.seats = nil
	n.emit(JuryAddress, "JuryUnseated", [32]byte(id), current.Round)
	if current.Round == 1 {
		current.IsUpheld = current.FirstIsUpheld
		n.finish(id, current, current.FirstHasMajority, current.FirstVerdict)
		return
	}
	n.finish(id, current, current.Paid != [32]byte{}, current.Paid)
}

func (n *Node) finish(id common.Hash, current *juryCase, hasMajority bool, digest [32]byte) {
	current.Phase = PhaseFinal
	current.HasMajority = hasMajority
	current.Verdict = digest
	n.emit(JuryAddress, "CaseFinal", [32]byte(id), hasMajority, digest)
}

// rule is DispatJury.rule; the appeal window ends a day after the first round's reveal window, whenever it is ruled.
// An appeal changes the first ruling only by a strict majority for a digest; without one the first ruling stands.
func (n *Node) rule(id common.Hash, current *juryCase, r *juryRound) {
	hasMajority, digest, isUpheld := current.tally(r)
	if current.Round == 1 {
		if strict, _ := current.winner(r); strict == (common.Hash{}) {
			n.emit(JuryAddress, "RoundRuled", [32]byte(id), current.Round, false, [32]byte{})
			current.IsUpheld = current.FirstIsUpheld
			n.finish(id, current, current.FirstHasMajority, current.FirstVerdict)
			return
		}
		n.emit(JuryAddress, "RoundRuled", [32]byte(id), current.Round, hasMajority, digest)
		current.IsUpheld = isUpheld
		n.finish(id, current, hasMajority, digest)
		return
	}
	n.emit(JuryAddress, "RoundRuled", [32]byte(id), current.Round, hasMajority, digest)
	current.IsUpheld = isUpheld
	current.Phase = PhaseRuled
	current.FirstHasMajority, current.FirstVerdict, current.FirstIsUpheld = hasMajority, digest, isUpheld
	current.HasMajority, current.Verdict = hasMajority, digest
	current.AppealEnd = current.rounds[0].RevealEnd + appealSeconds
}

// winner is DispatJury.winner: the digest with a strict majority of the round's seats (never NO_INPUTS), and the
// seats that voted the paid digest or NO_INPUTS.
func (c *juryCase) winner(r *juryRound) (common.Hash, int) {
	paid := common.Hash(c.Paid)
	counts := map[common.Hash]int{}
	upholding := 0
	for _, seat := range r.seats {
		digest := r.digest(seat.Juror)
		if paid != (common.Hash{}) && (digest == paid || digest == noInputs) {
			upholding++
		}
		if digest != (common.Hash{}) && digest != noInputs {
			counts[digest]++
		}
	}
	for digest, count := range counts {
		if 2*count > len(r.seats) {
			return digest, upholding
		}
	}
	return common.Hash{}, upholding
}

func (c *juryCase) tally(r *juryRound) (bool, [32]byte, bool) {
	digest, upholding := c.winner(r)
	if c.Paid == [32]byte{} {
		return digest != (common.Hash{}), digest, false
	}
	if digest != (common.Hash{}) && digest != common.Hash(c.Paid) {
		return true, digest, false
	}
	return true, c.Paid, 2*upholding > len(r.seats)
}

// settleJurors is DispatJury.settleJurors: the job's reservation is released first; the appeal's seats settle by
// its strict winner (none: the no-majority row), the first round's by the appeal's winner when it has one, else by
// its own; then the appellant's bond comes back when the appeal changed the ruling or could not be seated. It
// returns the fees paid to first-round seats, which the challenge bond pays.
func (n *Node) settleJurors(id common.Hash, current *juryCase) *big.Int {
	current.IsSettled = true
	n.release(id)
	appeal := current.rounds[1]
	var appealed common.Hash
	if appeal != nil {
		appealed, _ = current.winner(appeal)
	}
	first, _ := current.winner(current.rounds[0])
	n.settleRound(id, current, appeal, appealed)
	deciding := first
	if appealed != (common.Hash{}) {
		deciding = appealed
	}
	paid := n.settleRound(id, current, current.rounds[0], deciding)
	isChanged := appeal != nil && appeal.IsUnseated || current.HasMajority && (!current.FirstHasMajority || current.Verdict != current.FirstVerdict)
	if current.Appellant != (common.Address{}) && isChanged {
		n.payPot(id, current.Appellant, new(big.Int).Mul(current.Fee, big.NewInt(appealSize)))
	}
	return paid
}

func (n *Node) settleRound(id common.Hash, current *juryCase, r *juryRound, strict common.Hash) *big.Int {
	paid := new(big.Int)
	if r == nil {
		return paid
	}
	for _, seat := range r.seats {
		paid.Add(paid, n.settleSeat(id, current, seat, r.digest(seat.Juror), strict))
	}
	return paid
}

// settleSeat is the seat table: absent seats lose three fees; NO_INPUTS gets its lock back without a fee unless
// another digest than the paid one won; a losing digest loses three fees, or the whole lock if it was the paid one.
// A seat loses at most what it locked.
func (n *Node) settleSeat(id common.Hash, current *juryCase, seat bindings.DispatJurySeat, digest, strict common.Hash) *big.Int {
	lock := seat.Locked
	charge := minimum(new(big.Int).Mul(current.Fee, big.NewInt(absenceMultiple)), lock)
	paid := common.Hash(current.Paid)
	switch {
	case digest == (common.Hash{}):
		n.slashSeat(seat.Juror, lock, charge, id)
	case digest == noInputs && strict != (common.Hash{}) && strict != paid:
		n.slashSeat(seat.Juror, lock, charge, id)
	case digest == noInputs:
		n.vault.unlockSeat(seat.Juror, lock)
	case strict != (common.Hash{}) && digest != strict && digest == paid:
		n.slashSeat(seat.Juror, lock, lock, id)
	case strict != (common.Hash{}) && digest != strict:
		n.slashSeat(seat.Juror, lock, charge, id)
	default:
		n.vault.unlockSeat(seat.Juror, lock)
		return n.payPot(id, seat.Juror, current.Fee)
	}
	return new(big.Int)
}
