// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

// Reading the refs of a repository on this machine from its files, without a
// git process.
//
// Git's default ref backend keeps a ref in one of two places: a loose file
// named after the ref, which git replaces by renaming a complete file over it,
// and the packed-refs file, which git replaces whole the same way. A read here
// is git's own read of that backend, in git's order: the loose files of every
// ref it answers first, then the packed file, opened after the last of them,
// for the refs with no loose file. A ref that `git pack-refs` moves into the
// packed file meanwhile is found in one or the other, and no answer is taken
// from a file half written. Each ref is read as it was at some moment during
// the call; refs that other processes move during the call may be read at
// different moments, as git's own readers read them.
//
// The parsed packed file is kept while the file keeps its identity, size and
// time, and only when it was older than its parse by more than a clock tick
// of any file system, git's rule for racy timestamps.
//
// A name is only ever a full ref name looked up as a path, never a revision:
// nothing here can find `refs/tags/refs/heads/x` for `refs/heads/x`, an
// abbreviated object id, or `x^{}`. Whatever is not plain (a symbolic ref, a
// ref git would call broken, a repository with another ref backend or a shared
// common directory) is not answered: the caller asks git instead.

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

const (
	refFilesRootPrefix          = "refs/"
	refFilesHeadsFolderName     = "refs/heads"
	refFilesPackedFileName      = "packed-refs"
	refFilesReftableFolderName  = "reftable"
	refFilesCommonDirFileName   = "commondir"
	refFilesSymbolicPrefix      = "ref:"
	refFilesPackedCommentPrefix = "#"
	refFilesPackedPeeledPrefix  = "^"
	refFilesPackedSeparator     = " "
	refFilesNameSeparator       = "/"
	refFilesLockSuffix          = ".lock"
	// refFilesLooseMaximumBytes bounds one loose ref file: an object id, a
	// newline and room for what git tolerates after it.
	refFilesLooseMaximumBytes = 256
	// refFilesPackedMaximumBytes bounds the packed-refs file read here; a
	// larger one is read by git.
	refFilesPackedMaximumBytes = 32 << 20
	// refFilesRacyTimestampMargin is how much older than its parse the
	// packed-refs file must be for the parse to be kept: wider than the two
	// second times of FAT and the one second times of HFS+ and some network
	// file systems.
	refFilesRacyTimestampMargin = 2 * time.Second

	refFilesBackendReasonText    = "the repository does not keep its refs in loose and packed files"
	refFilesNameReasonFormat     = "the ref name %q is not one this reader looks up as a path"
	refFilesSymbolicReasonFormat = "the ref %s is symbolic"
	refFilesBrokenReasonFormat   = "the ref %s is not a plain object id"
	refFilesPackedReasonText     = "the packed-refs file is not one this reader parses"
	refFilesReadErrorFormat      = "%w: %s"
	refFilesSizeErrorFormat      = "the file %s exceeds %d bytes"
)

// errRefFilesLeftToGit is a read this file does not answer: git reads the
// refs instead, and its answer is the answer.
var errRefFilesLeftToGit = errors.New("gitx: the refs are left to git")

// refFileReader reads the refs of one repository from its files. It keeps the
// last parsed packed-refs file, which it parses again whenever the file was
// replaced. The localRepositoryRemote or checkout handle it belongs to owns
// it; it is safe for concurrent use.
type refFileReader struct {
	// commonDir is the git directory that holds the repository's shared
	// refs: a bare repository itself, or the common directory of a checkout.
	commonDir string
	// objectIDLength is the length of the repository's object ids; zero
	// accepts the length of either format git has.
	objectIDLength int

	mu     sync.Mutex
	packed packedRefsSnapshot
}

// packedRefsSnapshot is one parsed state of the packed-refs file.
type packedRefsSnapshot struct {
	info fs.FileInfo
	refs map[string]string
	// parsedAt is when the file was opened for this parse.
	parsedAt time.Time
}

