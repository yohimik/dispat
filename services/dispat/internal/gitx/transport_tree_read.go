// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"strconv"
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
	transportTreeReadObjectIDHexFactor = 2
)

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
	idBytes := len(oid) / transportTreeReadObjectIDHexFactor
	data := content.Bytes()
	var entries []TreeEntry
	for len(data) > 0 {
		space := bytes.IndexByte(data, transportTreeModeSeparator)
		if space <= 0 {
			return nil, fmt.Errorf(transportTreeReadMalformedError, oid)
		}
		mode := string(data[:space])
		if _, err := strconv.ParseUint(mode, 8, 32); err != nil {
			return nil, fmt.Errorf(transportTreeReadMalformedError, oid)
		}
		data = data[space+1:]
		end := bytes.IndexByte(data, transportTreeNameTerminator)
		if end <= 0 || len(data) < end+1+idBytes {
			return nil, fmt.Errorf(transportTreeReadMalformedError, oid)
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
