//go:build !tinygo

package sonic

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"os"
	"slices"
	"strconv"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

const (
	voteRecordSuffix      = ".vote"
	dutyJournalSuffix     = ".duty"
	exposureJournalSuffix = ".exposure"
	invalidExposureRecord = "Sonic miner exposure record is invalid"
	invalidSeatLockError  = "Sonic jury seat lock must be positive"
	invalidVoteRecord     = "Sonic juror vote record is invalid"
	bondedContractsError  = "Sonic marketplace did not return valid stake and jury addresses"
	changedVoteError      = "Sonic juror vote for this round was already journaled with another digest"
	eventPageFormat       = "Sonic events of %s unavailable for blocks %d..%d: %w"
	// unknownCreationBlockMessage warns that a first scan reads every page since block 0.
	unknownCreationBlockMessage = "The Sonic endpoint does not serve the marketplace's code at past blocks, so its creation block is unknown: the first juror pool and turnout scans read from block 0 and resume where they stop. An endpoint that serves past state starts them at the creation block"
	// A juror reads at most this many of its tickets per round; more bond than that buys no more seats.
	maximumTicketScan = 4096
	// methodSelectorBytes is the length of a call's method selector, before its ABI-encoded arguments.
	methodSelectorBytes = 4
)

type ethereumLog = types.Log

// NoInputs is DispatJury.NO_INPUTS: the vote of a juror that could fetch no offer hashing to the recipe.
var NoInputs = crypto.Keccak256Hash([]byte("dispat.jury.no-inputs"))

// CasePhase follows DispatJury.Phase.
type CasePhase uint8

const (
	CaseNone CasePhase = iota
	CaseSeeding
	CaseClaiming
	CaseVoting
	CaseRuled
	CaseFinal
)

type Case = bindings.DispatJuryCase

// JuryRound is one round of a case: its seed, ticket threshold and windows.
type JuryRound = bindings.DispatJuryRound

// Seeded is a jury round whose seed was recorded, so its tickets can be claimed.
type Seeded struct {
	JobID [32]byte
	Round uint8
}

// StakeStatus is an account's position in the stake vault.
type StakeStatus struct {
	Address                                      string
	FreeWei, LockedWei, UnbondingWei, CreditWei  *big.Int
	JurorBondWei, SeatLockedWei, MinimumJurorWei *big.Int
	UnbondingAt, UnbondingSeconds                uint64
	// ReleasingWei is a cut juror bond: lockable by seats of jobs created before the cut until ReleaseAt, then
	// returned to free stake by releaseJurorBond.
	ReleasingWei            *big.Int
	ReleaseAt, ReleaseDelay uint64
}

// voteRecord reaches the disk before the commitment is signed, so a restart reveals the same vote and never
// commits a second one.
type voteRecord struct {
	Round        uint8
	Digest, Salt common.Hash
}

// PendingVote is a journaled juror vote that may still need its reveal.
type PendingVote struct {
	JobID [32]byte
	voteRecord
}

func (c *Client) bonded(ctx context.Context) error {
	if c.vault != nil {
		return nil
	}
	stake, err := readContract(ctx, c, c.market, c.jobs.PackStake(), c.jobs.UnpackStake)
	if err != nil {
		return err
	}
	jury, err := readContract(ctx, c, c.market, c.jobs.PackJury(), c.jobs.UnpackJury)
	if err != nil {
		return err
	}
	if stake == (common.Address{}) || jury == (common.Address{}) || stake == jury {
		return errors.New(bondedContractsError)
	}
	c.stake, c.jury, c.vault, c.court = stake, jury, bindings.NewStake(), bindings.NewJury()
	return nil
}

func (c *Client) StakeStatus(ctx context.Context, wallet string) (StakeStatus, error) {
	address, err := c.wallet(wallet)
	if err != nil {
		return StakeStatus{}, err
	}
	if err = c.bonded(ctx); err != nil {
		return StakeStatus{}, err
	}
	status := StakeStatus{Address: address.Hex()}
	reads := []struct {
		into   **big.Int
		input  []byte
		decode func([]byte) (*big.Int, error)
	}{
		{&status.FreeWei, c.vault.PackFree(address), c.vault.UnpackFree},
		{&status.LockedWei, c.vault.PackLocked(address), c.vault.UnpackLocked},
		{&status.UnbondingWei, c.vault.PackUnbonding(address), c.vault.UnpackUnbonding},
		{&status.CreditWei, c.vault.PackCredits(address), c.vault.UnpackCredits},
		{&status.JurorBondWei, c.vault.PackJurorBond(address), c.vault.UnpackJurorBond},
		{&status.SeatLockedWei, c.vault.PackSeatLocked(address), c.vault.UnpackSeatLocked},
		{&status.MinimumJurorWei, c.vault.PackMINIMUMJURORBOND(), c.vault.UnpackMINIMUMJURORBOND},
		{&status.ReleasingWei, c.vault.PackReleasingBond(address), c.vault.UnpackReleasingBond},
	}
	for _, read := range reads {
		if *read.into, err = readContract(ctx, c, c.stake, read.input, read.decode); err != nil {
			return StakeStatus{}, err
		}
	}
	if status.UnbondingAt, err = readContract(ctx, c, c.stake, c.vault.PackUnbondingAt(address), c.vault.UnpackUnbondingAt); err != nil {
		return StakeStatus{}, err
	}
	if status.ReleaseAt, err = readContract(ctx, c, c.stake, c.vault.PackReleaseAt(address), c.vault.UnpackReleaseAt); err != nil {
		return StakeStatus{}, err
	}
	if status.ReleaseDelay, err = readContract(ctx, c, c.stake, c.vault.PackJURORRELEASESECONDS(), c.vault.UnpackJURORRELEASESECONDS); err != nil {
		return StakeStatus{}, err
	}
	status.UnbondingSeconds, err = readContract(ctx, c, c.stake, c.vault.PackUNBONDINGSECONDS(), c.vault.UnpackUNBONDINGSECONDS)
	return status, err
}

