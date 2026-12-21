//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package sonic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/yohimik/dispat/services/dispat/internal/fsx"
)

const (
	marketplaceBindingSuffix         = ".marketplace"
	marketplaceJournalSeparator      = "."
	signerJournalLockSuffix          = ".lock"
	heldRecordNamesShownCount        = 3
	heldRecordNamesSeparator         = ", "
	invalidJournalBindingErrorFormat = "the Sonic journal binding %s does not name a marketplace address"
	signerJournalLockErrorFormat     = "the Sonic journal lock %s was not taken: %w"
	heldRecordNamesFormat            = " (%s)"
	heldRecordNamesMoreFormat        = " (%s and %d more)"
	foreignJournalErrorFormat        = "the Sonic journal %s holds %d job records%s and %d unfinished jury cases of marketplace %s for signer %s on chain %s, and this command uses marketplace %s: let them finish or time out with that marketplace, or sign with another key"
)

// signerJournalLockWait bounds the wait for the signer's journal lock, which is held only for file operations: a
// longer wait means a stuck holder. A variable so that a test can shorten it.
var signerJournalLockWait = 30 * time.Second

// marketplaceJournalSuffixes are a signer's journals that describe one marketplace as a whole: the juror's duty state
// and the miner's exposure ledger. Each marketplace keeps its own, named after it.
var marketplaceJournalSuffixes = []string{dutyJournalSuffix, exposureJournalSuffix}

// ForeignJournalError refuses a marketplace whose signer's journal on the chain another marketplace still holds.
// Commands that journal stop at their start on it, and on nothing else the journal reports then.
type ForeignJournalError struct {
	message string
}

func (e *ForeignJournalError) Error() string { return e.message }

// jobRecordSuffixes are the per-job records a signer journals; only these hold the journal.
var jobRecordSuffixes = []string{openedRecordSuffix, revealRecordSuffix, bondedRecordSuffix, voteRecordSuffix}

// signerJournal is a signer's journal on this client's chain while the client holds its lock and the binding names
// the client's marketplace.
type signerJournal struct {
	client *Client
	dir    string
	sender common.Address
}

// journalHold is what a marketplace's part of a signer's journal still has to finish.
type journalHold struct {
	records []string
	cases   int
}

func (h journalHold) isHeld() bool { return len(h.records) > 0 || h.cases > 0 }

// BindJournal ties the signer's journal on the configured chain to the configured marketplace, or answers why
// another marketplace there still holds it. It reads no chain: a command that journals calls it at its start, so
// the refusal stops the command before anything is signed.
func BindJournal(ctx context.Context, cfg Config) error {
	market, err := parseAddress(cfg.Marketplace)
	if err != nil {
		return err
	}
	client := &Client{cfg: cfg, chainID: new(big.Int).SetUint64(cfg.ChainID), market: market}
	return client.useSignerJournal(ctx, func(signerJournal) error { return nil })
}

// useSignerJournal runs use on the signer's journal, bound to this client's marketplace, under the journal's lock.
// The binding is read again on every use: another process, or another client of this one, may have moved it since,
// and a record must never be written for a marketplace the binding no longer names. The lock is held only for
// these file operations, never across a transaction, so a wait longer than signerJournalLockWait means a stuck
// holder rather than a busy one.
func (c *Client) useSignerJournal(ctx context.Context, use func(signerJournal) error) error {
	sender, err := c.wallet("")
	if err != nil {
		return err
	}
	dir, err := c.journalDir()
	if err != nil {
		return err
	}
	journal := signerJournal{client: c, dir: dir, sender: sender}
	unlock, err := journal.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	if err := journal.bind(); err != nil {
		return err
	}
	return use(journal)
}

// lock takes the signer's journal lock. A folder that refuses the lock file is one this process cannot write a
// record in either, so it is read without the lock: a listing of a bound journal still works there.
func (j signerJournal) lock(ctx context.Context) (func(), error) {
	path := j.file(j.sender.Hex() + signerJournalLockSuffix)
	file, err := fsx.OpenLockFile(path, recordFileMode)
	if isUnwritableJournal(err) {
		return func() {}, nil
	}
	if err != nil {
		return nil, fmt.Errorf(signerJournalLockErrorFormat, path, err)
	}
	ctx, cancel := context.WithTimeout(ctx, signerJournalLockWait)
	defer cancel()
	if err := fsx.LockExclusive(ctx, file); err != nil {
		return nil, errors.Join(fmt.Errorf(signerJournalLockErrorFormat, path, err), file.Close())
	}
	return func() {
		fsx.UnlockExclusive(file)
		_ = file.Close()
	}, nil
}

func isUnwritableJournal(err error) bool {
	return errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EROFS)
}

// bind ties a signer's per-job records on one chain to one marketplace. Their names carry the chain, the signer and
// the job but not the marketplace, so two deployments on one chain would otherwise list, reveal, dispute and report
// each other's jobs. Records that can still end hold the journal: per-job records and a duty state with unfinished
// cases. A journal holding none moves to the marketplace that uses it, which is how a redeployed marketplace on the
// same chain takes over. A journal written before the binding is adopted by the first marketplace that opens it, and
// so are its unnamed duty state and exposure ledger. The binding is written only when it changes, so a bound journal
// is read in a folder this process cannot write.
func (j signerJournal) bind() error {
	path := j.file(j.sender.Hex() + marketplaceBindingSuffix)
	owner, isBound, err := readJournalBinding(path)
	if err != nil {
		return err
	}
	if !isBound {
		owner = j.client.market
	}
	if err := j.adoptUnnamedJournals(owner); err != nil {
		return err
	}
	if isBound && owner == j.client.market {
		return nil
	}
	if isBound {
		if err := j.refuseHeldJournal(owner); err != nil {
			return err
		}
	}
	return writeRecord(path, j.client.market.Hex())
}