// isValidFor reports whether the snapshot still answers for the file whose
// state info is. The file's identity, size and time must be unchanged, and,
// by git's rule for racy timestamps, the file must have been older than the
// parse by a margin wider than any file system's clock tick: a file changed
// within one tick of its parse can be replaced by another of the same
// identity, size and time, so such a snapshot is parsed again at every read.
func (s packedRefsSnapshot) isValidFor(info fs.FileInfo) bool {
	if s.info == nil || !os.SameFile(s.info, info) || s.info.Size() != info.Size() || !s.info.ModTime().Equal(info.ModTime()) {
		return false
	}
	return s.info.ModTime().Before(s.parsedAt.Add(-refFilesRacyTimestampMargin))
}

// forgetPackedRefs drops the parsed packed-refs file, so the next read parses
// it again: a definitive answer built on a ref value is read without the
// cache before it is given.
func (r *refFileReader) forgetPackedRefs() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.packed = packedRefsSnapshot{}
}

func newRefFileReader(commonDir string) *refFileReader {
	return &refFileReader{commonDir: commonDir}
}

// newFormatRefFileReader is a reader that takes for broken a ref whose id has
// another length than the repository's object format gives.
func newFormatRefFileReader(commonDir, objectFormat string) *refFileReader {
	length := len(formatObjectID(transportObjectFormatSHA1, transportBlobKind, nil))
	if objectFormat == transportObjectFormatSHA256 {
		length = len(formatObjectID(transportObjectFormatSHA256, transportBlobKind, nil))
	}
	return &refFileReader{commonDir: commonDir, objectIDLength: length}
}

// isObjectID reports whether oid is an object id of this repository.
func (r *refFileReader) isObjectID(oid string) bool {
	return transportOID(oid) && (r.objectIDLength == 0 || len(oid) == r.objectIDLength)
}

// readRefs answers the object of each named ref that exists, by full name.
// isCaseFolding says the file system matches names regardless of case (git's
// core.ignorecase), so a loose file counts only when its folder lists it by
// exactly that name.
func (r *refFileReader) readRefs(names []string, isCaseFolding bool) (map[string]string, error) {
	if err := r.requireFilesBackend(); err != nil {
		return nil, err
	}
	for _, name := range names {
		if err := requirePlainRefName(name); err != nil {
			return nil, err
		}
	}
	return r.readLooseThenPacked(refFilesRead{names: names, isCaseFolding: isCaseFolding, isWanted: isEveryRefWanted})
}

// listRefs answers every ref below prefix that isWanted selects, with its
// object, the way for-each-ref lists them: names git would refuse are skipped,
// and a loose ref hides its packed value. Only the wanted refs are read, so a
// listing costs one directory read per folder and one file read per answer.
func (r *refFileReader) listRefs(prefix string, isWanted func(name string) bool) (map[string]string, error) {
	if err := r.requireFilesBackend(); err != nil {
		return nil, err
	}
	names := make(map[string]bool)
	if err := r.collectLooseNames(prefix, names); err != nil {
		return nil, err
	}
	return r.readLooseThenPacked(refFilesRead{names: slices.Sorted(maps.Keys(names)), prefix: prefix, isListing: true,
		isWanted: isWanted})
}

func isEveryRefWanted(string) bool { return true }

// refFilesRead is one read of loose refs followed by the packed ones: the
// names whose loose files are read, and for a listing the prefix of the
// packed refs it adds.
type refFilesRead struct {
	names         []string
	prefix        string
	isListing     bool
	isCaseFolding bool
	// isWanted selects the names read. It is asked before a name's loose
	// file is read.
	isWanted func(name string) bool
}

// readLooseThenPacked reads in git's order for the files backend: every
// loose file first, then the packed-refs file, opened after the last loose
// read. A ref that `git pack-refs --prune` moves from its loose file into
// packed-refs meanwhile is then either still read loose, or read from the
// packed file written before the loose one was removed; read the other way
// round, it would be missed in both.
func (r *refFileReader) readLooseThenPacked(read refFilesRead) (map[string]string, error) {
	found := make(map[string]string, len(read.names))
	isAsked := make(map[string]bool, len(read.names))
	for _, name := range read.names {
		if !read.isWanted(name) {
			continue
		}
		isAsked[name] = true
		oid, isLoose, err := r.readLooseRef(name, read.isCaseFolding)
		if err != nil {
			return nil, err
		}
		if isLoose {
			found[name] = oid
		}
	}
	if !read.isListing && len(found) == len(isAsked) {
		return found, nil
	}
	packed, err := r.readPackedRefs()
	if err != nil {
		return nil, err
	}
	for name := range isAsked {
		if oid, isPacked := packed[name]; isPacked && found[name] == "" {
			found[name] = oid
		}
	}
	if !read.isListing {
		return found, nil
	}
	for name, oid := range packed {
		if isAsked[name] || !strings.HasPrefix(name, read.prefix) || validRefName(name) != nil || !read.isWanted(name) {
			continue
		}
		found[name] = oid
	}
	return found, nil
}

