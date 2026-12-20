//go:build !tinygo

package mining

import (
	"context"

	"github.com/ethereum/go-ethereum/common"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
)

// The seat table's outcomes, as DispatJury.settleSeat applies them once the case is final.
const (
	seatPaid       = "lock back and one fee"
	seatReturned   = "lock back, no fee"
	seatAbsent     = "absent: lost 3 fees"
	seatLostFees   = "lost 3 fees"
	seatLostLock   = "lost the whole lock (11 fees)"
	absentVoteName = "none"
)

// SeatOutcome is what one seat of a final case earns or loses.
type SeatOutcome struct {
	Round          uint8
	Juror, Vote    string
	Outcome        string
	IsDecidingSeat bool
}

// SeatOutcomes applies the seat table to a final case, round by round (roundVerdicts): a strict majority (never
// NO_INPUTS) pays its voters a fee; without one every digest voter is paid; NO_INPUTS gets its lock back without a fee
// unless another digest than the paid one won; the paid digest's voters lose their lock when another digest
// won, other losing voters and absent seats three fees.
func (d *Desk) SeatOutcomes(ctx context.Context, r CaseReport) ([]SeatOutcome, error) {
	if !r.HasCase || sonic.CasePhase(r.Case.Phase) != sonic.CaseFinal {
		return nil, nil
	}
	client := d.market.client
	hash := r.hash()
	created, err := client.CreatedBlock(ctx, hash)
	if err != nil {
		return nil, err
	}
	votes, err := client.RevealedVotes(ctx, hash, created, r.Head)
	if err != nil {
		return nil, err
	}
	rounds := make([][]string, r.Case.Round+1)
	for round := range rounds {
		if rounds[round], err = client.Seats(ctx, hash, uint8(round)); err != nil {
			return nil, err
		}
	}
	verdicts, deciding := roundVerdicts(rounds, votes)
	var outcomes []SeatOutcome
	for round, seats := range rounds {
		for _, juror := range seats {
			vote := votes[uint8(round)][juror]
			outcomes = append(outcomes, SeatOutcome{Round: uint8(round), Juror: juror, Vote: voteName(vote), Outcome: seatOutcome(vote, verdicts[round], r.Case.Paid),
				IsDecidingSeat: uint8(round) == deciding})
		}
	}
	return outcomes, nil
}

// roundVerdicts is the column DispatJury.settleJurors settles each round's seats by: an appeal's seats by the
// appeal's strict majority, the first round's by the appeal's when it has one and else by their own. deciding is
// the round whose majority stands: an appeal without one leaves the first ruling in force.
func roundVerdicts(rounds [][]string, votes map[uint8]map[string][32]byte) (verdicts [][32]byte, deciding uint8) {
	verdicts = make([][32]byte, len(rounds))
	for round, seats := range rounds {
		verdicts[round] = strictMajority(seats, votes[uint8(round)])
	}
	if len(rounds) > 1 && verdicts[1] != [32]byte{} {
		verdicts[0] = verdicts[1]
		return verdicts, 1
	}
	return verdicts, 0
}

func voteName(vote [32]byte) string {
	switch common.Hash(vote) {
	case common.Hash{}:
		return absentVoteName
	case sonic.NoInputs:
		return NoInputsVote
	}
	return common.Hash(vote).Hex()
}

// strictMajority is DispatJury.winner: a digest other than NO_INPUTS that more than half the seats revealed.
func strictMajority(seats []string, votes map[string][32]byte) [32]byte {
	counts := map[[32]byte]int{}
	for _, juror := range seats {
		vote := votes[juror]
		if vote != [32]byte{} && common.Hash(vote) != sonic.NoInputs {
			counts[vote]++
		}
	}
	for vote, count := range counts {
		if 2*count > len(seats) {
			return vote
		}
	}
	return [32]byte{}
}

func seatOutcome(vote, strict, paid [32]byte) string {
	hasWinner := strict != [32]byte{}
	switch {
	case vote == [32]byte{}:
		return seatAbsent
	case common.Hash(vote) == sonic.NoInputs && hasWinner && strict != paid:
		return seatLostFees
	case common.Hash(vote) == sonic.NoInputs:
		return seatReturned
	case hasWinner && vote != strict && vote == paid:
		return seatLostLock
	case hasWinner && vote != strict:
		return seatLostFees
	}
	return seatPaid
}
