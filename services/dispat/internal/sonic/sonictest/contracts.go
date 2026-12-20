//go:build !tinygo

package sonictest

import (
	"errors"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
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
	jurySize                 = 5
	appealSize               = 2*jurySize + 1
	drawDelayBlocks          = 5
	blockhashHorizon         = 256
	seedSeconds              = 86400
	poolSeats                = 16
	seatFloorDivisor         = 8
	claimSeconds             = 3600
	revealSeconds            = 3600
	appealSeconds            = 86400
	maximumVoting            = 86400 + 3600
	juryMarginSeconds        = 3600
	jurorLockMultiple        = 11
	absenceMultiple          = 3
	unbondingSeconds         = 21 * 86400
	releaseSeconds           = 15*86400 + 6*3600
	commissionBPS            = 3500
	jurorFeeBPS              = 500
	fullBPS                  = 10000
	netBPS                   = fullBPS - commissionBPS
	reservationSeconds       = 300
	disclosureSeconds        = 60
	acceptanceSeconds        = 60
	maximumTimeoutSeconds    = 86400
	maximumLifetimeSeconds   = 7 * 86400
	minimumRewardWei         = 32
	maximumAssignments       = 3
	minimumStakeMultiple     = 3
	minimumTrioStakeMultiple = 5
	maximumStakeMultiple     = 19
	minimumChallengeSeconds  = 3600
	maximumChallengeSeconds  = 3 * 86400
	minimumBondedDisclosure  = 600
	maximumBondedDisclosure  = 86400
	notReady                 = "NotReady()"
	unauthorized             = "Unauthorized()"
	invalidAmount            = "InvalidAmount()"
	invalidTicket            = "InvalidTicket()"
	invalidVote              = "InvalidVote()"
	invalidJob               = "InvalidJob()"
	invalidResult            = "InvalidResult()"
	invalidAssignment        = "InvalidAssignment()"
	ineligible               = "Ineligible()"
	shallowPool              = "ShallowPool()"
	unfunded                 = "Unfunded()"
	unexpectedMutation       = "fake Sonic node: unexpected transaction"
)

var (
	minimumJurorFee     = big.NewInt(1e17)
	minimumJurorBond    = new(big.Int).Mul(big.NewInt(11), big.NewInt(1e17))
	minimumBondedReward = new(big.Int).Mul(big.NewInt(2), big.NewInt(1e18))
	noInputs            = crypto.Keccak256Hash([]byte("dispat.jury.no-inputs"))
	// juryCode is this build's DispatJury runtime code; the vault pins its hash as DispatStake.JURY_CODE_HASH does.
	juryCode = hexutil.MustDecode(bindings.JuryRuntime)
)

func (n *Node) read(c call) ([]any, error) {
	if values, isAnswered := n.answers[answerKey(c.to, c.name)]; isAnswered {
		return values, nil
	}
	switch c.to {
	case MarketAddress:
		return n.readMarket(c)
	case StakeAddress:
		return n.readStake(c)
	case JuryAddress:
		return n.readJury(c)
	case EscrowAddress:
		return n.readEscrow(c)
	case ReputationAddress:
		return n.readReputation(c)
	}
	return nil, errors.New(unknownCallError + " " + c.name)
}

