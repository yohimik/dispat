// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package sonic

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ethereum/go-ethereum/common"
)

const (
	marketplaceBindingSuffix         = ".marketplace"
	marketplaceJournalSeparator      = "."
	invalidJournalBindingErrorFormat = "the Sonic journal binding %s does not name a marketplace address"
	foreignJournalErrorFormat        = "the Sonic journal %s holds %d job records and %d unfinished jury cases of marketplace %s for signer %s on chain %s, and this command uses marketplace %s: let them finish or time out with that marketplace, or sign with another key"
)

// marketplaceJournalSuffixes are a signer's journals that describe one marketplace as a whole: the juror's duty state
// and the miner's exposure ledger. Each marketplace keeps its own, named after it.
var marketplaceJournalSuffixes = []string{dutyJournalSuffix, exposureJournalSuffix}

// journalHold is what a marketplace's part of a signer's journal still has to finish.
type journalHold struct {
	records, cases int
}

func (h journalHold) isHeld() bool { return h.records > 0 || h.cases > 0 }

// journalSigner is the signer whose journal this client reads and writes, once that journal is bound to this
// client's marketplace.
func (c *Client) journalSigner() (common.Address, error) {
	sender, err := c.wallet("")
	if err != nil {
		return common.Address{}, err
	}
	c.binding.Do(func() { c.bindingErr = c.bindSignerJournal(sender) })
	return sender, c.bindingErr
}

// bindSignerJournal ties a signer's per-job records on one chain to one marketplace. Their names carry the chain,
// the signer and the job but not the marketplace, so two deployments on one chain would otherwise list, reveal,
// dispute and report each other's jobs. Records that can still end hold the journal: per-job records and a duty
// state with unfinished cases. A journal holding none moves to the marketplace that uses it, which is how a
// redeployed marketplace on the same chain takes over. A journal written before the binding is adopted by the
// first marketplace that opens it, and so are its unnamed duty state and exposure ledger.
func (c *Client) bindSignerJournal(sender common.Address) error {
	path, err := c.journalPath(sender.Hex() + marketplaceBindingSuffix)
	if err != nil {
		return err
	}
	owner, err := readJournalBinding(path, c.market)
	if err != nil {
		return err
	}
	if err := c.adoptUnnamedJournals(sender, owner); err != nil {
		return err
	}
	if owner == c.market {
		return writeRecord(path, c.market.Hex())
	}
	hold, err := c.signerJournalHold(sender, owner)
	if err != nil {
		return err
	}
	if hold.isHeld() {
		dir, err := c.journalDir()
		if err != nil {
			return err
		}
		return fmt.Errorf(foreignJournalErrorFormat, dir, hold.records, hold.cases, owner.Hex(), sender.Hex(), c.chainID, c.market.Hex())
	}
	return writeRecord(path, c.market.Hex())
}

// readJournalBinding is the marketplace the binding names, or fallback when there is no binding yet.
func readJournalBinding(path string, fallback common.Address) (common.Address, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return fallback, nil
	}
	if err != nil {
		return common.Address{}, err
	}
	var bound string
	if err := json.Unmarshal(data, &bound); err != nil || !common.IsHexAddress(bound) {
		return common.Address{}, fmt.Errorf(invalidJournalBindingErrorFormat, path)
	}
	return common.HexToAddress(bound), nil
}

// adoptUnnamedJournals gives the duty state and the exposure ledger an earlier build kept under the signer alone to
// the marketplace the journal is bound to, once.
func (c *Client) adoptUnnamedJournals(sender, owner common.Address) error {
	for _, suffix := range marketplaceJournalSuffixes {
		unnamed, err := c.journalPath(sender.Hex() + suffix)
		if err != nil {
			return err
		}
		named, err := c.marketplaceJournalPath(sender, owner, suffix)
		if err != nil {
			return err
		}
		if !isRegularFile(unnamed) || isRegularFile(named) {
			continue
		}
		if err := os.Rename(unnamed, named); err != nil {
			return err
		}
		if err := syncJournal(named); err != nil {
			return err
		}
	}
	return nil
}

func isRegularFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

// signerJournalHold counts the per-job records of the signer on this chain and the unfinished cases of the bound
// marketplace's duty state.
func (c *Client) signerJournalHold(sender, owner common.Address) (journalHold, error) {
	dir, err := c.journalDir()
	if err != nil {
		return journalHold{}, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return journalHold{}, err
	}
	var hold journalHold
	recordPrefix := c.chainID.String() + recordSeparator + sender.Hex() + recordSeparator
	for _, entry := range entries {
		if entry.Type().IsRegular() && strings.HasPrefix(entry.Name(), recordPrefix) {
			hold.records++
		}
	}
	duty, err := c.marketplaceJournalPath(sender, owner, dutyJournalSuffix)
	if err != nil {
		return journalHold{}, err
	}
	state, err := readDutyState(duty)
	hold.cases = len(state.Cases)
	return hold, err
}

// marketplaceJournalPath names a journal of one marketplace: the signer, then the marketplace.
func (c *Client) marketplaceJournalPath(sender, marketplace common.Address, suffix string) (string, error) {
	return c.journalPath(sender.Hex() + marketplaceJournalSeparator + marketplace.Hex() + suffix)
}

func (c *Client) journalDir() (string, error) {
	probe, err := c.journalPath(journalListingSuffix)
	if err != nil {
		return "", err
	}
	return filepath.Dir(probe), nil
}
