// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

// The tree listing memo. The first node reads the tree of one task's outputs
// at every point where it checks the signed manifest against it: before it
// accepts the Result, again as the claim's own proof, for the ledger record,
// and when it admits the outputs. A listing named by the exact ID of an object
// is the same each time, blob sizes included, for as long as the store holds
// the tree and its blobs, so a store that keeps an object memo keeps the last
// small ones and every check still compares every entry.
//
// Only a listing git finished is kept, only until the store collects its
// garbage, and only under an object ID of the store's own hash: a name that can
// move is listed each time.

import (
	"context"

	"github.com/yohimik/kit/pkg/logger"
)

const (
	// treeListingMemoMaximumBytes bounds what all kept listings weigh. A full
	// memo is emptied and filled again, as the parents' memo is.
	treeListingMemoMaximumBytes = 4 << 20
	// treeListingMaximumBytes is the largest single listing kept, a few
	// thousand files: a larger one costs git far more than starting it does.
	treeListingMaximumBytes    = 1 << 20
	treeListingEntryFixedBytes = 256

	treeListingRememberedMessage = "tree listing answered from memory"
	treeListingLogField          = "tree"
)

// treeListing is one listing on its way into the memo: the entries seen so
// far, dropped as soon as they weigh more than a kept listing may.
type treeListing struct {
	entries []TreeEntry
	bytes   int
	isLarge bool
}

// record keeps the entry and hands it on to visit, whose error it answers.
func (l *treeListing) record(visit func(TreeEntry) error) func(TreeEntry) error {
	return func(entry TreeEntry) error {
		l.bytes += treeListingEntryFixedBytes + len(entry.Name)
		if l.bytes > treeListingMaximumBytes {
			l.entries, l.isLarge = nil, true
		}
		if !l.isLarge {
			l.entries = append(l.entries, entry)
		}
		return visit(entry)
	}
}

// treeListing answers a kept listing. Its entries are shared and read only.
func (m *objectMemo) treeListing(oid string) ([]TreeEntry, bool) {
	if m == nil {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	listing, ok := m.listings[oid]
	return listing.entries, ok
}

func (m *objectMemo) rememberTreeListing(oid string, listing treeListing) {
	if m == nil || listing.isLarge {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, isKept := m.listings[oid]; isKept {
		return
	}
	charge := listing.bytes + treeListingEntryFixedBytes
	if m.listingBytes+charge > treeListingMemoMaximumBytes {
		clear(m.listings)
		m.listingBytes = 0
	}
	m.listings[oid] = listing
	m.listingBytes += charge
}

// forgetTreeListings drops every listing, because the objects they describe
// may be gone.
func (m *objectMemo) forgetTreeListings() {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	clear(m.listings)
	m.listingBytes = 0
}

// isOwnObjectID reports whether git reads name as an object ID of this store
// and nothing else. A name as long as the other hash's ids is a branch or an
// abbreviation here, and may mean another object the next time. A store whose
// hash cannot be read has no such name.
func (c *LocalGitx) isOwnObjectID(ctx context.Context, name string) bool {
	if !transportOID(name) {
		return false
	}
	format, err := c.resolveObjectFormat(ctx)
	if err != nil {
		return false
	}
	return (len(name) == transportSHA256IDCharactersCount) == (format == transportObjectFormatSHA256)
}

// visitTreeEntries hands kept entries to visit as a listing would, stopping at
// the first error.
func visitTreeEntries(entries []TreeEntry, visit func(TreeEntry) error) error {
	for _, entry := range entries {
		if err := visit(entry); err != nil {
			return err
		}
	}
	return nil
}

// ListTreeOnce is ListTree for a caller that compares one immutable tree more
// than once: a store that keeps an object memo asks git for a small tree the
// first time only, on its shared reader when the tree is small. Every call
// still visits every entry.
func (p *Plumbing) ListTreeOnce(ctx context.Context, tree string, visit func(TreeEntry) error) {
	if p.err != nil {
		return
	}
	memo := p.git.objectMemo()
	if entries, isKept := memo.treeListing(tree); isKept && ctx.Err() == nil {
		if log := gitLogger(p.git.Log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
			log.Trace(treeListingRememberedMessage,
				logger.Str(treeListingLogField, tree),
			)
		}
		p.fail(visitTreeEntries(entries, visit))
		return
	}
	if memo != nil && p.git.isOwnObjectID(ctx, tree) {
		if listing, isListed := p.git.listTreeOnSharedReader(ctx, tree); isListed {
			p.fail(visitTreeEntries(listing.entries, visit))
			if p.err == nil {
				memo.rememberTreeListing(tree, listing)
			}
			return
		}
	}
	listing := &treeListing{}
	p.ListTree(ctx, tree, listing.record(visit))
	if p.err == nil && memo != nil && !listing.isLarge && p.git.isOwnObjectID(ctx, tree) {
		memo.rememberTreeListing(tree, *listing)
	}
}
