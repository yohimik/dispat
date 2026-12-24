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
	"github.com/yohimik/kit/pkg/clock"
)

const (
	marketplaceBindingSuffix         = ".marketplace"
	marketplaceJournalSeparator      = "."
	signerJournalLockSuffix          = ".lock"
	heldRecordNamesShownCount        = 3
	heldRecordNamesSeparator         = ", "
	invalidJournalBindingErrorFormat = "the Sonic journal binding %s does not name a marketplace address"
	signerJournalLockErrorFormat     = "the Sonic journal lock %s was not taken: %w"
	journalWriteProbePattern         = ".write-probe-*"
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

// signerJournal is a signer's journal on this client's chain as one operation sees it: for a write, under its lock
// and bound to the client's marketplace; for a read, this marketplace's view of it.
type signerJournal struct {
	client *Client
	dir    string
	sender common.Address
	// readsUnnamed is whether a read sees the unnamed journals of an earlier build.
	readsUnnamed bool
}

// journalHold is what a marketplace's part of a signer's journal still has to finish.
type journalHold struct {
	records []string
	cases   int
}

func (h journalHold) isHeld() bool { return len(h.records) > 0 || h.cases > 0 }

// UnboundJournal is a signer's journal that holds job records written before it was bound to a marketplace: the
// first marketplace that writes to it takes them. Records is zero where the journal is bound, empty or absent.
type UnboundJournal struct {
	Dir     string
	Signer  common.Address
	Records int
}

// CheckJournal answers why another marketplace on the configured chain still holds the signer's journal, or
// nothing, and reports the job records of a journal that is not bound yet, so the command can warn of them. It
// reads no chain and writes nothing: a command that journals calls it at its start, so the refusal stops the
// command before anything is signed, and a command that then opens no job leaves the journal as it found it.
func CheckJournal(ctx context.Context, cfg Config) (UnboundJournal, error) {
	market, err := parseAddress(cfg.Marketplace)
	if err != nil {
		return UnboundJournal{}, err
	}
	client := &Client{cfg: cfg, chainID: new(big.Int).SetUint64(cfg.ChainID), market: market}
	var unbound UnboundJournal
	err = client.readSignerJournal(ctx, func(j signerJournal) error {
		_, isBound, err := readJournalBinding(j.file(j.sender.Hex() + marketplaceBindingSuffix))
		if err != nil || isBound {
			return err
		}
		hold, err := j.hold(j.client.market)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		unbound = UnboundJournal{Dir: j.dir, Signer: j.sender, Records: len(hold.records)}
		return err
	})
	if err != nil {
		return UnboundJournal{}, err
	}
	return unbound, nil
}

// writeSignerJournal runs write on the signer's journal, bound to this client's marketplace, under the journal's
// lock. The binding is read again on every write: another process, or another client of this one, may have moved it
// since, and a record must never be written for a marketplace the binding no longer names. The lock is held only for
// these file operations, never across a transaction, so a wait longer than signerJournalLockWait means a stuck
// holder rather than a busy one. A write never goes on without the lock.
func (c *Client) writeSignerJournal(ctx context.Context, write func(signerJournal) error) error {
	sender, err := c.wallet("")
	if err != nil {
		return err
	}
	dir, err := c.journalDir()
	if err != nil {
		return err
	}
	journal := signerJournal{client: c, dir: dir, sender: sender}
	file, err := fsx.OpenLockFile(journal.lockPath(), recordFileMode)
	if err != nil {
		return fmt.Errorf(signerJournalLockErrorFormat, journal.lockPath(), err)
	}
	unlock, err := journal.lock(ctx, file)
	if err != nil {
		return err
	}
	defer unlock()
	if err := journal.bind(); err != nil {
		return err
	}
	return write(journal)
}

// readSignerJournal runs read on this marketplace's view of the signer's journal and binds nothing: a read creates
// no folder, lock file or binding and never moves the binding. It refuses only where another marketplace still holds
// the journal. It takes the lock where its file exists; where that file cannot be opened it reads without it only in
// a folder that refuses every write, where no record can change under it.
func (c *Client) readSignerJournal(ctx context.Context, read func(signerJournal) error) error {
	sender, err := c.wallet("")
	if err != nil {
		return err
	}
	dir, isPresent, err := c.existingJournalDir()
	if err != nil {
		return err
	}
	journal := signerJournal{client: c, dir: dir, sender: sender, readsUnnamed: true}
	if !isPresent {
		return read(journal)
	}
	unlock, err := journal.lockForReading(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	journal, err = journal.view()
	if err != nil {
		return err
	}
	return read(journal)
}

func (j signerJournal) lockPath() string { return j.file(j.sender.Hex() + signerJournalLockSuffix) }

// lock waits, until ctx ends or signerJournalLockWait passes, for the lock on file, and answers how to release it.
func (j signerJournal) lock(ctx context.Context, file *os.File) (func(), error) {
	ctx, cancel := context.WithTimeout(ctx, signerJournalLockWait)
	defer cancel()
	if err := fsx.LockExclusive(ctx, clock.System{}, file); err != nil {
		return nil, errors.Join(fmt.Errorf(signerJournalLockErrorFormat, j.lockPath(), err), file.Close())
	}
	return func() {
		fsx.UnlockExclusive(file)
		_ = file.Close()
	}, nil
}

// lockForReading takes the lock for a read without creating its file. No lock file means that nothing which takes
// the lock wrote here yet.
func (j signerJournal) lockForReading(ctx context.Context) (func(), error) {
	file, err := os.OpenFile(j.lockPath(), os.O_RDWR, 0)
	if errors.Is(err, os.ErrNotExist) || err != nil && isUnwritableFolder(j.dir, err) {
		return func() {}, nil
	}
	if err != nil {
		return nil, fmt.Errorf(signerJournalLockErrorFormat, j.lockPath(), err)
	}
	return j.lock(ctx, file)
}

// isUnwritableFolder reports a journal folder that refuses every write, judged by the error that refused the lock
// file and by creating and removing one probe file.
func isUnwritableFolder(dir string, refusal error) bool {
	if errors.Is(refusal, syscall.EROFS) {
		return true
	}
	if !errors.Is(refusal, os.ErrPermission) {
		return false
	}
	probe, err := os.CreateTemp(dir, journalWriteProbePattern)
	if err != nil {
		return errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EROFS)
	}
	_ = probe.Close()
	_ = os.Remove(probe.Name())
	return false
}

// view is this marketplace's view of the journal: the refusal where another marketplace still holds it, its own
// records and journals otherwise. The unnamed journals of an earlier build are part of the view where a write by
// this marketplace would adopt them: where the binding names it, or where there is none yet.
func (j signerJournal) view() (signerJournal, error) {
	owner, isBound, err := readJournalBinding(j.file(j.sender.Hex() + marketplaceBindingSuffix))
	if err != nil {
		return j, err
	}
	if !isBound || owner == j.client.market {
		return j, nil
	}
	j.readsUnnamed = false
	return j, j.refuseHeldJournal(owner)
}

// marketplaceReadPath names the journal of this marketplace a read uses: its own, or the unnamed one of an earlier
// build that its first write would adopt.
func (j signerJournal) marketplaceReadPath(suffix string) string {
	named := j.marketplacePath(j.client.market, suffix)
	unnamed := j.file(j.sender.Hex() + suffix)
	if j.readsUnnamed && !isRegularFile(named) && isRegularFile(unnamed) {
		return unnamed
	}
	return named
}

// bind ties a signer's per-job records on one chain to one marketplace. Their names carry the chain, the signer and
// the job but not the marketplace, so two deployments on one chain would otherwise list, reveal, dispute and report
// each other's jobs. Records that can still end hold the journal: per-job records and a duty state with unfinished
// cases. A journal holding none moves to the marketplace that uses it, which is how a redeployed marketplace on the
// same chain takes over. A journal written before the binding is adopted by the first marketplace that opens it, and
// so are its unnamed duty state and exposure ledger, at its first write. The binding is written only when it changes.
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
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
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
