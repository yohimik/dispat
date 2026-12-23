// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

// A stamp of the branches of a repository this machine reads in place, taken
// from the file system alone, so that a node waiting for a run can look for a
// change far more often than it can afford to list the branches.
//
// Every way git moves a branch replaces a file: a loose ref is written beside
// its name and renamed over it, which changes the folder's entries or its
// modification time and puts a new file under the name; packed-refs and
// reftable's tables.list are replaced the same way. A stamp therefore differs
// whenever a branch was created, moved or deleted. Where the platform names no
// file identity, a move within one tick of the file system's clock can go
// unseen. The stamp only ever shortens a wait: the caller still lists the
// branches on its own rhythm, which is what bounds a change the stamp missed.

import (
	"context"
	"encoding/binary"
	"fmt"
	"hash"
	"hash/fnv"
	"io/fs"
	"os"
	"path/filepath"
)

const (
	refChangeStampHeadsFolder     = "refs/heads"
	refChangeStampPackedRefsFile  = "packed-refs"
	refChangeStampReftableListing = "reftable/tables.list"
	// refChangeStampMaximumEntries bounds the entries one stamp reads, each
	// one stat. A mailbox holding more is listed on the caller's rhythm
	// alone, so a stamp never costs more than about a millisecond.
	refChangeStampMaximumEntries = 1024
	refChangeStampAbsentMarker   = byte(0)
	refChangeStampPresentMarker  = byte(1)
	refChangeStampEntrySeparator = byte(0)
	// refChangeStampNoFileMode is a file mode with none of the bits asked
	// about set.
	refChangeStampNoFileMode = fs.FileMode(0)
	// refChangeStampNoIdentity is the identity of a file on a platform that
	// names none.
	refChangeStampNoIdentity = uint64(0)
	// A file's stamp is a marker byte, then its size, its modification time
	// in nanoseconds and its identity, eight bytes each.
	refChangeStampMarkerBytes    = 1
	refChangeStampNumberBytes    = 8
	refChangeStampNumberCount    = 3
	refChangeStampFileBytes      = refChangeStampMarkerBytes + refChangeStampNumberCount*refChangeStampNumberBytes
	refChangeStampTimeOffset     = refChangeStampMarkerBytes + refChangeStampNumberBytes
	refChangeStampIdentityOffset = refChangeStampTimeOffset + refChangeStampNumberBytes

	// Why a remote has no stamp. The entries reason counts what is below
	// refs/heads: the walk counts the folder itself as its first entry.
	refChangeStampTransportReasonText = "the mailbox is reached through the git transport"
	refChangeStampLinkReasonText      = "refs/heads is or holds a symbolic link, which the stamp does not follow"
	refChangeStampEntriesReasonFormat = "refs/heads holds %d entries or more; git pack-refs --all in the mailbox " +
		"moves its branches out of it"
)

// RefChangeStampReason is why a remote has no stamp. IsInPlace is whether
// the remote is read in place, so that the reason is one of its branch
// folder, which its operator can remove; a remote reached through the git
// transport has nothing on this machine to stamp.
type RefChangeStampReason struct {
	Text      string
	IsInPlace bool
}

var (
	// RefChangeStampTransportReason is why a remote reached through the git
	// transport has no stamp.
	RefChangeStampTransportReason = RefChangeStampReason{Text: refChangeStampTransportReasonText}
	refChangeStampLinkReason      = RefChangeStampReason{Text: refChangeStampLinkReasonText, IsInPlace: true}
	refChangeStampEntriesReason   = RefChangeStampReason{
		Text: fmt.Sprintf(refChangeStampEntriesReasonFormat, refChangeStampMaximumEntries), IsInPlace: true}
)

// RefChangeStamp tells one state of a repository's branches from another. Two
// equal stamps mean the branches are very likely unchanged; two different
// stamps mean something under them was written.
type RefChangeStamp uint64

