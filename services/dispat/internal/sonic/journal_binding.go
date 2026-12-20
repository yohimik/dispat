// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package sonic

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ethereum/go-ethereum/common"
)

const (
	marketplaceBindingSuffix         = ".marketplace"
	invalidJournalBindingErrorFormat = "the Sonic journal binding %s does not name a marketplace address"
	foreignJournalErrorFormat        = "the Sonic journal of signer %s on chain %s holds jobs of marketplace %s, and this command uses marketplace %s: finish them with that marketplace or sign with another key"
)

// signerJournalSuffixes are the files of one signer that describe a marketplace's jobs, beside its per-job records.
// The pending-transaction journal is the account's on the whole chain and is shared on purpose.
var signerJournalSuffixes = []string{dutyJournalSuffix, exposureJournalSuffix}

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

// bindSignerJournal ties a signer's journal on one chain to one marketplace. File names carry the chain and the
// signer but not the marketplace, so two deployments on one chain would otherwise read, reveal, dispute and report
// each other's jobs. A journal that holds no job may move to another marketplace; one that holds jobs is refused.
// A journal written before the binding existed is adopted by the first marketplace that opens it.
func (c *Client) bindSignerJournal(sender common.Address) error {
	path, err := c.journalPath(sender.Hex() + marketplaceBindingSuffix)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return writeRecord(path, c.market.Hex())
	}
	if err != nil {
		return err
	}
	var bound string
	if err := json.Unmarshal(data, &bound); err != nil || !common.IsHexAddress(bound) {
		return fmt.Errorf(invalidJournalBindingErrorFormat, path)
	}
	owner := common.HexToAddress(bound)
	if owner == c.market {
		return nil
	}
	held, err := c.isSignerJournalHeld(sender)
	if err != nil {
		return err
	}
	if held {
		return fmt.Errorf(foreignJournalErrorFormat, sender.Hex(), c.chainID, owner.Hex(), c.market.Hex())
	}
	return writeRecord(path, c.market.Hex())
}

// isSignerJournalHeld reports whether the signer's journal on this chain still describes any job.
func (c *Client) isSignerJournalHeld(sender common.Address) (bool, error) {
	probe, err := c.journalPath(journalListingSuffix)
	if err != nil {
		return false, err
	}
	signerPrefix := c.chainID.String() + recordSeparator + sender.Hex()
	entries, err := os.ReadDir(filepath.Dir(probe))
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		rest, isSigners := strings.CutPrefix(entry.Name(), signerPrefix)
		if isSigners && entry.Type().IsRegular() && isJobJournalName(rest) {
			return true, nil
		}
	}
	return false, nil
}

// isJobJournalName reports a per-job record or a job-describing journal, given the file name after the signer.
func isJobJournalName(rest string) bool {
	return strings.HasPrefix(rest, recordSeparator) || slices.Contains(signerJournalSuffixes, rest)
}