// requireFilesBackend declines a repository whose refs are not loose and
// packed files: one with the reftable backend, whose refs/heads is a file,
// and a repository sharing another one's refs through a common directory.
func (r *refFileReader) requireFilesBackend() error {
	heads, err := os.Lstat(filepath.Join(r.commonDir, filepath.FromSlash(refFilesHeadsFolderName)))
	if err != nil || !heads.IsDir() {
		return fmt.Errorf(refFilesReadErrorFormat, errRefFilesLeftToGit, refFilesBackendReasonText)
	}
	for _, marker := range []string{refFilesReftableFolderName, refFilesCommonDirFileName} {
		if _, err := os.Lstat(filepath.Join(r.commonDir, marker)); err == nil {
			return fmt.Errorf(refFilesReadErrorFormat, errRefFilesLeftToGit, refFilesBackendReasonText)
		}
	}
	return nil
}

// requirePlainRefName accepts a full ref name below refs/ that git accepts
// and that every file system spells one way: ASCII only, so no name is found
// by another normalization of its characters.
func requirePlainRefName(name string) error {
	isPlain := strings.HasPrefix(name, refFilesRootPrefix) && validRefName(name) == nil &&
		!strings.HasSuffix(name, refFilesNameSeparator) && isASCIIText(name)
	if !isPlain {
		return fmt.Errorf(refFilesReadErrorFormat, errRefFilesLeftToGit, fmt.Sprintf(refFilesNameReasonFormat, name))
	}
	return nil
}

func isASCIIText(text string) bool {
	for index := 0; index < len(text); index++ {
		if text[index] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// readLooseRef reads the loose file of a ref: its object, or isLoose false
// when there is no such file, which is when git reads the packed value.
func (r *refFileReader) readLooseRef(name string, isCaseFolding bool) (string, bool, error) {
	file := filepath.Join(r.commonDir, filepath.FromSlash(name))
	info, err := os.Lstat(file)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || isNotDirectoryError(err) {
			return "", false, nil
		}
		return "", false, err
	}
	if info.IsDir() {
		return "", false, nil
	}
	if !info.Mode().IsRegular() {
		return "", false, fmt.Errorf(refFilesReadErrorFormat, errRefFilesLeftToGit, fmt.Sprintf(refFilesSymbolicReasonFormat, name))
	}
	if isCaseFolding {
		isExact, err := r.isExactlyNamed(name)
		if err != nil || !isExact {
			return "", false, err
		}
	}
	content, err := readBoundedFile(file, refFilesLooseMaximumBytes)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf(refFilesReadErrorFormat, errRefFilesLeftToGit, err.Error())
	}
	return r.parseLooseRef(name, content)
}

// isNotDirectoryError is the error of a path whose parent is a file, which
// git reads as an absent loose ref.
func isNotDirectoryError(err error) bool {
	return errors.Is(err, syscall.ENOTDIR)
}

// isExactlyNamed reports whether every component of a ref's path is listed by
// its folder under exactly that name.
func (r *refFileReader) isExactlyNamed(name string) (bool, error) {
	folder := r.commonDir
	for component := range strings.SplitSeq(name, refFilesNameSeparator) {
		entries, err := os.ReadDir(folder)
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !slices.ContainsFunc(entries, func(entry fs.DirEntry) bool { return entry.Name() == component }) {
			return false, nil
		}
		folder = filepath.Join(folder, component)
	}
	return true, nil
}