// readJournalBinding is the marketplace the binding names, and whether there is one yet.
func readJournalBinding(path string) (common.Address, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return common.Address{}, false, nil
	}
	if err != nil {
		return common.Address{}, false, err
	}
	var bound string
	if err := json.Unmarshal(data, &bound); err != nil || !common.IsHexAddress(bound) {
		return common.Address{}, false, fmt.Errorf(invalidJournalBindingErrorFormat, path)
	}
	return common.HexToAddress(bound), true, nil
}

// adoptUnnamedJournals gives the duty state and the exposure ledger an earlier build kept under the signer alone to
// the marketplace the journal is bound to. Only success is remembered, so a failed attempt is tried again by the
// next use. A named journal is never replaced by an unnamed one, and an unnamed one another process adopted first
// counts as adopted.
func (j signerJournal) adoptUnnamedJournals(owner common.Address) error {
	if j.client.unnamedJournalsAdopted.Load() {
		return nil
	}
	for _, suffix := range marketplaceJournalSuffixes {
		unnamed := j.file(j.sender.Hex() + suffix)
		named := j.marketplacePath(owner, suffix)
		if !isRegularFile(unnamed) || isRegularFile(named) {
			continue
		}
		err := os.Rename(unnamed, named)
		if errors.Is(err, os.ErrNotExist) && isRegularFile(named) {
			continue
		}
		if err != nil {
			return err
		}
		if err := syncJournal(named); err != nil {
			return err
		}
	}
	j.client.unnamedJournalsAdopted.Store(true)
	return nil
}

func isRegularFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

// refuseHeldJournal refuses this client's marketplace while the bound one still has jobs or jury cases to finish.
func (j signerJournal) refuseHeldJournal(owner common.Address) error {
	hold, err := j.hold(owner)
	if err != nil || !hold.isHeld() {
		return err
	}
	c := j.client
	return &ForeignJournalError{message: fmt.Sprintf(foreignJournalErrorFormat, j.dir, len(hold.records),
		formatHeldRecordNames(hold.records), hold.cases, owner.Hex(), j.sender.Hex(), c.chainID, c.market.Hex())}
}

// formatHeldRecordNames names the first records that hold a journal, so the user can find them.
func formatHeldRecordNames(names []string) string {
	if len(names) == 0 {
		return ""
	}
	if len(names) <= heldRecordNamesShownCount {
		return fmt.Sprintf(heldRecordNamesFormat, strings.Join(names, heldRecordNamesSeparator))
	}
	shown := strings.Join(names[:heldRecordNamesShownCount], heldRecordNamesSeparator)
	return fmt.Sprintf(heldRecordNamesMoreFormat, shown, len(names)-heldRecordNamesShownCount)
}

// hold lists the signer's per-job records on this chain and counts the unfinished cases of the bound marketplace's
// duty state. A file that is not a record, such as the temporary file of a write a killed process left, holds
// nothing.
func (j signerJournal) hold(owner common.Address) (journalHold, error) {
	entries, err := os.ReadDir(j.dir)
	if err != nil {
		return journalHold{}, err
	}
	var hold journalHold
	for _, entry := range entries {
		if _, _, ok := j.parseRecordName(entry); ok {
			hold.records = append(hold.records, entry.Name())
		}
	}
	state, err := readDutyState(j.marketplacePath(owner, dutyJournalSuffix))
	hold.cases = len(state.Cases)
	return hold, err
}

// parseRecordName reads a directory entry as one of the signer's per-job records on this chain.
func (j signerJournal) parseRecordName(entry os.DirEntry) ([32]byte, string, bool) {
	if !entry.Type().IsRegular() {
		return [32]byte{}, "", false
	}
	name, ok := strings.CutPrefix(entry.Name(), j.recordPrefix())
	if !ok {
		return [32]byte{}, "", false
	}
	for _, suffix := range jobRecordSuffixes {
		raw, ok := strings.CutSuffix(name, suffix)
		if !ok {
			continue
		}
		id, err := parseHash(raw)
		if err != nil {
			return [32]byte{}, "", false
		}
		return id, suffix, true
	}
	return [32]byte{}, "", false
}

// records lists the job IDs this signer journaled with the given suffix.
func (j signerJournal) records(suffix string) ([][32]byte, error) {
	entries, err := os.ReadDir(j.dir)
	if err != nil {
		return nil, err
	}
	var ids [][32]byte
	for _, entry := range entries {
		id, recordSuffix, ok := j.parseRecordName(entry)
		if !ok || recordSuffix != suffix {
			continue
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (j signerJournal) recordPrefix() string {
	return j.client.chainID.String() + recordSeparator + j.sender.Hex() + recordSeparator
}

// recordPath names one job's record.
func (j signerJournal) recordPath(id [32]byte, suffix string) string {
	return j.file(j.sender.Hex() + recordSeparator + common.Hash(id).Hex() + suffix)
}

// marketplacePath names a journal of one marketplace: the signer, then the marketplace.
func (j signerJournal) marketplacePath(marketplace common.Address, suffix string) string {
	return j.file(j.sender.Hex() + marketplaceJournalSeparator + marketplace.Hex() + suffix)
}

func (j signerJournal) file(name string) string { return j.client.journalFile(j.dir, name) }
