//go:build !tinygo

package sonic

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

const (
	voteRecordSuffix      = ".vote"
	invalidVoteRecord     = "Sonic juror vote record is invalid"
	bondedContractsError  = "Sonic marketplace did not return valid stake and jury addresses"
	changedVoteError      = "Sonic juror vote for this round was already journaled with another digest"
	announcementPageError = "Sonic input announcements unavailable for blocks %d..%d"
)

type ethereumLog = types.Log

// CasePhase follows DispatJury.Phase.
type CasePhase uint8

const (
	CaseNone CasePhase = iota
	CaseDrawing
	CaseVoting
	CaseRuled
	CaseFinal
)

type Case = bindings.DispatJuryCase

// StakeStatus is an account's position in the stake vault.
type StakeStatus struct {
	Address                          string
	FreeWei, LockedWei, UnbondingWei *big.Int
	CreditWei, MinimumJurorWei       *big.Int
	UnbondingAt, UnbondingSeconds    uint64
	IsJuror                          bool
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
		{&status.MinimumJurorWei, c.vault.PackMINIMUMJURORSTAKE(), c.vault.UnpackMINIMUMJURORSTAKE},
	}
	for _, read := range reads {
		if *read.into, err = readContract(ctx, c, c.stake, read.input, read.decode); err != nil {
			return StakeStatus{}, err
		}
	}
	if status.UnbondingAt, err = readContract(ctx, c, c.stake, c.vault.PackUnbondingAt(address), c.vault.UnpackUnbondingAt); err != nil {
		return StakeStatus{}, err
	}
	seconds, err := readContract(ctx, c, c.stake, c.vault.PackUNBONDINGSECONDS(), c.vault.UnpackUNBONDINGSECONDS)
	if err != nil {
		return StakeStatus{}, err
	}
	status.UnbondingSeconds = seconds
	leaf, err := readContract(ctx, c, c.stake, c.vault.PackLeafOf(address), c.vault.UnpackLeafOf)
	status.IsJuror = err == nil && leaf.Sign() > 0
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

func (c *Client) OptInJuror(ctx context.Context) (string, error) {
	if err := c.bonded(ctx); err != nil {
		return "", err
	}
	return c.send(ctx, payment{c.stake, c.vault.PackOptInJuror(), new(big.Int)})
}

func (c *Client) OptOutJuror(ctx context.Context) (string, error) {
	if err := c.bonded(ctx); err != nil {
		return "", err
	}
	return c.send(ctx, payment{c.stake, c.vault.PackOptOutJuror(), new(big.Int)})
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

func (c *Client) Jurors(ctx context.Context, id [32]byte, round uint8) ([]string, error) {
	if err := c.bonded(ctx); err != nil {
		return nil, err
	}
	seated, err := readContract(ctx, c, c.jury, c.court.PackGetJurors(id, round), c.court.UnpackGetJurors)
	jurors := make([]string, len(seated))
	for i, juror := range seated {
		jurors[i] = juror.Hex()
	}
	return jurors, err
}

// CommitVote journals a fresh salt for the round, or reuses the journaled one, before signing the commitment.
func (c *Client) CommitVote(ctx context.Context, id [32]byte, round uint8, digest [32]byte) (string, error) {
	if digest == ([32]byte{}) {
		return "", errors.New(invalidVoteRecord)
	}
	if err := c.bonded(ctx); err != nil {
		return "", err
	}
	path, err := c.recordPath(id, voteRecordSuffix)
	if err != nil {
		return "", err
	}
	record, err := readVote(path)
	switch {
	case errors.Is(err, os.ErrNotExist) || err == nil && record.Round != round:
		record = voteRecord{Round: round, Digest: digest}
		if _, err = rand.Read(record.Salt[:]); err != nil {
			return "", err
		}
		if err = writeRecord(path, record); err != nil {
			return "", err
		}
	case err != nil:
		return "", err
	case record.Digest != digest:
		return "", errors.New(changedVoteError)
	}
	sender, err := c.wallet("")
	if err != nil {
		return "", err
	}
	commitment, err := readContract(ctx, c, c.jury, c.court.PackVoteCommitment(id, round, sender, record.Digest, record.Salt), c.court.UnpackVoteCommitment)
	if err != nil {
		return "", err
	}
	return c.juryCall(ctx, c.court.PackCommitVote(id, commitment))
}

// RevealVote discloses the journaled vote for the job's current round.
func (c *Client) RevealVote(ctx context.Context, id [32]byte) (string, error) {
	path, err := c.recordPath(id, voteRecordSuffix)
	if err != nil {
		return "", err
	}
	record, err := readVote(path)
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
func (c *Client) PendingVotes() ([]PendingVote, error) {
	ids, err := c.records(voteRecordSuffix)
	if err != nil {
		return nil, err
	}
	votes := make([]PendingVote, 0, len(ids))
	for _, id := range ids {
		path, err := c.recordPath(id, voteRecordSuffix)
		if err != nil {
			return nil, err
		}
		record, err := readVote(path)
		if err != nil {
			return nil, err
		}
		votes = append(votes, PendingVote{id, record})
	}
	return votes, nil
}

func (c *Client) ForgetVote(id [32]byte) error { return c.forgetRecord(id, voteRecordSuffix) }

// Head is the latest block number.
func (c *Client) Head(ctx context.Context) (uint64, error) {
	head, err := c.rpc.HeaderByNumber(ctx, nil)
	if err != nil || !head.Number.IsUint64() {
		return 0, errors.New(cursorUnavailableError)
	}
	return head.Number.Uint64(), nil
}

// DrawnCases lists the jobs whose juries seated the signer in blocks from..to.
func (c *Client) DrawnCases(ctx context.Context, from, to uint64) ([][32]byte, error) {
	if err := c.bonded(ctx); err != nil {
		return nil, err
	}
	sender, err := c.wallet("")
	if err != nil {
		return nil, err
	}
	metadata, err := bindings.JuryMetaData.ParseABI()
	if err != nil {
		return nil, err
	}
	topics := [][]common.Hash{{metadata.Events[bindings.JuryJurorDrawnEventName].ID}, nil, nil, {common.BytesToHash(sender.Bytes())}}
	var ids [][32]byte
	err = c.pages(ctx, c.jury, topics, from, to, func(log *ethereumLog) error {
		event, err := c.court.UnpackJurorDrawnEvent(log)
		if err != nil {
			return err
		}
		if len(ids) == 0 || ids[len(ids)-1] != event.JobId {
			ids = append(ids, event.JobId)
		}
		return nil
	})
	return ids, err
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

func (c *Client) pages(ctx context.Context, address common.Address, topics [][]common.Hash, from, to uint64, visit func(*ethereumLog) error) error {
	for from <= to {
		last := min(from+logPageBlocks-1, to)
		c.cfg.Log.Trace().Uint64("from", from).Uint64("to", last).Str("contract", address.Hex()).Msg("Reading Sonic events")
		logs, err := c.rpc.FilterLogs(ctx, ethereum.FilterQuery{FromBlock: new(big.Int).SetUint64(from), ToBlock: new(big.Int).SetUint64(last), Addresses: []common.Address{address}, Topics: topics})
		if err != nil {
			return fmt.Errorf(announcementPageError, from, last)
		}
		for i := range logs {
			if logs[i].Address != address || logs[i].Removed || len(logs[i].Topics) == 0 || logs[i].Topics[0] != topics[0][0] {
				continue
			}
			if err := visit(&logs[i]); err != nil {
				return err
			}
		}
		if last == to {
			break
		}
		from = last + 1
	}
	return nil
}
