// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A signed transport message is two blobs (the document and its signature),
// the tree holding them, the root tree that holds that tree and whatever the
// message carries, and the commit over it: five objects. Written one git
// process per object they cost five process starts per message, and the first
// node writes several messages for every task of a run. WriteTransportMessage
// computes all five objects here and hands them to the store's object writer
// (transport_object_write.go), which writes them as loose objects from this
// process or, when it cannot, with one `git unpack-objects --strict`. Either
// way an entry or parent that is not in the store refuses the message, as
// mktree and commit-tree did.
//
// Of a git process the message kind is on the command line, as
// `-c dispat.message=dispat transport <kind>`, so a process listing (and the
// integration suite's Git fault stand-in) can tell which message a write is
// for, as it could from commit-tree's message argument.
const (
	// transportObjectHeaderFormat begins every object: its kind and its size.
	transportObjectHeaderFormat  = "%s %d\x00"
	transportMessageConfigFormat = "dispat.message=" + transportMessagePrefix + "%s"
	transportPackSignature       = "PACK"
	transportPackVersion         = 2
	transportPackObjectCommit    = 1
	transportPackObjectTree      = 2
	transportPackObjectBlob      = 3
	transportPackSizeFirstBits   = 4
	transportPackSizeMoreBits    = 7
	transportPackContinueBit     = 0x80
	transportPackFirstSizeMask   = 0x0f
	transportPackMoreSizeMask    = 0x7f
	transportObjectFormatSHA1    = "sha1"
	transportObjectFormatSHA256  = "sha256"
	transportTreeKind            = "tree"
	transportBlobKind            = "blob"
	transportCommitKind          = "commit"
	transportTreeModePaddingText = "0"
)

// TransportMessage is one signed message to write: its kind, its document and
// signature, the entries it carries beside its own folder, and the commit's
// direct parents.
type TransportMessage struct {
	Kind      string
	Folder    string
	Document  []byte
	Signature string
	Parents   []string
	Carried   []TreeEntry
}

// transportObject is one object of a message.
type transportObject struct {
	kind    string
	oid     string
	content []byte
}

// objectFormats remembers each repository's object format; it never changes
// for a repository, and asking git costs a process.
var objectFormats sync.Map

// resolveObjectFormat answers the repository's object hash, sha1 or sha256.
func (c *LocalGitx) resolveObjectFormat(ctx context.Context) (string, error) {
	if format, ok := objectFormats.Load(c.Dir); ok {
		return format.(string), nil
	}
	out, err := c.run(ctx, "rev-parse", "--show-object-format")
	if err != nil {
		return "", fmt.Errorf("gitx: reading the object format of %s: %w", c.Dir, err)
	}
	format := strings.TrimSpace(out)
	if format != transportObjectFormatSHA1 && format != transportObjectFormatSHA256 {
		return "", fmt.Errorf("gitx: the object format %q of %s is not supported", format, c.Dir)
	}
	objectFormats.Store(c.Dir, format)
	return format, nil
}

func newTransportObject(format, kind string, content []byte) transportObject {
	return transportObject{kind: kind, oid: formatObjectID(format, kind, content), content: content}
}

func newObjectHash(format string) hash.Hash {
	if format == transportObjectFormatSHA256 {
		return sha256.New()
	}
	return sha1.New()
}

// formatObjectID is git's id of an object: the hash of its header and content.
func formatObjectID(format, kind string, content []byte) string {
	digest := newObjectHash(format)
	fmt.Fprintf(digest, transportObjectHeaderFormat, kind, len(content))
	digest.Write(content)
	return hex.EncodeToString(digest.Sum(nil))
}

// canonicalizeTreeMode is a mode without leading zeros, as a tree object
// states it.
func canonicalizeTreeMode(mode string) string {
	return strings.TrimLeft(mode, transportTreeModePaddingText)
}

// transportSHA256IDCharactersCount is the length of a SHA-256 object id, which
// states each byte of the hash in two digits.
const transportSHA256IDCharactersCount = 2 * sha256.Size

// IsEmptyTree reports whether a tree id names the tree without entries. Its id
// differs with the repository's hash, which the length of an id tells.
func IsEmptyTree(oid string) bool {
	format := transportObjectFormatSHA1
	if len(oid) == transportSHA256IDCharactersCount {
		format = transportObjectFormatSHA256
	}
	return oid == formatObjectID(format, transportTreeKind, nil)
}

// formatTreeContent is the content of a tree object with these entries, in
// git's order: by name, a sub-tree compared as if its name ended in a slash.
// The mode is written without leading zeros, as git writes it.
func formatTreeContent(entries []TreeEntry) ([]byte, error) {
	sorted := slices.Clone(entries)
	key := func(entry TreeEntry) string {
		if canonicalizeTreeMode(entry.Mode) == transportTreeDirectoryMode {
			return entry.Name + "/"
		}
		return entry.Name
	}
	slices.SortFunc(sorted, func(left, right TreeEntry) int { return strings.Compare(key(left), key(right)) })
	var content bytes.Buffer
	seen := make(map[string]bool, len(sorted))
	for _, entry := range sorted {
		if entry.Name == "" || strings.ContainsAny(entry.Name, "/\x00") {
			return nil, fmt.Errorf("gitx: tree entry %q names more than one level", entry.Name)
		}
		// A file and a folder of one name need not be neighbours in the order.
		if seen[entry.Name] {
			return nil, fmt.Errorf("gitx: tree entry %q appears twice", entry.Name)
		}
		seen[entry.Name] = true
		raw, err := hex.DecodeString(entry.OID)
		if err != nil || !transportOID(entry.OID) {
			return nil, fmt.Errorf("gitx: tree entry %q has no valid object id", entry.Name)
		}
		mode := canonicalizeTreeMode(entry.Mode)
		if _, err := strconv.ParseUint(mode, 8, 32); err != nil {
			return nil, fmt.Errorf("gitx: tree entry %q has mode %q", entry.Name, entry.Mode)
		}
		content.WriteString(mode + " " + entry.Name + "\x00")
		content.Write(raw)
	}
	return content.Bytes(), nil
}