func (n *Node) readMarket(c call) ([]any, error) {
	account := func(i int) common.Address { return c.args[i].(common.Address) }
	id := func() common.Hash { return c.args[0].([32]byte) }
	now := n.now()
	switch c.name {
	case "escrow":
		return []any{EscrowAddress}, nil
	case "reputation":
		return []any{ReputationAddress}, nil
	case "stake":
		return []any{StakeAddress}, nil
	case "jury":
		return []any{n.wiring[wiringMarketJury]}, nil
	case "MINIMUM_TRIO_STAKE_MULTIPLE":
		return []any{uint8(minimumTrioStakeMultiple)}, nil
	case "getJob":
		job := n.job(id())
		return []any{bindings.DispatMarketplaceJob{Spec: job.Spec, Client: job.Client, GroupId: job.GroupID, Status: job.Status, Result: job.Result}}, nil
	case "getAssignment":
		a := n.job(id()).assignment(account(1))
		return []any{bindings.DispatVerificationAssignment{Phase: a.Phase, Deadline: a.Deadline, Commitment: a.Commitment, Digest: a.Digest}}, nil
	case "getRound":
		job := n.job(id())
		return []any{append([]common.Address{}, job.Active...), append([]common.Address{}, job.Miners...), job.Closed}, nil
	case "computeCommitment":
		return []any{[32]byte(computeCommitment(id(), account(1), c.args[2].([32]byte), c.args[3].([32]byte)))}, nil
	case "isDisclosable":
		return []any{n.job(id()).isDisclosable(now)}, nil
	case "isAcceptable":
		return []any{n.job(id()).isAcceptable(c.args[1].([32]byte), now)}, nil
	case "disclosedAt":
		return []any{n.job(id()).DisclosedAt}, nil
	case "jurorFee":
		return []any{jurorFee(n.job(id()))}, nil
	case "stakeFor":
		return []any{stakeFor(n.job(id()), int(c.args[1].(*big.Int).Int64()))}, nil
	case "createdBlock":
		return []any{n.job(id()).CreatedBlock}, nil
	case "locks":
		lock := n.job(id()).Locks[account(1)]
		if lock == nil {
			lock = new(big.Int)
		}
		return []any{new(big.Int).Set(lock)}, nil
	case "challengers":
		return []any{n.job(id()).Challenger}, nil
	case "silenced":
		return []any{n.job(id()).Silenced}, nil
	case "isParty":
		return []any{n.isParty(n.job(id()), account(1))}, nil
	}
	return nil, errors.New(unknownCallError + " " + c.name)
}

func (n *Node) readStake(c call) ([]any, error) {
	v := &n.vault
	account := func() common.Address { return c.args[0].(common.Address) }
	value := func(values map[common.Address]*big.Int) []any {
		return []any{new(big.Int).Set(amount(values, account()))}
	}
	switch c.name {
	case "free":
		return value(v.free), nil
	case "locked":
		return value(v.locked), nil
	case "unbonding":
		return value(v.unbonding), nil
	case "credits":
		return value(v.credits), nil
	case "jurorBond":
		return value(v.bond), nil
	case "releasingBond":
		return value(v.releasing), nil
	case "seatLocked":
		return value(v.seatLocked), nil
	case "unbondingAt":
		return []any{at(v.unbondingAt, account())}, nil
	case "releaseAt":
		return []any{at(v.releaseAt, account())}, nil
	case "lockableBond":
		return []any{v.lockableBond(account())}, nil
	case "bondBefore":
		return []any{v.bondBefore(account(), c.args[1].(*big.Int).Uint64())}, nil
	case "totalBondedBefore":
		return []any{valueBefore(v.totalHistory, c.args[0].(*big.Int).Uint64())}, nil
	case "totalBonded":
		return []any{new(big.Int).Set(v.totalBonded)}, nil
	case "totalReleasing":
		return []any{new(big.Int).Set(v.totalReleasing)}, nil
	case "MINIMUM_JUROR_BOND":
		return []any{new(big.Int).Set(minimumJurorBond)}, nil
	case "UNBONDING_SECONDS":
		return []any{uint64(unbondingSeconds)}, nil
	case "JUROR_RELEASE_SECONDS":
		return []any{uint64(releaseSeconds)}, nil
	case "JURY_CODE_HASH":
		return []any{[32]byte(crypto.Keccak256Hash(juryCode))}, nil
	case "jury":
		return []any{n.wiring[wiringStakeJury]}, nil
	case "marketplace":
		return []any{n.wiring[wiringStakeMarket]}, nil
	}
	return nil, errors.New(unknownCallError + " " + c.name)
}

