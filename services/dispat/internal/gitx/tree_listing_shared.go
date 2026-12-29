// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

// A tree listing read on the store's shared object reader. What
// `ls-tree -r -l` answers is each entry of the tree and its folders, with the
// size of each blob; the reader answers the same from the tree objects and
// from each blob's own header, whose contents it reads past. The contents are
// what bound it: a listing whose blobs weigh more than a few small files is
// left to `ls-tree`, which reads no contents at all.
//
// The listing is read whole before anything is visited, so a reader that
// fails part-way, or an object it leaves to git, costs a listing by `ls-tree`
// and never a visit twice. Each blob's header says its size before its
// contents are read: a blob over the bound is read past, so the reader stays
// at an object boundary and serves the next read, unless it is so large that
// starting a new reader costs less than reading past it.

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/yohimik/kit/pkg/logger"
)

const (
	// treeListingSharedMaximumBlobBytes bounds the blob contents one listing
	// reads past on the shared reader, over all its blobs.
	treeListingSharedMaximumBlobBytes = 1 << 20

	// treeListingSharedMaximumSkipBytes is the largest blob read past to keep
	// the reader once the listing is left to `ls-tree`; a larger one ends it.
	treeListingSharedMaximumSkipBytes = 8 << 20

	treeListingSharedMessage         = "tree listed on the shared object reader"
	treeListingSharedFallbackMessage = "tree left to ls-tree: the shared reader did not list it"
	treeListingSharedSizeLogField    = "maxBlobBytes"
	treeListingSharedReaderLogField  = "readerKept"
)

// errTreeListingOverBound is the answer that a listing's blobs weigh more
// than the bound; it leaves the reader at an object boundary.
var errTreeListingOverBound = errors.New("gitx: the tree's blobs weigh more than the shared listing reads")

// listTreeOnSharedReader answers the listing `ls-tree -r -l` gives of an exact
// tree, read on the store's shared reader, or false when it leaves the tree
// to `ls-tree`: the store keeps no shared reader, the caller has ended, an
// object is missing, too deep, of another type than its entry says, or the
// blobs weigh more than the bound.
func (c *LocalGitx) listTreeOnSharedReader(ctx context.Context, tree string) (treeListing, bool) {
	batch := c.objectBatch()
	if batch == nil || !transportOID(tree) || ctx.Err() != nil {
		return treeListing{}, false
	}
	var listing treeListing
	err := batch.use(ctx, c, func(reader *ObjectReader) error {
		listing = treeListing{}
		record := listing.record(func(TreeEntry) error { return nil })
		remaining := int64(treeListingSharedMaximumBlobBytes)
		return walkTreeEntries(reader, tree, "", objectBatchTreeMaximumDepth, func(entry TreeEntry) error {
			if entry.Type == transportBlobObjectTypeName {
				size, err := reader.readBlobPast(entry.OID, treeListingSharedMaximumSkipBytes)
				if err != nil {
					return err
				}
				remaining -= size
				if remaining < 0 {
					return errTreeListingOverBound
				}
				entry.Size = size
			}
			return record(entry)
		})
	})
	if err != nil && ctx.Err() == nil {
		if log := gitLogger(c.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(treeListingSharedFallbackMessage,
				logger.Err(err),
				logger.Str(treeListingLogField, tree),
				logger.Bool(treeListingSharedReaderLogField,
					isObjectBatchAnswer(err)),
				logger.Int64(treeListingSharedSizeLogField,
					treeListingSharedMaximumBlobBytes),
			)
		}
	}
	if err != nil || listing.isLarge {
		return treeListing{}, false
	}
	if log := gitLogger(c.Log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
		log.Trace(treeListingSharedMessage,
			logger.Str(treeListingLogField, tree),
		)
	}
	return listing, true
}

// readBlobPast reads one blob's contents past and answers its size, read from
// its header first. A blob over maxBytes is not read: the reader is broken
// then, as by any refusal.
func (r *ObjectReader) readBlobPast(oid string, maxBytes int64) (int64, error) {
	if r.isBroken {
		return 0, fmt.Errorf("gitx: the object reader stopped at an earlier object: %w", ErrTransportLimit)
	}
	size, err := r.request(oid, transportBlobObjectTypeName)
	if err != nil {
		return 0, err
	}
	if size > maxBytes {
		r.isBroken = true
		return 0, fmt.Errorf("gitx: the object %s is %d bytes, at most %d: %w", oid, size, maxBytes, ErrTransportLimit)
	}
	if _, err := io.CopyN(io.Discard, r.stdout, size); err != nil {
		r.isBroken = true
		return 0, fmt.Errorf("gitx: reading past the %d bytes of %s: %w", size, oid, err)
	}
	// Every answer ends with one newline; the next header follows it.
	if ending, err := r.stdout.ReadByte(); err != nil || ending != '\n' {
		r.isBroken = true
		return 0, fmt.Errorf("gitx: the object %s has no terminating newline", oid)
	}
	return size, nil
}