// formatTransportCommitContent is the commit commit-tree would write for this
// tree, parents and kind under the fixed transport identity at this second.
func formatTransportCommitContent(tree string, parents []string, kind string, now time.Time) []byte {
	stamp := strconv.FormatInt(now.Unix(), 10) + " +0000"
	identity := TransportIdentityName + " <" + TransportIdentityEmail + "> " + stamp + "\n"
	var content bytes.Buffer
	content.WriteString("tree " + tree + "\n")
	for _, parent := range parents {
		content.WriteString("parent " + parent + "\n")
	}
	content.WriteString("author " + identity + "committer " + identity + "\n" + transportMessagePrefix + kind + "\n")
	return content.Bytes()
}

// formatTransportPack is a version 2 pack of whole objects, its trailer the
// repository's object hash over everything before it.
func formatTransportPack(format string, objects []transportObject) ([]byte, error) {
	var pack bytes.Buffer
	pack.WriteString(transportPackSignature)
	_ = binary.Write(&pack, binary.BigEndian, uint32(transportPackVersion))
	_ = binary.Write(&pack, binary.BigEndian, uint32(len(objects)))
	for _, object := range objects {
		kind := transportPackObjectBlob
		switch object.kind {
		case transportTreeKind:
			kind = transportPackObjectTree
		case transportCommitKind:
			kind = transportPackObjectCommit
		}
		size := uint64(len(object.content))
		header := byte(kind<<transportPackSizeFirstBits) | byte(size&transportPackFirstSizeMask)
		size >>= transportPackSizeFirstBits
		for size > 0 {
			pack.WriteByte(header | transportPackContinueBit)
			header = byte(size & transportPackMoreSizeMask)
			size >>= transportPackSizeMoreBits
		}
		pack.WriteByte(header)
		compressor, err := zlib.NewWriterLevel(&pack, zlib.BestSpeed)
		if err != nil {
			return nil, err
		}
		if _, err := compressor.Write(object.content); err != nil {
			return nil, err
		}
		if err := compressor.Close(); err != nil {
			return nil, err
		}
	}
	trailer := newObjectHash(format)
	trailer.Write(pack.Bytes())
	pack.Write(trailer.Sum(nil))
	return pack.Bytes(), nil
}

// WriteTransportMessage writes one signed message's objects into the store and
// answers the commit's id.
func (c *LocalGitx) WriteTransportMessage(ctx context.Context, message TransportMessage) (string, error) {
	// The writer first: describing the store for it answers the format too.
	writer := c.objectWriter(ctx)
	format, err := c.resolveObjectFormat(ctx)
	if err != nil {
		return "", err
	}
	for _, parent := range message.Parents {
		if !transportOID(parent) {
			return "", fmt.Errorf("gitx: invalid transport parent object id")
		}
	}
	if len(slices.Compact(slices.Sorted(slices.Values(message.Parents)))) != len(message.Parents) {
		// commit-tree silently omits a duplicate parent; the protocol requires
		// the exact parent set, so a duplicate is refused.
		return "", fmt.Errorf("gitx: duplicate transport parent")
	}
	document := newTransportObject(format, transportBlobKind, message.Document)
	signature := newTransportObject(format, transportBlobKind, []byte(message.Signature))
	innerEntries := []TreeEntry{
		{Mode: TreeModeFile, Type: transportBlobKind, OID: document.oid, Name: message.Kind + ".json"},
		{Mode: TreeModeFile, Type: transportBlobKind, OID: signature.oid, Name: message.Kind + ".sig"},
	}
	innerContent, err := formatTreeContent(innerEntries)
	if err != nil {
		return "", err
	}
	inner := newTransportObject(format, transportTreeKind, innerContent)
	rootEntries := append([]TreeEntry{
		{Mode: TreeModeDir, Type: transportTreeKind, OID: inner.oid, Name: message.Folder},
	}, message.Carried...)
	rootContent, err := formatTreeContent(rootEntries)
	if err != nil {
		return "", err
	}
	root := newTransportObject(format, transportTreeKind, rootContent)
	commit := newTransportObject(format, transportCommitKind,
		formatTransportCommitContent(root.oid, message.Parents, message.Kind, time.Now().UTC()))
	objects := []transportObject{document, signature, inner, root, commit}
	if err := writer.writeObjects(ctx, transportObjectWrite{
		kind: message.Kind, format: format, objects: objects,
		entries: append(innerEntries, rootEntries...), parents: message.Parents,
	}); err != nil {
		return "", c.classifyMessageWrite(ctx, err, commit.oid)
	}
	// The objects are kept for a copy into a local remote, where this
	// process wrote them as loose files.
	if fallback, isFallback := writer.(fallbackObjectWriter); isFallback {
		if loose, isLoose := fallback.preferred.(*looseObjectWriter); isLoose {
			c.recentObjects.remember(loose.formatObjectPath, objects...)
		}
	}
	return commit.oid, nil
}