func (c *Client) DepositStake(ctx context.Context, amountWei *big.Int) (string, error) {
	if amountWei == nil || amountWei.Sign() <= 0 || amountWei.BitLen() > 256 {
		return "", errors.New(invalidAmountError)
	}
	if err := c.bonded(ctx); err != nil {
		return "", err
	}
	return c.send(ctx, payment{c.stake, c.vault.PackDeposit(), amountWei})
}

// RequestStakeWithdrawal starts the unbonding delay for free stake.
func (c *Client) RequestStakeWithdrawal(ctx context.Context, amountWei *big.Int) (string, error) {
	if amountWei == nil || amountWei.Sign() <= 0 || amountWei.BitLen() > 256 {
		return "", errors.New(invalidAmountError)
	}
	if err := c.bonded(ctx); err != nil {
		return "", err
	}
	return c.send(ctx, payment{c.stake, c.vault.PackRequestWithdraw(amountWei), new(big.Int)})
}

// WithdrawStake pays matured unbonding stake and the juror fees and bounties credited to the signer.
func (c *Client) WithdrawStake(ctx context.Context, recipient string) (string, error) {
	address, err := c.wallet(recipient)
	if err != nil {
		return "", err
	}
	if err = c.bonded(ctx); err != nil {
		return "", err
	}
	return c.send(ctx, payment{c.stake, c.vault.PackWithdraw(address), new(big.Int)})
}

// SetJurorBond moves stake between the signer's free stake and its juror bond; zero leaves the pool. A case
// counts only the bond that stood before it opened.
func (c *Client) SetJurorBond(ctx context.Context, bondWei *big.Int) (string, error) {
	if bondWei == nil || bondWei.Sign() < 0 || bondWei.BitLen() > 192 {
		return "", errors.New(invalidAmountError)
	}
	if err := c.bonded(ctx); err != nil {
		return "", err
	}
	return c.send(ctx, payment{c.stake, c.vault.PackSetJurorBond(bondWei), new(big.Int)})
}

// ReleaseJurorBond returns the signer's released juror bond to its free stake once the release delay has passed.
func (c *Client) ReleaseJurorBond(ctx context.Context) (string, error) {
	if err := c.bonded(ctx); err != nil {
		return "", err
	}
	return c.send(ctx, payment{c.stake, c.vault.PackReleaseJurorBond(), new(big.Int)})
}

// TotalBondedBefore is the juror bond of every wallet as it stood before the block.
func (c *Client) TotalBondedBefore(ctx context.Context, block uint64) (*big.Int, error) {
	if err := c.bonded(ctx); err != nil {
		return nil, err
	}
	return readContract(ctx, c, c.stake, c.vault.PackTotalBondedBefore(new(big.Int).SetUint64(block)), c.vault.UnpackTotalBondedBefore)
}

// LockableBond is the bond a seat of a job created before the wallet's cut can still lock: the bond and its
// releasing part.
func (c *Client) LockableBond(ctx context.Context, wallet string) (*big.Int, error) {
	address, err := c.wallet(wallet)
	if err != nil {
		return nil, err
	}
	if err = c.bonded(ctx); err != nil {
		return nil, err
	}
	return readContract(ctx, c, c.stake, c.vault.PackLockableBond(address), c.vault.UnpackLockableBond)
}

// BondBefore is the wallet's juror bond as it stood before the block.
func (c *Client) BondBefore(ctx context.Context, wallet string, block uint64) (*big.Int, error) {
	address, err := c.wallet(wallet)
	if err != nil {
		return nil, err
	}
	if err = c.bonded(ctx); err != nil {
		return nil, err
	}
	return readContract(ctx, c, c.stake, c.vault.PackBondBefore(address, new(big.Int).SetUint64(block)), c.vault.UnpackBondBefore)
}

func (c *Client) JurorFee(ctx context.Context, id [32]byte) (*big.Int, error) {
	return readContract(ctx, c, c.market, c.jobs.PackJurorFee(id), c.jobs.UnpackJurorFee)
}

// StakeFor is the stake a miner committing at the given rank locks.
func (c *Client) StakeFor(ctx context.Context, id [32]byte, rank int) (*big.Int, error) {
	return readContract(ctx, c, c.market, c.jobs.PackStakeFor(id, big.NewInt(int64(rank))), c.jobs.UnpackStakeFor)
}

// ChallengeEnd is when a challengeable job's window closes; zero before disclosure.
func (c *Client) ChallengeEnd(ctx context.Context, id [32]byte) (uint64, error) {
	disclosed, err := readContract(ctx, c, c.market, c.jobs.PackDisclosedAt(id), c.jobs.UnpackDisclosedAt)
	if err != nil || disclosed == 0 {
		return 0, err
	}
	entry, err := readContract(ctx, c, c.market, c.jobs.PackGetJob(id), c.jobs.UnpackGetJob)
	return disclosed + entry.Spec.ChallengeWindow, err
}

// Challenge bonds the first jury's fees against a challengeable job's paid digest.
func (c *Client) Challenge(ctx context.Context, id [32]byte) (string, error) {
	if err := c.bonded(ctx); err != nil {
		return "", err
	}
	bond, err := c.bond(ctx, id, c.court.PackJURYSIZE())
	if err != nil {
		return "", err
	}
	return c.send(ctx, payment{c.market, c.jobs.PackChallenge(id), bond})
}

