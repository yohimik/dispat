// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

// The immutable object memo. A commit's parents are part of the commit's
// content, and the object ID is a digest of that content, so the parents read
// once for an exact commit ID are its parents for the rest of the process. A
// coordinating process walks the same ledger and task-ref commits many times
// (every ancestry check, every first-parent replay, every fetched-commit
// check), and each walk otherwise starts one git process. Nothing keyed by a
// ref name or a revision expression is kept: those move, and every read of a
// ref stays a fresh read. Protocol trees and documents have their own bounded
// cache in the mailbox (execution/mailbox_cache.go).

import (
	"context"
	"slices"
	"sync"
)

const (
	// objectMemoMaxParentEntries bounds the commits whose parents are kept.
	// A full memo is emptied and filled again, so memory stays bounded however
	// long the process serves.
	objectMemoMaxParentEntries = 1 << 15
)

// objectMemo holds the parents of exact, content-addressed commits and the
// listings of exact trees (tree_listing_memo.go).
type objectMemo struct {
	mu           sync.Mutex
	parents      map[string][]string
	listings     map[string]treeListing
	listingBytes int
}

func newObjectMemo() *objectMemo {
	return &objectMemo{parents: make(map[string][]string), listings: make(map[string]treeListing)}
}

// RememberImmutableObjects makes this repository keep the parents it reads of
// exact commit IDs and the listings it reads of exact trees. It is for the
// long-lived stores of a coordinating process; a call after the first changes
// nothing.
func (c *LocalGitx) RememberImmutableObjects() {
	c.memoMu.Lock()
	defer c.memoMu.Unlock()
	if c.memo == nil {
		c.memo = newObjectMemo()
		c.batch = newObjectBatch()
	}
}

// objectMemo is this repository's memo, or nil when it keeps none.
func (c *LocalGitx) objectMemo() *objectMemo {
	c.memoMu.Lock()
	defer c.memoMu.Unlock()
	return c.memo
}

func (m *objectMemo) commitParents(oid string) ([]string, bool) {
	if m == nil {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	parents, ok := m.parents[oid]
	return slices.Clone(parents), ok
}

func (m *objectMemo) rememberCommitParents(oid string, parents []string) {
	if m == nil || !transportOID(oid) {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.parents) >= objectMemoMaxParentEntries {
		clear(m.parents)
	}
	m.parents[oid] = slices.Clone(parents)
}

// commitParentReader answers commit parents from the memo, and starts one
// batch reader only for the first commit the memo does not hold.
type commitParentReader struct {
	ctx    context.Context
	git    *LocalGitx
	memo   *objectMemo
	reader *ObjectReader
}

func (c *LocalGitx) newCommitParentReader(ctx context.Context) *commitParentReader {
	return &commitParentReader{ctx: ctx, git: c, memo: c.objectMemo()}
}

// CommitParents reads one commit's ordered parents.
func (r *commitParentReader) CommitParents(oid string) ([]string, error) {
	if parents, ok := r.memo.commitParents(oid); ok {
		return parents, nil
	}
	if r.git.IsObjectReaderShared() {
		var parents []string
		if err := r.git.UseObjectReader(r.ctx, func(reader *ObjectReader) error {
			var err error
			parents, err = reader.CommitParents(oid)
			return err
		}); err != nil {
			return nil, err
		}
		r.memo.rememberCommitParents(oid, parents)
		return parents, nil
	}
	if r.reader == nil {
		reader, err := OpenObjectReader(r.ctx, r.git)
		if err != nil {
			return nil, err
		}
		r.reader = reader
	}
	parents, err := r.reader.CommitParents(oid)
	if err != nil {
		return nil, err
	}
	r.memo.rememberCommitParents(oid, parents)
	return parents, nil
}

// Close ends the batch reader, if one was started.
func (r *commitParentReader) Close() error {
	if r.reader == nil {
		return nil
	}
	return r.reader.Close()
}
