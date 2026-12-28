//go:build !tinygo

package sonic

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"os"
	"slices"

	"github.com/ethereum/go-ethereum/common"
	"github.com/yohimik/dispat/services/dispat/internal/fsx"
)

const (
	revealRecordSuffix          = ".reveal"
	revealPreparationLockSuffix = ".reveal-preparation.lock"
	openedRecordSuffix          = ".opened"
	bondedRecordSuffix          = ".bonded"
	invalidBondedRecord         = "Sonic bonded job record is invalid"
	recordSeparator             = "-"
	recordFileMode              = 0600
	invalidRevealRecord         = "Sonic reveal record does not hold a nonzero digest and salt"
	revealWinnerUnknown         = "Sonic journal has no opening for the on-chain commitment"
)

// AssignmentPhase follows DispatVerification.Phase.
type AssignmentPhase uint8

const (
	PhaseMissing AssignmentPhase = iota
	PhaseReserved
	PhaseExecuting
	PhaseCommitted
	PhaseRevealed
	PhaseTimedOut
	PhaseFailed
)

type revealOpening struct {
	Digest, Salt common.Hash
}

type revealRecord struct {
	revealOpening
	Earlier []revealOpening `json:",omitempty"`
}

type jobRevealRecord struct {
	id     [32]byte
	record revealRecord
}

func (opening revealOpening) valid() bool {
	return opening.Digest != (common.Hash{}) && opening.Salt != (common.Hash{})
}

func (opening revealOpening) result(id [32]byte) Result {
	return Result{JobID: id, Digest: opening.Digest, Salt: opening.Salt}
}

// Address returns the configured signer's wallet address.
func (c *Client) Address() (string, error) {
	address, err := c.wallet("")
	if err != nil {
		return "", err
	}
	return address.Hex(), nil
}

// A record must reach the disk before the transaction it describes is signed.
func writeRecord(path string, body any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	if err := fsx.WriteFileAtomic(path, data, recordFileMode); err != nil {
		return err
	}
	return syncJournal(path)
}

// writeJobRecord journals one job's record under the signer's journal lock, for this client's marketplace only.
func (c *Client) writeJobRecord(ctx context.Context, id [32]byte, suffix string, body any) error {
	return c.writeSignerJournal(ctx, func(journal signerJournal) error {
		return writeRecord(journal.recordPath(id, suffix), body)
	})
}

func (c *Client) forgetRecord(ctx context.Context, id [32]byte, suffix string) error {
	return c.writeSignerJournal(ctx, func(journal signerJournal) error {
		path := journal.recordPath(id, suffix)
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return syncJournal(path)
	})
}

// records lists the job IDs this signer journaled with the given suffix.
func (c *Client) records(ctx context.Context, suffix string) ([][32]byte, error) {
	var ids [][32]byte
	err := c.readSignerJournal(ctx, func(journal signerJournal) error {
		var err error
		ids, err = journal.records(suffix)
		return err
	})
	return ids, err
}

// readJobRecords hands read every record with the suffix, listed and read under one hold of the journal lock.
func (c *Client) readJobRecords(ctx context.Context, suffix string, read func(id [32]byte, path string) error) error {
	return c.readSignerJournal(ctx, func(journal signerJournal) error {
		ids, err := journal.records(suffix)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := read(id, journal.recordPath(id, suffix)); err != nil {
				return err
			}
		}
		return nil
	})
}

func readRevealRecord(path string) (revealRecord, error) {
	var record revealRecord
	data, err := os.ReadFile(path)
	if err != nil {
		return record, err
	}
	if json.Unmarshal(data, &record) != nil || !record.revealOpening.valid() ||
		slices.ContainsFunc(record.Earlier, func(opening revealOpening) bool { return !opening.valid() }) {
		return revealRecord{}, errors.New(invalidRevealRecord)
	}
	return record, nil
}

func (c *Client) rememberReveal(ctx context.Context, result Result) error {
	wanted := revealOpening{Digest: result.Digest, Salt: result.Salt}
	return c.writeSignerJournal(ctx, func(journal signerJournal) error {
		path := journal.recordPath(result.JobID, revealRecordSuffix)
		record, err := readRevealRecord(path)
		if errors.Is(err, os.ErrNotExist) {
			return writeRecord(path, revealRecord{revealOpening: wanted})
		}
		if err != nil {
			return err
		}
		if record.revealOpening == wanted || slices.Contains(record.Earlier, wanted) {
			return nil
		}
		// A refused or interrupted retry can leave the earlier commitment live.
		record.Earlier = append(record.Earlier, record.revealOpening)
		record.revealOpening = wanted
		return writeRecord(path, record)
	})
}