// Appeal bonds the appeal jury's fees against a first-round ruling.
func (c *Client) Appeal(ctx context.Context, id [32]byte) (string, error) {
	if err := c.bonded(ctx); err != nil {
		return "", err
	}
	bond, err := c.bond(ctx, id, c.court.PackAPPEALSIZE())
	if err != nil {
		return "", err
	}
	return c.send(ctx, payment{c.jury, c.court.PackAppeal(id), bond})
}

func (c *Client) bond(ctx context.Context, id [32]byte, size []byte) (*big.Int, error) {
	seats, err := readContract(ctx, c, c.jury, size, c.court.UnpackJURYSIZE)
	if err != nil {
		return nil, err
	}
	fee, err := c.JurorFee(ctx, id)
	if err != nil {
		return nil, err
	}
	return new(big.Int).Mul(fee, big.NewInt(int64(seats))), nil
}

func (c *Client) Escalate(ctx context.Context, id [32]byte) (string, error) {
	return c.submit(ctx, c.jobs.PackEscalate(id))
}

func (c *Client) Finalize(ctx context.Context, id [32]byte) (string, error) {
	return c.submit(ctx, c.jobs.PackFinalize(id))
}

func (c *Client) Resolve(ctx context.Context, id [32]byte) (string, error) {
	return c.submit(ctx, c.jobs.PackResolve(id))
}

// AnnounceInputs tells jurors where to fetch a bonded job's offer.
func (c *Client) AnnounceInputs(ctx context.Context, id [32]byte, location string) (string, error) {
	return c.submit(ctx, c.jobs.PackAnnounceInputs(id, location))
}

func (c *Client) juryCall(ctx context.Context, input []byte) (string, error) {
	if err := c.bonded(ctx); err != nil {
		return "", err
	}
	return c.send(ctx, payment{c.jury, input, new(big.Int)})
}

func (c *Client) Draw(ctx context.Context, id [32]byte) (string, error) {
	if err := c.bonded(ctx); err != nil {
		return "", err
	}
	return c.juryCall(ctx, c.court.PackDraw(id))
}

func (c *Client) Rule(ctx context.Context, id [32]byte) (string, error) {
	if err := c.bonded(ctx); err != nil {
		return "", err
	}
	return c.juryCall(ctx, c.court.PackRule(id))
}

// CloseCase ends a first-round ruling nobody appealed.
func (c *Client) CloseCase(ctx context.Context, id [32]byte) (string, error) {
	if err := c.bonded(ctx); err != nil {
		return "", err
	}
	return c.juryCall(ctx, c.court.PackClose(id))
}

func (c *Client) Case(ctx context.Context, id [32]byte) (Case, error) {
	if err := c.bonded(ctx); err != nil {
		return Case{}, err
	}
	return readContract(ctx, c, c.jury, c.court.PackGetCase(id), c.court.UnpackGetCase)
}

// JuryRound reads one round of a case.
func (c *Client) JuryRound(ctx context.Context, id [32]byte, round uint8) (JuryRound, error) {
	if err := c.bonded(ctx); err != nil {
		return JuryRound{}, err
	}
	return readContract(ctx, c, c.jury, c.court.PackGetRound(id, round), c.court.UnpackGetRound)
}

// Seats lists the wallet of every seat of a round, lowest key first; a wallet may appear more than once.
func (c *Client) Seats(ctx context.Context, id [32]byte, round uint8) ([]string, error) {
	if err := c.bonded(ctx); err != nil {
		return nil, err
	}
	seats, err := readContract(ctx, c, c.jury, c.court.PackGetSeats(id, round), c.court.UnpackGetSeats)
	jurors := make([]string, len(seats))
	for i, seat := range seats {
		jurors[i] = seat.Juror.Hex()
	}
	return jurors, err
}

// satKeys are the keys of a case's first-round seats, which DispatJury.claimSeat bars from the appeal ticket by
// ticket; empty for a first round.
type satKeys struct {
	seed [32]byte
	id   [32]byte
	keys map[common.Hash]bool
}

func (s satKeys) hasSat(juror common.Address, ticket uint64) bool {
	return len(s.keys) != 0 && s.keys[TicketKey(s.seed, s.id, 0, juror, ticket)]
}

func (c *Client) firstRoundKeys(ctx context.Context, id [32]byte, round uint8) (satKeys, error) {
	if round == 0 {
		return satKeys{}, nil
	}
	first, err := c.JuryRound(ctx, id, 0)
	if err != nil {
		return satKeys{}, err
	}
	seats, err := readContract(ctx, c, c.jury, c.court.PackGetSeats(id, 0), c.court.UnpackGetSeats)
	if err != nil {
		return satKeys{}, err
	}
	sat := satKeys{seed: first.Seed, id: id, keys: make(map[common.Hash]bool, len(seats))}
	for _, seat := range seats {
		sat.keys[seat.Key] = true
	}
	return sat, nil
}

// FreshTickets counts how many of a wallet's first `count` tickets an appeal round still seats: those whose
// first-round key did not sit. In a first round every ticket counts.
func (c *Client) FreshTickets(ctx context.Context, id [32]byte, round uint8, wallet string, count *big.Int) (uint64, error) {
	address, err := c.wallet(wallet)
	if err != nil {
		return 0, err
	}
	sat, err := c.firstRoundKeys(ctx, id, round)
	if err != nil {
		return 0, err
	}
	fresh := uint64(0)
	for ticket := uint64(0); new(big.Int).SetUint64(ticket).Cmp(count) < 0 && ticket < maximumTicketScan; ticket++ {
		if !sat.hasSat(address, ticket) {
			fresh++
		}
	}
	return fresh, nil
}

// TicketKey is DispatJury.ticketKey, computed locally: keccak(abi.encode(seed, job, round, juror, ticket)).
func TicketKey(seed, id [32]byte, round uint8, juror common.Address, ticket uint64) common.Hash {
	var word [32]byte
	word[31] = round
	return crypto.Keccak256Hash(seed[:], id[:], word[:], common.LeftPadBytes(juror.Bytes(), 32), common.LeftPadBytes(new(big.Int).SetUint64(ticket).Bytes(), 32))
}

