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
// and never a visit twice.

import (
	"context"
	"io"
)

const (
	// treeListingSharedMaximumBlobBytes bounds the blob contents one listing
	// reads past on the shared reader, over all its blobs.
	treeListingSharedMaximumBlobBytes = 1 << 20

	treeListingSharedMessage = "tree listed on the shared object reader"
)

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
				size, err := reader.ReadBlob(entry.OID, io.Discard, remaining)
				if err != nil {
					return err
				}
				remaining -= size
				entry.Size = size
			}
			return record(entry)
		})
	})
	if err != nil || listing.isLarge {
		return treeListing{}, false
	}
	c.Log.Trace().Str(treeListingLogField, tree).Msg(treeListingSharedMessage)
	return listing, true
}