func readBoundedFile(file string, maxBytes int64) ([]byte, error) {
	opened, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer func() { _ = opened.Close() }()
	content, err := io.ReadAll(io.LimitReader(opened, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(content)) > maxBytes {
		return nil, fmt.Errorf(refFilesSizeErrorFormat, file, maxBytes)
	}
	return content, nil
}

// parseLooseRef reads a loose ref file as git does: an object id, then the
// end of the file or white space. A symbolic ref, and anything git would call
// broken, is left to git.
func (r *refFileReader) parseLooseRef(name string, content []byte) (string, bool, error) {
	text := string(content)
	if strings.HasPrefix(text, refFilesSymbolicPrefix) {
		return "", false, fmt.Errorf(refFilesReadErrorFormat, errRefFilesLeftToGit, fmt.Sprintf(refFilesSymbolicReasonFormat, name))
	}
	fields := strings.Fields(text)
	if len(fields) == 0 || !r.isObjectID(fields[0]) || !strings.HasPrefix(text, fields[0]) {
		return "", false, fmt.Errorf(refFilesReadErrorFormat, errRefFilesLeftToGit, fmt.Sprintf(refFilesBrokenReasonFormat, name))
	}
	return fields[0], true, nil
}

// readPackedRefs answers the packed refs, parsed again only when the file was
// replaced since it was last parsed. Git replaces it whole, by renaming a new
// file over it, so the open file is one complete state of it.
func (r *refFileReader) readPackedRefs() (map[string]string, error) {
	opened, err := os.Open(filepath.Join(r.commonDir, refFilesPackedFileName))
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = opened.Close() }()
	info, err := opened.Stat()
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.packed.isValidFor(info) {
		return r.packed.refs, nil
	}
	parsedAt := time.Now()
	if info.Size() > refFilesPackedMaximumBytes {
		return nil, fmt.Errorf(refFilesReadErrorFormat, errRefFilesLeftToGit, refFilesPackedReasonText)
	}
	refs, err := r.parsePackedRefs(opened)
	if err != nil {
		return nil, err
	}
	r.packed = packedRefsSnapshot{info: info, refs: refs, parsedAt: parsedAt}
	return refs, nil
}

// parsePackedRefs reads the packed-refs format: an optional header naming
// its traits, a line of an object id and a ref name per ref, and a peeled line
// after a tag, which a ref's own object does not need.
func (r *refFileReader) parsePackedRefs(content io.Reader) (map[string]string, error) {
	refs := make(map[string]string)
	scanner := bufio.NewScanner(content)
	scanner.Buffer(nil, MaxTreeEntryBytes)
	isFirst := true
	for scanner.Scan() {
		line := scanner.Text()
		isHeader := isFirst && strings.HasPrefix(line, refFilesPackedCommentPrefix)
		isFirst = false
		if isHeader || strings.HasPrefix(line, refFilesPackedPeeledPrefix) {
			continue
		}
		oid, name, isEntry := strings.Cut(line, refFilesPackedSeparator)
		if !isEntry || !r.isObjectID(oid) || name == "" {
			return nil, fmt.Errorf(refFilesReadErrorFormat, errRefFilesLeftToGit, refFilesPackedReasonText)
		}
		refs[name] = oid
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf(refFilesReadErrorFormat, errRefFilesLeftToGit, err.Error())
	}
	return refs, nil
}

// collectLooseNames adds the name of every loose ref below prefix. A folder
// or file that is gone by the time it is read was removed concurrently and
// is skipped, as git skips it; a link is left to git.
func (r *refFileReader) collectLooseNames(prefix string, names map[string]bool) error {
	folder := strings.TrimSuffix(prefix, refFilesNameSeparator)
	entries, err := os.ReadDir(filepath.Join(r.commonDir, filepath.FromSlash(folder)))
	if errors.Is(err, fs.ErrNotExist) || err != nil && isNotDirectoryError(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := path.Join(folder, entry.Name())
		switch {
		case entry.Type()&fs.ModeSymlink != 0:
			return fmt.Errorf(refFilesReadErrorFormat, errRefFilesLeftToGit, fmt.Sprintf(refFilesSymbolicReasonFormat, name))
		case entry.IsDir():
			if err := r.collectLooseNames(name+refFilesNameSeparator, names); err != nil {
				return err
			}
		case !strings.HasSuffix(name, refFilesLockSuffix) && validRefName(name) == nil:
			names[name] = true
		}
	}
	return nil
}

// sortedRefNames is the names of a ref map in byte order, the order
// for-each-ref lists them in.
func sortedRefNames(refs map[string]string) []string {
	return slices.Sorted(maps.Keys(refs))
}