// PendingReveals returns one opening per job. If more than one opening was
// journaled, only a match for the on-chain commitment can be used. It also
// clears uncommitted histories for terminal jobs once no signed bytes remain.
func (c *Client) PendingReveals(ctx context.Context) ([]Result, error) {
	var records []jobRevealRecord
	var readErr error
	err := c.readJobRecords(ctx, revealRecordSuffix, func(id [32]byte, path string) error {
		record, err := readRevealRecord(path)
		if err != nil {
			c.cfg.Log.Warn().Err(err).Str("job", common.Hash(id).Hex()).Msg("Sonic journaled opening could not be read")
			readErr = errors.Join(readErr, err)
			return nil
		}
		records = append(records, jobRevealRecord{id: id, record: record})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(records) == 0 && readErr != nil {
		return nil, readErr
	}
	results := []Result{}
	for _, entry := range records {
		if len(entry.record.Earlier) == 0 {
			results = append(results, entry.record.result(entry.id))
			continue
		}
		result, found, err := c.resolveReveal(ctx, entry)
		if err != nil {
			c.cfg.Log.Warn().Err(err).Str("job", common.Hash(entry.id).Hex()).Msg("Sonic journaled opening could not be resolved")
			continue
		}
		if found {
			results = append(results, result)
		}
	}
	return results, nil
}

func (c *Client) resolveReveal(ctx context.Context, entry jobRevealRecord) (Result, bool, error) {
	miner, err := c.wallet("")
	if err != nil {
		return Result{}, false, err
	}
	assignment, err := c.Assignment(ctx, entry.id, miner.Hex())
	if err != nil {
		return Result{}, false, err
	}
	if assignment.Commitment == ([32]byte{}) {
		return Result{}, false, c.forgetClosedReveal(ctx, miner, entry.id)
	}
	latest := entry.record.result(entry.id)
	if c.resultCommitment(latest, miner) == assignment.Commitment {
		return latest, true, nil
	}
	for _, earlier := range entry.record.Earlier {
		result := earlier.result(entry.id)
		if c.resultCommitment(result, miner) == assignment.Commitment {
			return result, true, nil
		}
	}
	return Result{}, false, errors.New(revealWinnerUnknown)
}

// A missing commitment cannot select an opening, but only a terminal job
// can discard it. A silenced job may still need the opening for a challenge.
func (c *Client) forgetClosedReveal(ctx context.Context, miner common.Address, id [32]byte) error {
	job, err := c.Job(ctx, common.Hash(id).Hex())
	if err != nil {
		return err
	}
	switch job.Status {
	case "accepted", "cancelled", "expired":
		unlock, err := c.lockRevealPreparation(ctx, miner)
		if err != nil {
			return err
		}
		defer unlock()
		pending, err := c.hasPendingTransaction(miner)
		if err != nil || pending {
			return err
		}
		return c.ForgetReveal(ctx, id)
	default:
		return nil
	}
}

// lockRevealPreparation coordinates startup cleanup with the interval between
// writing an opening and journaling its signed transaction.
func (c *Client) lockRevealPreparation(ctx context.Context, miner common.Address) (func(), error) {
	path, err := c.journalPath(miner.Hex() + revealPreparationLockSuffix)
	if err != nil {
		return nil, err
	}
	lock, err := fsx.OpenLockFile(path, recordFileMode)
	if err != nil {
		return nil, err
	}
	if err := lockJournal(ctx, lock); err != nil {
		lock.Close()
		return nil, err
	}
	return func() { lock.Close() }, nil
}

// ForgetUncommittedReveal removes an opening from failed preparation when
// the signer has no pending transaction and the assignment is still executing.
func (c *Client) ForgetUncommittedReveal(ctx context.Context, id [32]byte) error {
	miner, err := c.wallet("")
	if err != nil {
		return err
	}
	unlock, err := c.lockRevealPreparation(ctx, miner)
	if err != nil {
		return err
	}
	defer unlock()

	pending, err := c.hasPendingTransaction(miner)
	if err != nil || pending {
		return err
	}
	assignment, err := c.Assignment(ctx, id, miner.Hex())
	if err != nil || AssignmentPhase(assignment.Phase) != PhaseExecuting {
		return err
	}
	return c.ForgetReveal(ctx, id)
}

func (c *Client) hasPendingTransaction(miner common.Address) (bool, error) {
	path, err := c.journalPath(miner.Hex() + ".pending")
	if err != nil {
		return false, err
	}
	_, err = os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func (c *Client) ForgetReveal(ctx context.Context, id [32]byte) error {
	return c.forgetRecord(ctx, id, revealRecordSuffix)
}

// OpenedJobs returns the jobs this signer opened whose escrow it has not yet settled or recovered.
func (c *Client) OpenedJobs(ctx context.Context) ([][32]byte, error) {
	return c.records(ctx, openedRecordSuffix)
}

func (c *Client) ForgetOpened(ctx context.Context, id [32]byte) error {
	return c.forgetRecord(ctx, id, openedRecordSuffix)
}

func (c *Client) IsDisclosable(ctx context.Context, id [32]byte) (bool, error) {
	return readContract(ctx, c, c.market, c.jobs.PackIsDisclosable(id), c.jobs.UnpackIsDisclosable)
}

func (c *Client) IsAcceptable(ctx context.Context, id, digest [32]byte) (bool, error) {
	return readContract(ctx, c, c.market, c.jobs.PackIsAcceptable(id, digest), c.jobs.UnpackIsAcceptable)
}

// ActiveMiners lists the wallets that hold a confirmed slot of the job.
func (c *Client) ActiveMiners(ctx context.Context, id [32]byte) ([]string, error) {
	round, err := readContract(ctx, c, c.market, c.jobs.PackGetRound(id), c.jobs.UnpackGetRound)
	if err != nil {
		return nil, err
	}
	miners := make([]string, len(round.Arg0))
	for i, miner := range round.Arg0 {
		miners[i] = miner.Hex()
	}
	return miners, nil
}

// Commitments counts the results committed to the job so far.
func (c *Client) Commitments(ctx context.Context, id [32]byte) (int, error) {
	round, err := readContract(ctx, c, c.market, c.jobs.PackGetRound(id), c.jobs.UnpackGetRound)
	return len(round.Arg1), err
}

// Contribution returns the signer's deposit in a job's escrow.
func (c *Client) Contribution(ctx context.Context, id [32]byte) (*big.Int, error) {
	sender, err := c.wallet("")
	if err != nil {
		return nil, err
	}
	return readContract(ctx, c, c.escrow, c.rewards.PackContributions(id, sender), c.rewards.UnpackContributions)
}

// CommissionBasisPoints reads the fee the deployed escrow charges.
func (c *Client) CommissionBasisPoints(ctx context.Context) (*big.Int, error) {
	return readContract(ctx, c, c.escrow, c.rewards.PackCOMMISSIONBPS(), c.rewards.UnpackCOMMISSIONBPS)
}

func (c *Client) ExcuseFailure(ctx context.Context, id [32]byte, miner string) (string, error) {
	address, err := parseAddress(miner)
	if err != nil {
		return "", err
	}
	return c.submit(ctx, c.jobs.PackExcuseFailure(id, address))
}

// Dispute records that a paid miner's delivered result does not match the accepted digest.
func (c *Client) Dispute(ctx context.Context, id [32]byte, miner string, evidence [32]byte) (string, error) {
	address, err := parseAddress(miner)
	if err != nil {
		return "", err
	}
	return c.submit(ctx, c.jobs.PackDispute(id, address, evidence))
}

// RecordDisagreement opens the slot beyond the quorum after the first results disagreed.
func (c *Client) RecordDisagreement(ctx context.Context, id [32]byte) (string, error) {
	return c.submit(ctx, c.jobs.PackRecordDisagreement(id))
}

func (c *Client) WithdrawFunding(ctx context.Context, id [32]byte) (string, error) {
	return c.submit(ctx, c.jobs.PackWithdrawFunding(id))
}

// RememberBonded journals a bonded job this signer holds stake in, with the caller's record of it (where its
// inputs are, what it delivers once paid), so a restarted node still finishes it.
func (c *Client) RememberBonded(ctx context.Context, id [32]byte, record json.RawMessage) error {
	if !json.Valid(record) {
		return errors.New(invalidBondedRecord)
	}
	return c.writeJobRecord(ctx, id, bondedRecordSuffix, record)
}

// UpdateBonded rewrites one job's bonded record from its current content under one hold of the signer's journal
// lock, so writers of different fields cannot lose each other's change. update gets nil when there is no record.
func (c *Client) UpdateBonded(ctx context.Context, id [32]byte, update func(json.RawMessage) (json.RawMessage, error)) error {
	return c.writeSignerJournal(ctx, func(journal signerJournal) error {
		path := journal.recordPath(id, bondedRecordSuffix)
		current, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if current != nil && !json.Valid(current) {
			return errors.New(invalidBondedRecord)
		}
		record, err := update(current)
		if err != nil {
			return err
		}
		if !json.Valid(record) {
			return errors.New(invalidBondedRecord)
		}
		return writeRecord(path, record)
	})
}

// BondedJobs returns the journaled bonded jobs and their records.
func (c *Client) BondedJobs(ctx context.Context) (map[[32]byte]json.RawMessage, error) {
	jobs := map[[32]byte]json.RawMessage{}
	err := c.readJobRecords(ctx, bondedRecordSuffix, func(id [32]byte, path string) error {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !json.Valid(data) {
			return errors.New(invalidBondedRecord)
		}
		jobs[id] = data
		return nil
	})
	if err != nil {
		return nil, err
	}
	return jobs, nil
}

func (c *Client) ForgetBonded(ctx context.Context, id [32]byte) error {
	return c.forgetRecord(ctx, id, bondedRecordSuffix)
}

// MatchingMiners lists the wallets that revealed digest for the job, in the order they committed: the order the
// contract ranks and pays them by.
func (c *Client) MatchingMiners(ctx context.Context, id, digest [32]byte) ([]string, error) {
	round, err := readContract(ctx, c, c.market, c.jobs.PackGetRound(id), c.jobs.UnpackGetRound)
	if err != nil {
		return nil, err
	}
	var matching []string
	for _, miner := range round.Arg1 {
		assignment, err := c.Assignment(ctx, id, miner.Hex())
		if err != nil {
			return nil, err
		}
		if AssignmentPhase(assignment.Phase) == PhaseRevealed && assignment.Digest == digest {
			matching = append(matching, miner.Hex())
		}
	}
	return matching, nil
}