// BestTickets lists the signer's tickets of a seeded round with the lowest keys, at most `seats` of them: only those
// can sit. Tickets come from the bond before the job was created, never more than the signer still bonds; an
// appeal leaves out the tickets that sat in the first round (DispatJury.claimSeat).
func (c *Client) BestTickets(ctx context.Context, id [32]byte, round uint8, seatLockWei *big.Int, seats int) ([]uint64, error) {
	if seatLockWei == nil || seatLockWei.Sign() <= 0 {
		return nil, errors.New(invalidSeatLockError)
	}
	current, err := c.Case(ctx, id)
	if err != nil {
		return nil, err
	}
	r, err := c.JuryRound(ctx, id, round)
	if err != nil {
		return nil, err
	}
	status, err := c.StakeStatus(ctx, "")
	if err != nil {
		return nil, err
	}
	bond, err := c.BondBefore(ctx, "", current.CreatedBlock)
	if err != nil {
		return nil, err
	}
	// DispatJury.claimSeat: tickets = min(bond before the job, lockable bond); a cut after the job's creation is
	// still lockable while it releases.
	if lockable := new(big.Int).Add(status.JurorBondWei, status.ReleasingWei); lockable.Cmp(bond) < 0 {
		bond = lockable
	}
	count := new(big.Int).Div(bond, seatLockWei)
	sender, err := c.wallet("")
	if err != nil {
		return nil, err
	}
	type keyed struct {
		ticket uint64
		key    *big.Int
	}
	sat, err := c.firstRoundKeys(ctx, id, round)
	if err != nil {
		return nil, err
	}
	var best []keyed
	for ticket := uint64(0); count.IsUint64() && ticket < count.Uint64() && ticket < maximumTicketScan; ticket++ {
		if sat.hasSat(sender, ticket) {
			continue
		}
		best = append(best, keyed{ticket, TicketKey(r.Seed, id, round, sender, ticket).Big()})
	}
	slices.SortFunc(best, func(a, b keyed) int { return a.key.Cmp(b.key) })
	tickets := make([]uint64, 0, min(seats, len(best)))
	for _, entry := range best[:min(seats, len(best))] {
		tickets = append(tickets, entry.ticket)
	}
	return tickets, nil
}

func (c *Client) ClaimSeat(ctx context.Context, id [32]byte, ticket uint64) (string, error) {
	if err := c.bonded(ctx); err != nil {
		return "", err
	}
	return c.juryCall(ctx, c.court.PackClaimSeat(id, new(big.Int).SetUint64(ticket)))
}

// SeatJury seats a round's claimed jury after its claim window, or leaves it unseated.
func (c *Client) SeatJury(ctx context.Context, id [32]byte) (string, error) {
	if err := c.bonded(ctx); err != nil {
		return "", err
	}
	return c.juryCall(ctx, c.court.PackSeatJury(id))
}

// CommitVote journals a fresh salt for the round, or reuses the journaled one, before signing the commitment.
func (c *Client) CommitVote(ctx context.Context, id [32]byte, round uint8, digest [32]byte) (string, error) {
	if digest == ([32]byte{}) {
		return "", errors.New(invalidVoteRecord)
	}
	if err := c.bonded(ctx); err != nil {
		return "", err
	}
	var record voteRecord
	err := c.writeSignerJournal(ctx, func(journal signerJournal) error {
		var err error
		record, err = journalVote(journal.recordPath(id, voteRecordSuffix), round, digest)
		return err
	})
	if err != nil {
		return "", err
	}
	sender, err := c.wallet("")
	if err != nil {
		return "", err
	}
	c.cfg.Log.Trace().Str("job", common.Hash(id).Hex()).Uint8("round", round).Msg("Computing the Sonic vote commitment locally")
	return c.juryCall(ctx, c.court.PackCommitVote(id, c.voteCommitment(id, round, sender, record.Digest, record.Salt)))
}

// voteCommitment is DispatJury.voteCommitment, keccak256(abi.encode(chainid, jury, jobId, round, juror, digest,
// salt)), computed here: the salt stays in this process until the reveal, and no endpoint chooses what is signed.
func (c *Client) voteCommitment(id [32]byte, round uint8, juror common.Address, digest, salt common.Hash) [32]byte {
	arguments := c.court.PackVoteCommitment(id, round, juror, digest, salt)[methodSelectorBytes:]
	return crypto.Keccak256Hash(common.BigToHash(c.chainID).Bytes(), common.BytesToHash(c.jury.Bytes()).Bytes(), arguments)
}

// journalVote returns the round's journaled vote, or journals a fresh salt for it.
func journalVote(path string, round uint8, digest [32]byte) (voteRecord, error) {
	record, err := readVote(path)
	switch {
	case errors.Is(err, os.ErrNotExist) || err == nil && record.Round != round:
		record = voteRecord{Round: round, Digest: digest}
		if _, err = rand.Read(record.Salt[:]); err != nil {
			return voteRecord{}, err
		}
		return record, writeRecord(path, record)
	case err != nil:
		return voteRecord{}, err
	case record.Digest != digest:
		return voteRecord{}, errors.New(changedVoteError)
	}
	return record, nil
}

// RevealVote discloses the journaled vote for the job's current round.
func (c *Client) RevealVote(ctx context.Context, id [32]byte) (string, error) {
	var record voteRecord
	err := c.readSignerJournal(ctx, func(journal signerJournal) error {
		var err error
		record, err = readVote(journal.recordPath(id, voteRecordSuffix))
		return err
	})
	if err != nil {
		return "", err
	}
	if err = c.bonded(ctx); err != nil {
		return "", err
	}
	return c.juryCall(ctx, c.court.PackRevealVote(id, record.Digest, record.Salt))
}

