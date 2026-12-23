// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"strings"
)

// Reading trees through one batch reader. A node that joins a run reads the
// message tree of every task ref, and `ls-tree` costs a process per tree; the
// batch reader answers all of them on one.
const (
	transportTreeReadMaximumBytes      = 16 << 20
	transportTreeModeSeparator         = ' '
	transportTreeNameTerminator        = 0
	transportTreeDirectoryMode         = "40000"
	transportTreeGitlinkMode           = "160000"
	transportTreeReadCommitError       = "gitx: commit %s has no tree line"
	transportTreeReadMalformedError    = "gitx: tree %s is malformed"
	transportTreeReadEntryLimitError   = "gitx: tree %s names an entry longer than %d bytes: %w"
	transportTreeReadObjectIDHexFactor = 2
	transportTreeRegularFileMode       = "100644"
	transportTreeExecutableFileMode    = "100755"
	transportTreeSymlinkMode           = "120000"
	// transportTreeListingHeaderMaximumBytes is more than the part of an
	// `ls-tree -r -l -z` record before its path can take: a six-digit mode,
	// a type, a SHA-256 id, a 20-digit size and four separators.
	transportTreeListingHeaderMaximumBytes = 128
	// TreeEntryPathMaximumBytes bounds the full path of an entry read from a
	// tree object below the bound the listing parser puts on a whole record
	// (MaxTreeEntryBytes), so a tree the batch reader accepts is never one
	// whose listing that parser would refuse.
	TreeEntryPathMaximumBytes = MaxTreeEntryBytes - transportTreeListingHeaderMaximumBytes
)

// isCanonicalTreeMode reports whether mode is one git writes. `ls-tree`
// prints any other mode in the canonical form it stands for, so a tree that
// holds one is left to `ls-tree` rather than read with another meaning.
func isCanonicalTreeMode(mode string) bool {
	switch mode {
	case transportTreeRegularFileMode, transportTreeExecutableFileMode, transportTreeSymlinkMode,
		transportTreeDirectoryMode, transportTreeGitlinkMode:
		return true
	}
	return false
}

// ReadCommitTree answers the tree a commit names.
func (r *ObjectReader) ReadCommitTree(oid string) (string, error) {
	var content bytes.Buffer
	if _, err := r.readObject(transportObjectRead{oid: oid, objectType: transportCommitObjectTypeName,
		to: &content, maxBytes: transportTreeReadMaximumBytes}); err != nil {
		return "", err
	}
	line, _, _ := bytes.Cut(content.Bytes(), []byte{'\n'})
	tree, found := strings.CutPrefix(string(line), transportCommitTreeHeaderPrefix)
	if !found || !transportOID(tree) {
		return "", fmt.Errorf(transportTreeReadCommitError, oid)
	}
	return tree, nil
}

// ReadTreeEntries answers one tree level: each entry's mode as git writes it
// in a listing (six digits), type, id and name, in the tree's order.
func (r *ObjectReader) ReadTreeEntries(oid string) ([]TreeEntry, error) {
	var content bytes.Buffer
	if _, err := r.readObject(transportObjectRead{oid: oid, objectType: transportTreeObjectTypeName,
		to: &content, maxBytes: transportTreeReadMaximumBytes}); err != nil {
		return nil, err
	}
	return parseTreeObject(oid, content.Bytes())
}

// parseTreeObject reads the entries of one tree object's content.
func parseTreeObject(oid string, data []byte) ([]TreeEntry, error) {
	idBytes := len(oid) / transportTreeReadObjectIDHexFactor
	var entries []TreeEntry
	for len(data) > 0 {
		space := bytes.IndexByte(data, transportTreeModeSeparator)
		if space <= 0 {
			return nil, fmt.Errorf(transportTreeReadMalformedError, oid)
		}
		mode := string(data[:space])
		if !isCanonicalTreeMode(mode) {
			return nil, fmt.Errorf(transportTreeReadMalformedError, oid)
		}
		data = data[space+1:]
		end := bytes.IndexByte(data, transportTreeNameTerminator)
		if end <= 0 || len(data) < end+1+idBytes {
			return nil, fmt.Errorf(transportTreeReadMalformedError, oid)
		}
		if end > TreeEntryPathMaximumBytes {
			return nil, fmt.Errorf(transportTreeReadEntryLimitError, oid, TreeEntryPathMaximumBytes, ErrTransportLimit)
		}
		name := string(data[:end])
		id := hex.EncodeToString(data[end+1 : end+1+idBytes])
		data = data[end+1+idBytes:]
		entry := TreeEntry{Mode: fmt.Sprintf("%06s", mode), Type: transportBlobObjectTypeName, OID: id, Name: name, Size: -1}
		switch mode {
		case transportTreeDirectoryMode:
			entry.Type = transportTreeObjectTypeName
		case transportTreeGitlinkMode:
			entry.Type = transportCommitObjectTypeName
		}
		entries = append(entries, entry)
	}
	return entries, nil
}