// ResolveRemoteRefStamp answers the stamp of remote's branches when this
// handle reads remote in place, and otherwise false with why: the remote is
// reached through the Git transport (RefChangeStampTransportReason), or its
// branch folder holds a link or too many entries to stamp cheaply. It starts
// no process once the remote has been judged.
func (c *LocalGitx) ResolveRemoteRefStamp(ctx context.Context, remote string) (RefChangeStamp, RefChangeStampReason, bool) {
	local, isLocal := c.resolveRemote(ctx, remote).(*localRepositoryRemote)
	if !isLocal {
		return 0, RefChangeStampTransportReason, false
	}
	return stampRefStorage(local.repository.Dir)
}

// stampRefStorage digests the files git keeps a bare repository's branches
// in: packed-refs, reftable's table listing, and every folder and loose ref
// under refs/heads; or answers why it does not.
func stampRefStorage(gitDir string) (RefChangeStamp, RefChangeStampReason, bool) {
	digest := fnv.New64a()
	writeRefFileStamp(digest, filepath.Join(gitDir, refChangeStampPackedRefsFile))
	writeRefFileStamp(digest, filepath.Join(gitDir, filepath.FromSlash(refChangeStampReftableListing)))
	heads := filepath.Join(gitDir, filepath.FromSlash(refChangeStampHeadsFolder))
	// A walk does not follow a symbolic link, so the branches behind one
	// would never change the stamp: such a repository is not stamped.
	if info, err := os.Lstat(heads); err == nil && info.Mode()&fs.ModeSymlink != refChangeStampNoFileMode {
		return 0, refChangeStampLinkReason, false
	}
	entries := 0
	isLinked := false
	// The walk function answers no error: one the walk meets is written into
	// the digest instead, so the walk ends with none.
	_ = filepath.WalkDir(heads,
		func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				// A folder removed while it is walked is a change the next
				// stamp sees; this one records that it could not read it.
				_, _ = digest.Write([]byte{refChangeStampAbsentMarker})
				return nil
			}
			entries++
			if entries > refChangeStampMaximumEntries {
				return fs.SkipAll
			}
			if entry.Type()&fs.ModeSymlink != refChangeStampNoFileMode {
				isLinked = true
				return fs.SkipAll
			}
			_, _ = digest.Write([]byte(path))
			_, _ = digest.Write([]byte{refChangeStampEntrySeparator})
			info, err := entry.Info()
			if err != nil {
				_, _ = digest.Write([]byte{refChangeStampAbsentMarker})
				return nil
			}
			writeRefInfoStamp(digest, info)
			return nil
		})
	switch {
	case isLinked:
		return 0, refChangeStampLinkReason, false
	case entries > refChangeStampMaximumEntries:
		return 0, refChangeStampEntriesReason, false
	}
	return RefChangeStamp(digest.Sum64()), RefChangeStampReason{}, true
}

// writeRefFileStamp adds a file's presence, size, modification time and
// identity to the digest.
func writeRefFileStamp(digest hash.Hash64, path string) {
	info, err := os.Stat(path)
	if err != nil {
		_, _ = digest.Write([]byte{refChangeStampAbsentMarker})
		return
	}
	writeRefInfoStamp(digest, info)
}

// writeRefInfoStamp adds what tells one version of a file from the next: its
// size, its modification time and, where the platform has one, the identity
// of the file itself, which a rename over the name always changes even
// within one tick of a coarse file system clock.
func writeRefInfoStamp(digest hash.Hash64, info fs.FileInfo) {
	var fields [refChangeStampFileBytes]byte
	fields[0] = refChangeStampPresentMarker
	binary.LittleEndian.PutUint64(fields[refChangeStampMarkerBytes:refChangeStampTimeOffset], uint64(info.Size()))
	binary.LittleEndian.PutUint64(fields[refChangeStampTimeOffset:refChangeStampIdentityOffset],
		uint64(info.ModTime().UnixNano()))
	binary.LittleEndian.PutUint64(fields[refChangeStampIdentityOffset:], resolveFileIdentity(info))
	_, _ = digest.Write(fields[:])
}
