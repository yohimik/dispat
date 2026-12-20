//go:build !tinygo

package sonic

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/yohimik/dispat/services/dispat/internal/fsx"
)

const (
	revealRecordSuffix   = ".reveal"
	openedRecordSuffix   = ".opened"
	bondedRecordSuffix   = ".bonded"
	invalidBondedRecord  = "Sonic bonded job record is invalid"
	recordSeparator      = "-"
	recordFileMode       = 0600
	invalidRevealRecord  = "Sonic reveal record does not hold a nonzero digest and salt"
	journalListingSuffix = "probe"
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

func (c *Client) recordPath(id [32]byte, suffix string) (string, error) {
	sender, err := c.journalSigner()
	if err != nil {
		return "", err
	}
	return c.journalPath(sender.Hex() + recordSeparator + common.Hash(id).Hex() + suffix)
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

func (c *Client) forgetRecord(id [32]byte, suffix string) error {
	path, err := c.recordPath(id, suffix)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return syncJournal(path)
}

// records lists the job IDs this signer journaled with the given suffix.
func (c *Client) records(suffix string) ([][32]byte, error) {
	sender, err := c.journalSigner()
	if err != nil {
		return nil, err
	}
	probe, err := c.journalPath(journalListingSuffix)
	if err != nil {
		return nil, err
	}
	prefix := c.chainID.String() + recordSeparator + sender.Hex() + recordSeparator
	entries, err := os.ReadDir(filepath.Dir(probe))
	if err != nil {
		return nil, err
	}
	var ids [][32]byte
	for _, entry := range entries {
		name, ok := strings.CutPrefix(entry.Name(), prefix)
		if !ok || !entry.Type().IsRegular() {
			continue
		}
		raw, ok := strings.CutSuffix(name, suffix)
		if !ok {
			continue
		}
		id, err := parseHash(raw)
		if err != nil {
			continue
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// PendingReveals returns the commitments this signer made and has not yet disclosed.
func (c *Client) PendingReveals() ([]Result, error) {
	ids, err := c.records(revealRecordSuffix)
	if err != nil {
		return nil, err
	}
	results := make([]Result, 0, len(ids))
	for _, id := range ids {
		path, err := c.recordPath(id, revealRecordSuffix)
		if err != nil {
			return nil, err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var record revealRecord
		if json.Unmarshal(data, &record) != nil || record.Digest == (common.Hash{}) || record.Salt == (common.Hash{}) {
			return nil, errors.New(invalidRevealRecord)
		}
		results = append(results, Result{JobID: id, Digest: record.Digest, Salt: record.Salt})
	}
	return results, nil
}

func (c *Client) ForgetReveal(id [32]byte) error { return c.forgetRecord(id, revealRecordSuffix) }

// OpenedJobs returns the jobs this signer opened whose escrow it has not yet settled or recovered.
func (c *Client) OpenedJobs() ([][32]byte, error) { return c.records(openedRecordSuffix) }

func (c *Client) ForgetOpened(id [32]byte) error { return c.forgetRecord(id, openedRecordSuffix) }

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
func (c *Client) RememberBonded(id [32]byte, record json.RawMessage) error {
	if !json.Valid(record) {
		return errors.New(invalidBondedRecord)
	}
	path, err := c.recordPath(id, bondedRecordSuffix)
	if err != nil {
		return err
	}
	return writeRecord(path, record)
}

// BondedJobs returns the journaled bonded jobs and their records.
func (c *Client) BondedJobs() (map[[32]byte]json.RawMessage, error) {
	ids, err := c.records(bondedRecordSuffix)
	if err != nil {
		return nil, err
	}
	jobs := make(map[[32]byte]json.RawMessage, len(ids))
	for _, id := range ids {
		path, err := c.recordPath(id, bondedRecordSuffix)
		if err != nil {
			return nil, err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if !json.Valid(data) {
			return nil, errors.New(invalidBondedRecord)
		}
		jobs[id] = data
	}
	return jobs, nil
}

func (c *Client) ForgetBonded(id [32]byte) error { return c.forgetRecord(id, bondedRecordSuffix) }
