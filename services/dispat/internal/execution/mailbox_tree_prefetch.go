// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"strings"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// prefetchMessageTrees reads the message trees of many commits through one
// batch reader and remembers them, so that the readTree calls that follow
// (one per task ref when a node joins a run) find them cached instead of
// starting an ls-tree each. It reads exactly what readTree reads: the entries
// under the commit's message folder, at any depth. A commit whose tree it
// cannot read, or that is not a complete message, is left to readTree, so a
// failure here changes nothing but the cost.
func (m *GitMailbox) prefetchMessageTrees(ctx context.Context, oids []string) {
	var pending []string
	var generation uint64
	for _, oid := range oids {
		if !isMailboxImmutableOID(oid) {
			continue
		}
		_, found := m.cachedTree(ctx, oid, &generation)
		if !found {
			pending = append(pending, oid)
		}
	}
	if len(pending) <= mailboxSingleBranchCount {
		return
	}
	// A failed read ends the walk and leaves the rest to readTree; what was
	// remembered before it stays, as every tree read is of an exact commit.
	_ = m.plumbing.UseObjectReader(ctx, func(reader *gitx.ObjectReader) error {
		for _, oid := range pending {
			tree, ok := readMessageTreeThrough(reader, oid)
			if !ok {
				return nil
			}
			m.rememberTree(oid, tree, generation)
		}
		return nil
	})
}

// cachedTree looks one tree up and keeps the cache generation it saw.
func (m *GitMailbox) cachedTree(ctx context.Context, oid string, generation *uint64) (transportTree, bool) {
	tree, seen, found, err := m.trees.find(ctx, oid)
	*generation = seen
	return tree, err == nil && found
}

// readMessageTreeThrough is readTree over a batch reader. It reports false
// for anything it would not cache.
func readMessageTreeThrough(reader *gitx.ObjectReader, oid string) (transportTree, bool) {
	root, err := reader.ReadCommitTree(oid)
	if err != nil {
		return transportTree{}, false
	}
	entries, err := reader.ReadTreeEntries(root)
	if err != nil {
		return transportTree{}, false
	}
	folder := ""
	for _, entry := range entries {
		if entry.Name == messageDir && entry.Type == "tree" {
			folder = entry.OID
		}
	}
	if folder == "" {
		return transportTree{}, false
	}
	carried := transportTree{isProtocol: true}
	signatures := map[MessageKind]string{}
	documents := 0
	queue := []struct{ oid, prefix string }{{folder, ""}}
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		level, err := reader.ReadTreeEntries(next.oid)
		if err != nil {
			return transportTree{}, false
		}
		for _, entry := range level {
			name := next.prefix + entry.Name
			if entry.Type == "tree" {
				queue = append(queue, struct{ oid, prefix string }{entry.OID, name + "/"})
				continue
			}
			if found, isDocument := strings.CutSuffix(name, ".json"); isDocument {
				carried.kind, carried.document, documents = MessageKind(found), entry.OID, documents+1
				continue
			}
			if found, isSignature := strings.CutSuffix(name, ".sig"); isSignature {
				signatures[MessageKind(found)] = entry.OID
			}
		}
	}
	if documents != 1 || signatures[carried.kind] == "" {
		return transportTree{}, false
	}
	carried.signature = signatures[carried.kind]
	return carried, true
}
