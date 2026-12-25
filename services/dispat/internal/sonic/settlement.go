//go:build !tinygo

package sonic

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"os"

	"github.com/ethereum/go-ethereum/common"
	"github.com/yohimik/dispat/services/dispat/internal/fsx"
)

const (
	revealRecordSuffix  = ".reveal"
	openedRecordSuffix  = ".opened"
	bondedRecordSuffix  = ".bonded"
	invalidBondedRecord = "Sonic bonded job record is invalid"
	recordSeparator     = "-"
	recordFileMode      = 0600
	invalidRevealRecord = "Sonic reveal record does not hold a nonzero digest and salt"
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

type revealRecord struct {
	Digest, Salt common.Hash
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

// PendingReveals returns the commitments this signer made and has not yet disclosed.
func (c *Client) PendingReveals(ctx context.Context) ([]Result, error) {
	results := []Result{}
	err := c.readJobRecords(ctx, revealRecordSuffix, func(id [32]byte, path string) error {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var record revealRecord
		if json.Unmarshal(data, &record) != nil || record.Digest == (common.Hash{}) || record.Salt == (common.Hash{}) {
			return errors.New(invalidRevealRecord)
		}
		results = append(results, Result{JobID: id, Digest: record.Digest, Salt: record.Salt})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return results, nil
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