func readVote(path string) (voteRecord, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return voteRecord{}, err
	}
	var record voteRecord
	if json.Unmarshal(data, &record) != nil || record.Digest == (common.Hash{}) || record.Salt == (common.Hash{}) {
		return voteRecord{}, errors.New(invalidVoteRecord)
	}
	return record, nil
}

// PendingVotes lists the votes this signer journaled and has not forgotten.
func (c *Client) PendingVotes(ctx context.Context) ([]PendingVote, error) {
	votes := []PendingVote{}
	err := c.readJobRecords(ctx, voteRecordSuffix, func(id [32]byte, path string) error {
		record, err := readVote(path)
		if err != nil {
			return err
		}
		votes = append(votes, PendingVote{id, record})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return votes, nil
}

func (c *Client) ForgetVote(ctx context.Context, id [32]byte) error {
	return c.forgetRecord(ctx, id, voteRecordSuffix)
}

// DutyState is what a juror's duty loop keeps across restarts: the next block it reads seeds from and the cases
// it found and has not finished. A case found before a restart is served after it, even with no vote journaled.
type DutyState struct {
	Next  uint64
	Cases [][32]byte
}

// DutyState reads the juror's duty state; an earlier build kept the block alone.
func (c *Client) DutyState(ctx context.Context) (DutyState, error) {
	var state DutyState
	err := c.readMarketplaceJournal(ctx, dutyJournalSuffix, func(path string) error {
		var err error
		state, err = readDutyState(path)
		return err
	})
	return state, err
}

func readDutyState(path string) (DutyState, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return DutyState{}, nil
	}
	if err != nil {
		return DutyState{}, errors.New(cursorUnavailableError)
	}
	var state DutyState
	if json.Unmarshal(data, &state.Next) == nil {
		return state, nil
	}
	if json.Unmarshal(data, &state) != nil {
		return DutyState{}, errors.New(cursorUnavailableError)
	}
	return state, nil
}

func (c *Client) SaveDutyState(ctx context.Context, state DutyState) error {
	return c.writeMarketplaceJournal(ctx, dutyJournalSuffix, func(path string) error { return writeRecord(path, state) })
}

// ExposureLedger reads the miner's journal of bonded jobs per client, as the caller wrote it; nil when none exists.
func (c *Client) ExposureLedger(ctx context.Context) (json.RawMessage, error) {
	var ledger json.RawMessage
	err := c.readMarketplaceJournal(ctx, exposureJournalSuffix, func(path string) error {
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		ledger = data
		return err
	})
	if err != nil {
		return nil, err
	}
	return ledger, nil
}

// SaveExposureLedger replaces the miner's journal of bonded jobs per client.
func (c *Client) SaveExposureLedger(ctx context.Context, record json.RawMessage) error {
	if !json.Valid(record) {
		return errors.New(invalidExposureRecord)
	}
	return c.writeMarketplaceJournal(ctx, exposureJournalSuffix, func(path string) error { return writeRecord(path, record) })
}

// writeMarketplaceJournal hands write the path of a journal the signer keeps for this client's marketplace, under
// the signer's journal lock.
func (c *Client) writeMarketplaceJournal(ctx context.Context, suffix string, write func(path string) error) error {
	return c.writeSignerJournal(ctx, func(journal signerJournal) error {
		return write(journal.marketplacePath(c.market, suffix))
	})
}

// readMarketplaceJournal hands read the path of the journal this client's marketplace reads, binding nothing.
func (c *Client) readMarketplaceJournal(ctx context.Context, suffix string, read func(path string) error) error {
	return c.readSignerJournal(ctx, func(journal signerJournal) error {
		return read(journal.marketplaceReadPath(suffix))
	})
}

// Head is the latest block number.
func (c *Client) Head(ctx context.Context) (uint64, error) {
	head, err := c.rpc.HeaderByNumber(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf(causeFormat, cursorUnavailableError, endpointCause(err))
	}
	if !head.Number.IsUint64() {
		return 0, errors.New(cursorUnavailableError)
	}
	return head.Number.Uint64(), nil
}

// SeededCases lists the jury rounds whose seeds were recorded in blocks from..to.
func (c *Client) SeededCases(ctx context.Context, from, to uint64) ([]Seeded, error) {
	if err := c.bonded(ctx); err != nil {
		return nil, err
	}
	metadata, err := bindings.JuryMetaData.ParseABI()
	if err != nil {
		return nil, err
	}
	topics := [][]common.Hash{{metadata.Events[bindings.JurySeedDrawnEventName].ID}}
	var seeded []Seeded
	err = c.pages(ctx, c.jury, topics, from, to, func(log *ethereumLog) error {
		event, err := c.court.UnpackSeedDrawnEvent(log)
		if err != nil {
			return err
		}
		seeded = append(seeded, Seeded{event.JobId, event.Round})
		return nil
	})
	return seeded, err
}

// OpenedCases lists the jury rounds opened in blocks from..to, a challenge's, an escalation's or an appeal's,
// oldest first: a ticket holder draws their seed whether or not it will sit.
func (c *Client) OpenedCases(ctx context.Context, from, to uint64) ([]Seeded, error) {
	if err := c.bonded(ctx); err != nil {
		return nil, err
	}
	metadata, err := bindings.JuryMetaData.ParseABI()
	if err != nil {
		return nil, err
	}
	topics := [][]common.Hash{{metadata.Events[bindings.JuryCaseOpenedEventName].ID}}
	var opened []Seeded
	err = c.pages(ctx, c.jury, topics, from, to, func(log *ethereumLog) error {
		event, err := c.court.UnpackCaseOpenedEvent(log)
		if err != nil {
			return err
		}
		opened = append(opened, Seeded{event.JobId, event.Round})
		return nil
	})
	return opened, err
}

// Announcements lists the input locations announced for a job in blocks from..to, oldest first.
func (c *Client) Announcements(ctx context.Context, id [32]byte, from, to uint64) ([]string, error) {
	metadata, err := bindings.MarketplaceMetaData.ParseABI()
	if err != nil {
		return nil, err
	}
	topics := [][]common.Hash{{metadata.Events[bindings.MarketplaceInputsAnnouncedEventName].ID}, {id}}
	var locations []string
	err = c.pages(ctx, c.market, topics, from, to, func(log *ethereumLog) error {
		event, err := c.jobs.UnpackInputsAnnouncedEvent(log)
		if err != nil {
			return err
		}
		locations = append(locations, event.Location)
		return nil
	})
	return locations, err
}

// RevealedVotes reads the votes revealed in a job's case in blocks from..to, by round and juror address.
func (c *Client) RevealedVotes(ctx context.Context, id [32]byte, from, to uint64) (map[uint8]map[string][32]byte, error) {
	if err := c.bonded(ctx); err != nil {
		return nil, err
	}
	metadata, err := bindings.JuryMetaData.ParseABI()
	if err != nil {
		return nil, err
	}
	topics := [][]common.Hash{{metadata.Events[bindings.JuryVoteRevealedEventName].ID}, {id}}
	votes := map[uint8]map[string][32]byte{}
	err = c.pages(ctx, c.jury, topics, from, to, func(log *ethereumLog) error {
		event, err := c.court.UnpackVoteRevealedEvent(log)
		if err != nil {
			return err
		}
		if votes[event.Round] == nil {
			votes[event.Round] = map[string][32]byte{}
		}
		votes[event.Round][event.Juror.Hex()] = event.Digest
		return nil
	})
	return votes, err
}

func (c *Client) pages(ctx context.Context, address common.Address, topics [][]common.Hash, from, to uint64, visit func(*ethereumLog) error) error {
	return c.scan(ctx, address, topics, from, to, visit, func(topic common.Hash) bool { return topic == topics[0][0] })
}

func (c *Client) scan(ctx context.Context, address common.Address, topics [][]common.Hash, from, to uint64, visit func(*ethereumLog) error, isWanted func(common.Hash) bool) error {
	return c.scanLogs(ctx, logScan{address: address, topics: topics, from: from, to: to, visit: visit, isWanted: isWanted})
}

// logScan is one paged read of a contract's events.
type logScan struct {
	address  common.Address
	topics   [][]common.Hash
	from, to uint64
	visit    func(*ethereumLog) error
	isWanted func(common.Hash) bool
	// afterPage, when set, runs once a page's events were visited, with the page's last block: a journaled scan
	// saves its cursor there, so an interrupted scan resumes after the last page it finished.
	afterPage func(last uint64) error
}

func (c *Client) scanLogs(ctx context.Context, s logScan) error {
	for from := s.from; from <= s.to; {
		last := min(from+logPageBlocks-1, s.to)
		c.cfg.Log.Trace().Uint64("from", from).Uint64("to", last).Str("contract", s.address.Hex()).Msg("Reading Sonic events")
		logs, err := c.rpc.FilterLogs(ctx, ethereum.FilterQuery{FromBlock: new(big.Int).SetUint64(from), ToBlock: new(big.Int).SetUint64(last), Addresses: []common.Address{s.address}, Topics: s.topics})
		if err != nil {
			return fmt.Errorf(eventPageFormat, s.address.Hex(), from, last, endpointCause(err))
		}
		for i := range logs {
			if logs[i].Address != s.address || logs[i].Removed || len(logs[i].Topics) == 0 || !s.isWanted(logs[i].Topics[0]) {
				continue
			}
			if err := s.visit(&logs[i]); err != nil {
				return err
			}
		}
		if s.afterPage != nil {
			if err := s.afterPage(last); err != nil {
				return err
			}
		}
		if last == s.to {
			break
		}
		from = last + 1
	}
	return nil
}

// scanStart is the block a journaled event scan continues from: next, moved up to the marketplace's creation block
// once that block is known, since no event of the marketplace's contracts precedes it. It reports whether the
// creation block is known; an endpoint that refuses the code of past blocks leaves next as it is, to try again on
// the next scan.
func (c *Client) scanStart(ctx context.Context, next, head uint64) (uint64, bool, error) {
	created, err := c.creationBlock(ctx, head)
	var answer rpc.Error
	switch {
	case errors.As(err, &answer):
		c.cfg.Log.Debug().Uint64("next", next).Str("marketplace", c.market.Hex()).Err(err).Msg("Sonic endpoint refused the code of a past block; the event scan continues without the marketplace's creation block")
		if next == 0 {
			c.cfg.Log.Warn().Str("marketplace", c.market.Hex()).Msg(unknownCreationBlockMessage)
		}
		return next, false, nil
	case err != nil:
		return 0, false, fmt.Errorf(causeFormat, cursorUnavailableError, endpointCause(err))
	}
	c.cfg.Log.Debug().Uint64("created", created).Uint64("next", next).Str("marketplace", c.market.Hex()).Msg("Sonic event scan starts no earlier than the marketplace's creation block")
	return max(next, created), true, nil
}

// creationBlock is the first block up to head in which the marketplace has code, found by bisection: its stake
// vault is created in the same transaction, and its jury attaches to it there.
func (c *Client) creationBlock(ctx context.Context, head uint64) (uint64, error) {
	low, high := uint64(0), head
	for low < high {
		middle := low + (high-low)/2
		code, err := c.rpc.CodeAt(ctx, c.market, new(big.Int).SetUint64(middle))
		if err != nil {
			return 0, err
		}
		c.cfg.Log.Trace().Uint64("block", middle).Bool("hasCode", len(code) > 0).Str("marketplace", c.market.Hex()).Msg("Reading the Sonic marketplace's code at a past block")
		if len(code) > 0 {
			high = middle
		} else {
			low = middle + 1
		}
	}
	return low, nil
}

// jurorPool is the journaled scan of JurorBonded events: every wallet's latest bond.
type jurorPool struct {
	Next  uint64
	Bonds map[string]*big.Int
	// IsStartKnown is set once Next was moved up to the marketplace's creation block.
	IsStartKnown bool
}

// JurorPool returns the current juror bond of every wallet that ever bonded, zero for one that left, reading only the JurorBonded events since its last scan.
func (c *Client) JurorPool(ctx context.Context) (map[string]*big.Int, error) {
	if err := c.bonded(ctx); err != nil {
		return nil, err
	}
	path, err := c.journalPath(c.scanCursorName(c.stake.Hex(), ".pool"))
	if err != nil {
		return nil, err
	}
	pool := jurorPool{Next: c.cfg.FirstBlock, Bonds: map[string]*big.Int{}}
	if data, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(data, &pool) != nil || pool.Bonds == nil {
			return nil, errors.New(cursorUnavailableError)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	head, err := c.Head(ctx)
	if err != nil {
		return nil, err
	}
	metadata, err := bindings.StakeMetaData.ParseABI()
	if err != nil {
		return nil, err
	}
	bonded := metadata.Events[bindings.StakeJurorBondedEventName].ID
	if pool.Next > head {
		return pool.Bonds, nil
	}
	if !pool.IsStartKnown {
		if pool.Next, pool.IsStartKnown, err = c.scanStart(ctx, pool.Next, head); err != nil {
			return nil, err
		}
	}
	// A wallet that left stays listed with no bond: a job created while it still bonded seats from that bond.
	apply := func(bonds map[string]*big.Int, log *ethereumLog) error {
		event, err := c.vault.UnpackJurorBondedEvent(log)
		if err != nil {
			return err
		}
		bonds[event.Account.Hex()] = event.Bond
		return nil
	}
	confirmed := c.confirmedBlock(head)
	var recent []ethereumLog
	err = c.scanLogs(ctx, logScan{address: c.stake, topics: [][]common.Hash{{bonded}}, from: pool.Next, to: head,
		isWanted: func(topic common.Hash) bool { return topic == bonded },
		visit: func(log *ethereumLog) error {
			if log.BlockNumber > confirmed {
				recent = append(recent, *log)
				return nil
			}
			return apply(pool.Bonds, log)
		},
		afterPage: func(last uint64) error {
			next := min(last, confirmed) + 1
			if next <= pool.Next {
				return nil
			}
			pool.Next = next
			c.cfg.Log.Trace().Uint64("next", pool.Next).Str("contract", c.stake.Hex()).Msg("Saving the Sonic juror pool cursor")
			return writeRecord(path, pool)
		},
	})
	if err != nil {
		return nil, err
	}
	c.cfg.Log.Debug().Uint64("head", head).Uint64("next", pool.Next).Int("recentEvents", len(recent)).Msg("Sonic juror pool cursor kept behind the head; recent events are read again on the next scan")
	bonds := maps.Clone(pool.Bonds)
	for i := range recent {
		if err := apply(bonds, &recent[i]); err != nil {
			return nil, err
		}
	}
	return bonds, nil
}

// confirmedBlock is the last block a journaled scan keeps its place after. Later blocks are read again on every
// scan: an endpoint behind a load balancer may serve their events late, and a reorganisation may replace them.
func (c *Client) confirmedBlock(head uint64) uint64 {
	return head - min(head, c.miningTiming().ScanConfirmations)
}

// CreatedBlock is the block a job was created in: every round of its case counts bonds as they stood before it.
func (c *Client) CreatedBlock(ctx context.Context, id [32]byte) (uint64, error) {
	return readContract(ctx, c, c.market, c.jobs.PackCreatedBlock(id), c.jobs.UnpackCreatedBlock)
}

// BlockTime is a block's timestamp.
func (c *Client) BlockTime(ctx context.Context, number uint64) (uint64, error) {
	header, err := c.rpc.HeaderByNumber(ctx, new(big.Int).SetUint64(number))
	if err != nil {
		return 0, fmt.Errorf(causeFormat, cursorUnavailableError, endpointCause(err))
	}
	return header.Time, nil
}

// BlockAt is the latest block up to `below` whose timestamp is at most unix, found by bisection; zero when even
// block zero is later.
func (c *Client) BlockAt(ctx context.Context, unix, below uint64) (uint64, error) {
	low, high := uint64(0), below
	for low < high {
		middle := low + (high-low+1)/2
		at, err := c.BlockTime(ctx, middle)
		if err != nil {
			return 0, err
		}
		if at <= unix {
			low = middle
		} else {
			high = middle - 1
		}
	}
	return low, nil
}

// Balance is the signer's wallet balance, outside the stake vault.
func (c *Client) Balance(ctx context.Context) (*big.Int, error) {
	sender, err := c.wallet("")
	if err != nil {
		return nil, err
	}
	return c.rpc.BalanceAt(ctx, sender, nil)
}

const (
	// participationRounds is how many of the latest seated jury rounds the participation measure keeps.
	participationRounds = 64
)

// RoundTurnout is one seated jury round: its seats and how many of them revealed a vote. Before RevealEnd the
// round's jurors may still reveal, so its count is not final.
type RoundTurnout struct {
	JobID        [32]byte
	Round        uint8
	Seats, Voted int
	RevealEnd    uint64
}

type turnoutCursor struct {
	Next   uint64
	Rounds []RoundTurnout
	// Seated holds, per job and round, the seat holders not yet seen voting.
	Seated map[string][]string
	// IsStartKnown is set once Next was moved up to the marketplace's creation block.
	IsStartKnown bool
}

// Turnout returns the latest seated jury rounds with their seats and revealed seats, read incrementally from the
// jury's JurorDrawn and VoteRevealed events; a wallet's one vote counts for every seat it holds.
func (c *Client) Turnout(ctx context.Context) ([]RoundTurnout, error) {
	if err := c.bonded(ctx); err != nil {
		return nil, err
	}
	path, err := c.journalPath(c.scanCursorName(c.jury.Hex(), ".turnout"))
	if err != nil {
		return nil, err
	}
	cursor := turnoutCursor{Next: c.cfg.FirstBlock, Seated: map[string][]string{}}
	if data, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(data, &cursor) != nil || cursor.Seated == nil {
			return nil, errors.New(cursorUnavailableError)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	head, err := c.Head(ctx)
	if err != nil || cursor.Next > head {
		return cursor.Rounds, err
	}
	if !cursor.IsStartKnown {
		if cursor.Next, cursor.IsStartKnown, err = c.scanStart(ctx, cursor.Next, head); err != nil {
			return nil, err
		}
	}
	metadata, err := bindings.JuryMetaData.ParseABI()
	if err != nil {
		return nil, err
	}
	drawn, revealed := metadata.Events[bindings.JuryJurorDrawnEventName].ID, metadata.Events[bindings.JuryVoteRevealedEventName].ID
	apply := func(target *turnoutCursor, log *ethereumLog) error {
		switch log.Topics[0] {
		case drawn:
			event, err := c.court.UnpackJurorDrawnEvent(log)
			if err != nil {
				return err
			}
			target.seat(event.JobId, event.Round, event.Juror.Hex())
		case revealed:
			event, err := c.court.UnpackVoteRevealedEvent(log)
			if err != nil {
				return err
			}
			target.reveal(event.JobId, event.Round, event.Juror.Hex())
		}
		return nil
	}
	confirmed := c.confirmedBlock(head)
	var recent []ethereumLog
	err = c.scanLogs(ctx, logScan{address: c.jury, topics: [][]common.Hash{{drawn, revealed}}, from: cursor.Next, to: head,
		isWanted: func(topic common.Hash) bool { return topic == drawn || topic == revealed },
		visit: func(log *ethereumLog) error {
			if log.BlockNumber > confirmed {
				recent = append(recent, *log)
				return nil
			}
			return apply(&cursor, log)
		},
		afterPage: func(last uint64) error {
			next := min(last, confirmed) + 1
			if next <= cursor.Next {
				return nil
			}
			cursor.Next = next
			c.cfg.Log.Trace().Uint64("next", cursor.Next).Str("contract", c.jury.Hex()).Msg("Saving the Sonic turnout cursor")
			return writeRecord(path, cursor)
		},
	})
	if err != nil {
		return nil, err
	}
	c.cfg.Log.Debug().Uint64("head", head).Uint64("next", cursor.Next).Int("recentEvents", len(recent)).Msg("Sonic turnout cursor kept behind the head; recent events are read again on the next scan")
	cursor.trim()
	if err = c.fillRevealEnds(ctx, cursor.Rounds); err != nil {
		return nil, err
	}
	if err = writeRecord(path, cursor); err != nil {
		return nil, err
	}
	view := cursor.clone()
	for i := range recent {
		if err := apply(&view, &recent[i]); err != nil {
			return nil, err
		}
	}
	view.trim()
	return view.Rounds, c.fillRevealEnds(ctx, view.Rounds)
}

// fillRevealEnds reads the reveal deadline of every round that has none yet.
func (c *Client) fillRevealEnds(ctx context.Context, rounds []RoundTurnout) error {
	for i := range rounds {
		if rounds[i].RevealEnd != 0 {
			continue
		}
		r, err := c.JuryRound(ctx, rounds[i].JobID, rounds[i].Round)
		if err != nil {
			return err
		}
		rounds[i].RevealEnd = r.RevealEnd
	}
	return nil
}

func turnoutKey(job [32]byte, round uint8) string {
	return common.Hash(job).Hex() + recordSeparator + strconv.Itoa(int(round))
}

func (t *turnoutCursor) index(job [32]byte, round uint8) int {
	for i := range t.Rounds {
		if t.Rounds[i].JobID == job && t.Rounds[i].Round == round {
			return i
		}
	}
	t.Rounds = append(t.Rounds, RoundTurnout{JobID: job, Round: round})
	return len(t.Rounds) - 1
}

func (t *turnoutCursor) seat(job [32]byte, round uint8, juror string) {
	t.Rounds[t.index(job, round)].Seats++
	key := turnoutKey(job, round)
	t.Seated[key] = append(t.Seated[key], juror)
}

func (t *turnoutCursor) reveal(job [32]byte, round uint8, juror string) {
	i := t.index(job, round)
	for _, seated := range t.Seated[turnoutKey(job, round)] {
		if seated == juror {
			t.Rounds[i].Voted++
		}
	}
}

// trim keeps the latest participationRounds rounds and forgets the seat holders of the others.
func (t *turnoutCursor) trim() {
	if len(t.Rounds) <= participationRounds {
		return
	}
	for _, old := range t.Rounds[:len(t.Rounds)-participationRounds] {
		delete(t.Seated, turnoutKey(old.JobID, old.Round))
	}
	t.Rounds = t.Rounds[len(t.Rounds)-participationRounds:]
}

func (t turnoutCursor) clone() turnoutCursor {
	seated := make(map[string][]string, len(t.Seated))
	for key, jurors := range t.Seated {
		seated[key] = slices.Clone(jurors)
	}
	return turnoutCursor{Next: t.Next, Rounds: slices.Clone(t.Rounds), Seated: seated, IsStartKnown: t.IsStartKnown}
}