func (n *Node) readJury(c call) ([]any, error) {
	id := func() common.Hash { return c.args[0].([32]byte) }
	switch c.name {
	case "JURY_SIZE":
		return []any{uint8(jurySize)}, nil
	case "APPEAL_SIZE":
		return []any{uint8(appealSize)}, nil
	case "JUROR_LOCK_MULTIPLE":
		return []any{big.NewInt(jurorLockMultiple)}, nil
	case "SEED_SECONDS":
		return []any{uint64(seedSeconds)}, nil
	case "POOL_SEATS":
		return []any{big.NewInt(poolSeats)}, nil
	case "NO_INPUTS":
		return []any{[32]byte(noInputs)}, nil
	case "stake":
		return []any{n.wiring[wiringJuryStake]}, nil
	case "marketplace":
		return []any{n.wiring[wiringJuryMarket]}, nil
	case "SEAT_FLOOR_DIVISOR":
		return []any{big.NewInt(seatFloorDivisor)}, nil
	case "admit":
		// DispatJury.admit is the marketplace's alone.
		return nil, reverted(unauthorized)
	case "reserved":
		return []any{new(big.Int).Set(n.reservations.total)}, nil
	case "reservations":
		return []any{n.reservations.of(id())}, nil
	case "getCase":
		if current := n.cases[id()]; current != nil {
			return []any{current.DispatJuryCase}, nil
		}
		return []any{bindings.DispatJuryCase{Fee: new(big.Int)}}, nil
	case "verdict":
		current := n.cases[id()]
		if current == nil {
			return []any{false, false, [32]byte{}, false, false}, nil
		}
		return []any{current.Phase == PhaseFinal, current.HasMajority, current.Verdict, n.round(id(), 0).IsUnseated, current.IsUpheld}, nil
	case "getRound", "getSeats":
		r := n.round(id(), c.args[1].(uint8))
		if c.name == "getRound" {
			return []any{r.DispatJuryRound}, nil
		}
		return []any{append([]bindings.DispatJurySeat{}, r.seats...)}, nil
	case "seatedCount":
		return []any{big.NewInt(int64(len(n.round(id(), c.args[1].(uint8)).seats)))}, nil
	case "revealedSeats":
		return []any{big.NewInt(int64(n.round(id(), c.args[1].(uint8)).revealedSeats()))}, nil
	case "voteCommitment":
		return []any{[32]byte(voteCommitment(id(), c.args[1].(uint8), c.args[2].(common.Address), c.args[3].([32]byte), c.args[4].([32]byte)))}, nil
	case "ticketKey":
		r := n.round(id(), c.args[1].(uint8))
		return []any{[32]byte(ticketKey(r.Seed, id(), c.args[1].(uint8), c.args[2].(common.Address), c.args[3].(*big.Int)))}, nil
	}
	return nil, errors.New(unknownCallError + " " + c.name)
}

func (n *Node) readEscrow(c call) ([]any, error) {
	switch c.name {
	case "COMMISSION_BPS":
		return []any{big.NewInt(commissionBPS)}, nil
	case "isFunded":
		return []any{n.job(c.args[0].([32]byte)).isFunded()}, nil
	case "contributions":
		return []any{n.job(c.args[0].([32]byte)).contribution(c.args[1].(common.Address))}, nil
	case "credits":
		return []any{new(big.Int).Set(amount(n.escrowCredits, c.args[0].(common.Address)))}, nil
	case "treasury":
		return []any{TreasuryAddress}, nil
	case "marketplace":
		return []any{n.wiring[wiringEscrowMarket]}, nil
	}
	return nil, errors.New(unknownCallError + " " + c.name)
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
	case EscrowAddress:
		return n.prepareEscrow(c)
	}
	return nil, errors.New(unexpectedMutation)
}

func minimum(a, b *big.Int) *big.Int {
	if a.Cmp(b) < 0 {
		return a
	}
	return b
}
