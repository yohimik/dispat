// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"bufio"
	"compress/zlib"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yohimik/kit/pkg/logger"
)

const (
	// cacheCorruptObjectMaximumCount bounds the ids one failed fetch is read
	// for. git dies at the first object it cannot read and names it once or
	// twice; a mailbox reached by a URL can put any line in git's error, so
	// what it can make the node look at is bounded too. Over the bound
	// nothing is removed, and the fetch fails as git's did.
	cacheCorruptObjectMaximumCount = 8
	// cacheFetchAgainMaximumCount bounds the runs of one fetch after its
	// first: git names one damaged file per run, so a power loss that cut
	// several recent files costs one FetchRefs, not one per file.
	cacheFetchAgainMaximumCount = 8

	// cacheDeflateMaximumRatio is the most deflate expands: a stream of n
	// bytes inflates to no more than 1032 n. A file too small for the size
	// its header states is cut, and is judged without being read on.
	cacheDeflateMaximumRatio = 1032
	// looseFileSizeUnknown is the size of a loose file whose size the reader
	// did not ask for.
	looseFileSizeUnknown = 0

	// The first git whose fetch takes --refetch: it fetches as a new clone
	// would, with no negotiation, so an object below a commit the cache
	// holds comes again.
	cacheRefetchMajorVersion        = 2
	cacheRefetchMinimumMinorVersion = 36
	cacheRefetchFlag                = "--refetch"
	cacheGitVersionFormat           = "git version %d.%d"
	cacheGitVersionNumbersCount     = 2

	// The configuration a node's cache fetches with when git writes the
	// fetch and a repair is underway: git keeps every received pack, and
	// index-pack then reads each object of it the cache already holds, so a
	// damaged loose file of any kind the remote sends is named. A fetch with
	// no repair underway runs as any other, and git unpacks a small one.
	cacheFetchConfigurationKey   = "fetch.unpackLimit"
	cacheFetchConfigurationValue = "1"
	cacheConfigurationCountName  = "GIT_CONFIG_COUNT"
	cacheConfigurationKeyFormat  = "GIT_CONFIG_KEY_%d=%s"
	cacheConfigurationValueFmt   = "GIT_CONFIG_VALUE_%d=%s"
	cacheConfigurationCountFmt   = "GIT_CONFIG_COUNT=%d"

	cacheObjectSizeBase = 10
	cacheObjectSizeBits = 64

	cacheCorruptObjectRemovedText = "a loose object file in this node's cache did not hold its object; " +
		"it is removed and the fetch is run again"
	cacheCorruptObjectKeptText   = "git named a loose object in this node's cache as corrupt; the file is kept"
	cacheCorruptObjectsOverText  = "git named more loose objects than one fetch is repaired for; none is removed"
	cacheCorruptObjectWholeText  = "it holds the object of its name"
	cacheCorruptObjectNoFileText = "it is no regular file"
	cacheCorruptObjectFolderText = "its fan-out folder is no folder"
	cacheCorruptObjectMovedText  = "the file under the name changed while it was judged"
	cacheStoreOutsideText        = "the cache's object store is outside its folder"
	cacheLogCountField           = "count"
	cacheLogMaximumField         = "maximum"

	cacheFetchOperationFormat = "fetching %d refs"
	cacheObjectGivenUpText    = "an object this node's cache removed did not come back with a refetch and no ref the cache holds reaches it; " +
		"later fetches do not refetch for it, and a fetch whose tip needs it brings it or fails"
	cacheObjectStillNeededText = "an object this node's cache removed did not come back with a refetch and a ref the cache holds reaches it; " +
		"later fetches refetch until it is back"
	cacheLogRefsField = "refs"
	// The walk of every object the cache's refs reach, which fails at the
	// first one git cannot read.
	cacheHeldObjectsRevisionCommand = "rev-list"
	cacheHeldObjectsObjectsFlag     = "--objects"
	cacheHeldObjectsAllFlag         = "--all"
	cacheHeldObjectsQuietFlag       = "--quiet"

	cacheObjectAbsentErrorFormat = "gitx: the node's cache %s lacks the object %s: its loose file %s did not hold it " +
		"and was removed, and the fetch run again did not bring it back; remove the cache folder to rebuild it: %w"

	looseFileHeaderErrorText   = "its header is not a type and a size"
	looseFileTypeErrorFormat   = "its header states the type %q"
	looseFileTooSmallErrorText = "the file is too small for the size its header states"
	looseFileLengthErrorText   = "its content is not the size its header states"
)

// cacheCorruptObjectPatterns are git's words for a loose object file it could
// not read, each with the object's id in its groups, whole or as the two
// parts of its path under the store. Only the id is taken from them: the file
// is the store's own, and is read again before anything is done to it.
var cacheCorruptObjectPatterns = []*regexp.Regexp{
	regexp.MustCompile(`corrupt loose object '([0-9a-f]{40,64})'`),
	regexp.MustCompile(`garbage at end of loose object '([0-9a-f]{40,64})'`),
	regexp.MustCompile(`loose object ([0-9a-f]{40,64}) \(stored in [^)]*\) is corrupt`),
	regexp.MustCompile(`unable to (?:unpack|parse) ([0-9a-f]{40,64}) header`),
	regexp.MustCompile(`cannot read existing object(?: info)? ([0-9a-f]{40,64})`),
	regexp.MustCompile(`object file \S*objects/([0-9a-f]{2})/([0-9a-f]{38,62}) is empty`),
	regexp.MustCompile(`bad (?:tree |commit )?object ([0-9a-f]{40,64})`),
	regexp.MustCompile(`Object ([0-9a-f]{40,64}) not a (?:tree|commit|blob)`),
	regexp.MustCompile(`COLLISION FOUND WITH ([0-9a-f]{40,64})`),
	regexp.MustCompile(`hash mismatch ([0-9a-f]{40,64})`),
}

// cacheLooseObjectTypes are the types a loose object file can state.
var cacheLooseObjectTypes = []string{transportCommitObjectTypeName, transportTreeObjectTypeName,
	transportBlobObjectTypeName, transportTagObjectTypeName}

// findCorruptLooseObjects is every object id of the given length git's error
// names as a loose object file it could not read, once each and in the order
// named, and isOver when it names more than one fetch is repaired for.
func findCorruptLooseObjects(text string, idLength int) (oids []string, isOver bool) {
	seen := make(map[string]bool)
	for _, pattern := range cacheCorruptObjectPatterns {
		for _, match := range pattern.FindAllStringSubmatch(text, -1) {
			oid := strings.Join(match[1:], "")
			if len(oid) != idLength || !transportOID(oid) || seen[oid] {
				continue
			}
			if len(oids) == cacheCorruptObjectMaximumCount {
				return oids, true
			}
			seen[oid] = true
			oids = append(oids, oid)
		}
	}
	return oids, false
}

// cacheRemovedObject is a loose file the cache removed, its object, and the
// transport refs of the fetch that removed it, which needed the object.
type cacheRemovedObject struct {
	oid  string
	path string
	refs []string
	// isWarned is set once the object was warned about as not back after a
	// refetch.
	isWarned bool
}

// removeCorruptLooseObjects removes, from a node's own cache, the loose files
// a failed fetch named that are regular files of the cache's own store and
// do not hold the object of their name, and answers them. git keeps such a
// file and fails over it at every fetch, whether the fetch was handed to it
// or the store is written by git alone; the cache is dispensable, so the
// file goes and a fetch run again brings the object. A file that holds its
// object, cannot be read, or is no regular file in a fan-out folder of the
// store is kept.
func (c *LocalGitx) removeCorruptLooseObjects(ctx context.Context, fetchErr error) []cacheRemovedObject {
	if !c.isDispensableCache || !isCorruptLooseObjectNamed(fetchErr.Error()) {
		return nil
	}
	store, isOwn := c.describeCacheStore(ctx)
	if !isOwn {
		return nil
	}
	idLength := hex.EncodedLen(newObjectHash(store.format).Size())
	oids, isOver := findCorruptLooseObjects(fetchErr.Error(), idLength)
	if isOver {
		if log := gitLogger(c.Log, logger.LevelWarn); log.IsEnabled(logger.LevelWarn) {
			log.Warn(cacheCorruptObjectsOverText,
				logger.Int(cacheLogCountField, len(oids)),
				logger.Int(cacheLogMaximumField, cacheCorruptObjectMaximumCount),
			)
		}
		return nil
	}
	return c.removeNamedLooseFiles(ctx, store, oids)
}

// removeNamedLooseFiles removes the loose file of each object that does not
// hold it, until the context ends, and answers what it removed.
func (c *LocalGitx) removeNamedLooseFiles(ctx context.Context, store looseObjectStore, oids []string) []cacheRemovedObject {
	writer := looseObjectWriter{store: store}
	var removed []cacheRemovedObject
	for _, oid := range oids {
		if ctx.Err() != nil {
			return removed
		}
		path := writer.formatObjectPath(oid)
		if reason := removeCorruptLooseFile(path, oid, store.format); reason != nil {
			if log := gitLogger(c.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
				log.Debug(cacheCorruptObjectKeptText,
					logger.Str(looseObjectLogObjectField, oid),
					logger.Str(looseObjectLogFileField, path),
					logger.Str(looseObjectLogReasonField, reason.Error()),
				)
			}
			continue
		}
		if log := gitLogger(c.Log, logger.LevelWarn); log.IsEnabled(logger.LevelWarn) {
			log.Warn(cacheCorruptObjectRemovedText,
				logger.Str(looseObjectLogObjectField, oid),
				logger.Str(looseObjectLogFileField, path),
			)
		}
		removed = append(removed, cacheRemovedObject{oid: oid, path: path})
	}
	return removed
}

// isCorruptLooseObjectNamed reports whether git's error names any loose
// object it could not read, before the store is described.
func isCorruptLooseObjectNamed(text string) bool {
	for _, pattern := range cacheCorruptObjectPatterns {
		if pattern.MatchString(text) {
			return true
		}
	}
	return false
}

// describeCacheStore asks git where the cache keeps its objects, and answers
// isOwn only for a store inside the cache's own folder.
func (c *LocalGitx) describeCacheStore(ctx context.Context) (looseObjectStore, bool) {
	description, err := c.run(ctx, transportResolveRevisionCommandName, looseObjectStoreAbsolutePathFlag,
		looseObjectStoreFormatFlag, looseObjectStorePathFlag, looseObjectStoreFolderName)
	if err != nil {
		if log := gitLogger(c.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(cacheCorruptObjectKeptText,
				logger.Err(err),
			)
		}
		return looseObjectStore{}, false
	}
	store, isRead := parseLooseObjectStore(description)
	if !isRead {
		if log := gitLogger(c.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(cacheCorruptObjectKeptText,
				logger.Str(looseObjectStoreDirLogField, description),
			)
		}
		return looseObjectStore{}, false
	}
	if err := checkPathInside(store.directory, c.Dir); err != nil {
		if log := gitLogger(c.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(cacheCorruptObjectKeptText,
				logger.Err(err),
				logger.Str(looseObjectStoreDirLogField, store.directory),
				logger.Str(looseObjectLogReasonField, cacheStoreOutsideText),
			)
		}
		return looseObjectStore{}, false
	}
	return store, true
}

// removeCorruptLooseFile removes a loose object file that does not hold the
// object of its name, and answers nil, or answers why it kept it. The file
// is judged through one open handle and removed only while the name still
// names that same file, so a whole object another writer renamed over it
// meanwhile stays. A fan-out folder that is a link is not followed.
func removeCorruptLooseFile(path, oid, format string) error {
	folder, err := os.Lstat(filepath.Dir(path))
	if err != nil {
		return err
	}
	if !folder.IsDir() {
		return fmt.Errorf("%s: %s", cacheCorruptObjectFolderText, folder.Mode())
	}
	named, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !named.Mode().IsRegular() {
		return fmt.Errorf("%s: %s", cacheCorruptObjectNoFileText, named.Mode())
	}
	judged, err := judgeLooseFile(path, named, oid, format)
	if err != nil {
		return err
	}
	return removeJudgedFile(path, judged)
}

// removeJudgedFile removes a judged file while its name still names it.
func removeJudgedFile(path string, judged os.FileInfo) error {
	again, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !os.SameFile(judged, again) {
		return errors.New(cacheCorruptObjectMovedText)
	}
	return os.Remove(path)
}

// judgeLooseFile opens a loose object file, makes sure it is the file found
// under the name, and answers its information when it does not hold the
// object of its name. A file that holds it, or that could not be read to its
// end, is kept, and the error says why. The handle is closed before the
// answer, as Windows removes no open file.
func judgeLooseFile(path string, named os.FileInfo, oid, format string) (os.FileInfo, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	opened, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(named, opened) {
		return nil, errors.New(cacheCorruptObjectMovedText)
	}
	object, err := readLooseFile(file, format, opened.Size())
	var unreadable *looseFileReadError
	switch {
	case errors.As(err, &unreadable):
		return nil, unreadable
	case err == nil && object.oid == oid:
		return nil, errors.New(cacheCorruptObjectWholeText)
	}
	return opened, nil
}

// looseFileObject is the object a whole loose object file holds.
type looseFileObject struct {
	kind string
	oid  string
}

// looseFileReadError is a loose object file that could not be read, which
// says nothing about what it holds.
type looseFileReadError struct {
	err error
}

func (e *looseFileReadError) Error() string { return e.err.Error() }

func (e *looseFileReadError) Unwrap() error { return e.err }

// looseFileSource reads a loose object file and keeps the first error of
// the file itself, so that a read error is told from a malformed stream.
type looseFileSource struct {
	reader io.Reader
	err    error
}

func (s *looseFileSource) Read(p []byte) (int, error) {
	count, err := s.reader.Read(p)
	if err != nil && !errors.Is(err, io.EOF) && s.err == nil {
		s.err = err
	}
	return count, err
}

// fail answers a read error of the file when there was one, and else that
// the file does not hold a well-formed object, for the given reason.
func (s *looseFileSource) fail(reason error) error {
	if s.err != nil {
		return &looseFileReadError{err: s.err}
	}
	return reason
}

// readLooseFile inflates a loose object file whole and answers the type it
// states and the id its header and content hash to. It streams the content
// through the hash, after a look at the size the header states: a file
// whose compressed bytes cannot inflate to that size is cut, and is not read
// on. compressedBytes is the file's size, or looseFileSizeUnknown. A file
// with anything after its stream is not well formed. A read error of the
// file is a looseFileReadError.
func readLooseFile(file io.Reader, format string, compressedBytes int64) (looseFileObject, error) {
	source := &looseFileSource{reader: file}
	compressed := bufio.NewReaderSize(source, looseObjectWriteBuffer)
	inflated, err := zlib.NewReader(compressed)
	if err != nil {
		return looseFileObject{}, source.fail(err)
	}
	defer func() { _ = inflated.Close() }()
	buffered := bufio.NewReaderSize(inflated, looseObjectWriteBuffer)
	header, err := buffered.ReadSlice(looseObjectHeaderTerminator)
	if err != nil {
		return looseFileObject{}, source.fail(errors.New(looseFileHeaderErrorText))
	}
	kind, sizeText, isHeader := strings.Cut(string(header[:len(header)-1]), looseObjectHeaderSeparator)
	size, err := strconv.ParseInt(sizeText, cacheObjectSizeBase, cacheObjectSizeBits)
	if !isHeader || err != nil || size < 0 {
		return looseFileObject{}, errors.New(looseFileHeaderErrorText)
	}
	if !isLooseObjectType(kind) {
		return looseFileObject{}, fmt.Errorf(looseFileTypeErrorFormat, kind)
	}
	if compressedBytes > looseFileSizeUnknown && size > compressedBytes*cacheDeflateMaximumRatio {
		return looseFileObject{}, errors.New(looseFileTooSmallErrorText)
	}
	digest := newObjectHash(format)
	digest.Write(header)
	count, err := io.Copy(digest, io.LimitReader(buffered, size))
	if err != nil {
		return looseFileObject{}, source.fail(err)
	}
	if count != size {
		return looseFileObject{}, errors.New(looseFileLengthErrorText)
	}
	// Reading on to the end also checks zlib's trailing checksum.
	extra, err := buffered.Read(make([]byte, 1))
	switch {
	case extra > 0:
		return looseFileObject{}, errors.New(looseFileLengthErrorText)
	case !errors.Is(err, io.EOF):
		return looseFileObject{}, source.fail(err)
	}
	// git refuses a file with anything after the stream where it reads an
	// object whole; the stricter rule is the one kept.
	if !isStreamEnd(compressed) {
		return looseFileObject{}, source.fail(errors.New(looseObjectTrailingBytesText))
	}
	return looseFileObject{kind: kind, oid: hex.EncodeToString(digest.Sum(nil))}, nil
}

// isLooseObjectType reports whether a type is one a loose object can have.
func isLooseObjectType(kind string) bool {
	for _, known := range cacheLooseObjectTypes {
		if kind == known {
			return true
		}
	}
	return false
}

// isRefetchVersion reports whether a git's fetch takes --refetch.
func isRefetchVersion(version string) bool {
	var major, minor int
	read, _ := fmt.Sscanf(version, cacheGitVersionFormat, &major, &minor)
	if read != cacheGitVersionNumbersCount {
		return false
	}
	return major > cacheRefetchMajorVersion ||
		major == cacheRefetchMajorVersion && minor >= cacheRefetchMinimumMinorVersion
}

// formatCacheFetchEnvironment is the environment that gives one git process
// the cache's fetch configuration, after any the node's own environment
// states the same way. A foreign repository is run without the node's.
func (c *LocalGitx) formatCacheFetchEnvironment() []string {
	count, err := strconv.Atoi(os.Getenv(cacheConfigurationCountName))
	if err != nil || count < 0 || c.isForeignRepository {
		count = 0
	}
	return []string{
		fmt.Sprintf(cacheConfigurationKeyFormat, count, cacheFetchConfigurationKey),
		fmt.Sprintf(cacheConfigurationValueFmt, count, cacheFetchConfigurationValue),
		fmt.Sprintf(cacheConfigurationCountFmt, count+1),
	}
}

// cacheFetch is one FetchRefs of a node's cache through git.
type cacheFetch struct {
	remote   string
	branches []string
	args     []string
}

// formatTransportRefs is the transport refs the fetch sets.
func (f cacheFetch) formatTransportRefs() []string {
	refs := make([]string, 0, len(f.branches))
	for _, branch := range f.branches {
		refs = append(refs, TransportRefPrefix+branch)
	}
	return refs
}

// cacheRepair is what one FetchRefs of a node's cache repairs: the objects
// earlier fetches removed and did not see come back, and the ones its own
// runs removed.
type cacheRepair struct {
	carried []cacheRemovedObject
	removed []cacheRemovedObject
}

// isUnderway reports whether any loose file was removed and not yet seen
// back, which makes the next run a refetch.
func (r cacheRepair) isUnderway() bool { return len(r.carried) > 0 || len(r.removed) > 0 }

// fetchCache runs the fetch of a node's cache through git and repairs the
// loose files git fails over. A fetch with nothing to repair is the same git
// fetch any repository runs.
//
// When git fails naming loose files of the cache's own store that do not hold
// their objects, the files are removed and the fetch is run again, with
// --refetch where git has it, so an object below a commit the cache already
// holds is sent again too, and with the cache's fetch configuration, so git
// reads every object it sends that the cache holds. git names one file per
// run, so the fetch is run again while each run names files it removes, at
// most cacheFetchAgainMaximumCount times. A fetch answers success only once
// every object it removed is readable. One that fails keeps what it removed,
// and later fetches of the handle are refetches until those objects are back
// or no ref needs them (see settleAbsentAfterRefetch): a fetch with no
// negotiation sends everything the fetched refs reach, so its success holds
// them whole, while a plain fetch would leave out objects below the commits
// the cache holds. Without --refetch, an object an earlier fetch removed
// fails each fetch until it is back.
func (c *LocalGitx) fetchCache(ctx context.Context, fetch cacheFetch) error {
	repair := cacheRepair{carried: c.cacheRepair.list()}
	var isVersionRead, isRefetchGit bool
	for again := 0; ; again++ {
		if repair.isUnderway() && !isVersionRead {
			isRefetchGit, isVersionRead = isRefetchVersion(c.GitVersion(ctx)), true
		}
		isRefetch := repair.isUnderway() && isRefetchGit
		// A fetch with nothing to repair runs as on any repository: git
		// unpacks a small fetch, and reads no object the cache holds.
		var env []string
		if repair.isUnderway() {
			env = c.formatCacheFetchEnvironment()
		}
		started := time.Now()
		_, err := c.runEnv(ctx, env, formatCacheRefetchArgs(fetch.args, isRefetch)...)
		if err == nil {
			return c.finishCacheRepair(ctx, fetch, repair, isRefetch)
		}
		if isEndedFetch(ctx, err) {
			c.removeEndedFetchLocks(ctx, fetch.branches, started)
			c.cacheRepair.add(repair.removed)
			return transportError(err, fetch.remote, cacheFetchOperationFormat, len(fetch.branches))
		}
		var named []cacheRemovedObject
		if again < cacheFetchAgainMaximumCount {
			named = c.removeCorruptLooseObjects(ctx, err)
		}
		if len(named) == 0 {
			c.cacheRepair.add(repair.removed)
			return transportError(err, fetch.remote, cacheFetchOperationFormat, len(fetch.branches))
		}
		for index := range named {
			named[index].refs = fetch.formatTransportRefs()
		}
		repair.removed = append(repair.removed, named...)
	}
}

// formatCacheRefetchArgs is a fetch's arguments, with --refetch for a
// refetch.
func formatCacheRefetchArgs(args []string, isRefetch bool) []string {
	if !isRefetch {
		return args
	}
	return append([]string{args[0], cacheRefetchFlag}, args[1:]...)
}

// finishCacheRepair settles a fetch that git completed. An object this fetch
// removed must be readable again, or the fetch fails naming it. An object an
// earlier fetch removed is forgotten once it is readable; one that is not
// fails the fetch unless the fetch was a refetch, which holds whole what the
// fetched refs reach (see settleAbsentAfterRefetch).
func (c *LocalGitx) finishCacheRepair(ctx context.Context, fetch cacheFetch, repair cacheRepair, isRefetch bool) error {
	absentRemoved, removedErr := c.findUnreadableObjects(ctx, repair.removed)
	absentCarried, carriedErr := c.findUnreadableObjects(ctx, repair.carried)
	if carriedErr != nil && isRefetch {
		absentCarried = c.settleAbsentAfterRefetch(ctx, absentCarried)
	}
	c.cacheRepair.drop(repair.carried)
	c.cacheRepair.add(append(absentRemoved, absentCarried...))
	if removedErr != nil {
		return transportError(removedErr, fetch.remote, cacheFetchOperationFormat, len(fetch.branches))
	}
	if carriedErr != nil && !isRefetch {
		return transportError(carriedErr, fetch.remote, cacheFetchOperationFormat, len(fetch.branches))
	}
	return nil
}

// settleAbsentAfterRefetch answers which objects an earlier fetch removed,
// and a refetch did not bring back, later fetches still refetch for. The
// refetch holds whole what the fetched refs reach, so they do not need the
// objects. When every object the cache's refs reach is readable, none of
// them needs the objects either: a plain fetch then leaves out only what
// its refs hold whole, and one whose tip needs an object brings it or fails.
// So the objects are forgotten, with one warning each. While a held ref
// still reaches one, a plain fetch could leave it out and answer success,
// so the refetches go on, also with one warning each. The walk runs only
// here, after a repair, never on a fetch with nothing to repair.
func (c *LocalGitx) settleAbsentAfterRefetch(ctx context.Context, absent []cacheRemovedObject) []cacheRemovedObject {
	_, heldErr := c.run(ctx, cacheHeldObjectsRevisionCommand, cacheHeldObjectsObjectsFlag, cacheHeldObjectsAllFlag,
		cacheHeldObjectsQuietFlag)
	message := cacheObjectGivenUpText
	if heldErr != nil {
		message = cacheObjectStillNeededText
	}
	kept := make([]cacheRemovedObject, 0, len(absent))
	for _, object := range absent {
		if heldErr == nil || !object.isWarned {
			if log := gitLogger(c.Log, logger.LevelWarn); log.IsEnabled(logger.LevelWarn) {
				log.Warn(message,
					logger.Str(looseObjectLogObjectField, object.oid),
					logger.Str(looseObjectLogFileField, object.path),
					logger.Strs(cacheLogRefsField, object.refs),
				)
			}
		}
		if heldErr != nil {
			object.isWarned = true
			kept = append(kept, object)
		}
	}
	return kept
}

// findUnreadableObjects answers the removed objects git cannot read, and an
// error naming the cache, the object and the file of the first.
func (c *LocalGitx) findUnreadableObjects(ctx context.Context, removed []cacheRemovedObject) ([]cacheRemovedObject, error) {
	var absent []cacheRemovedObject
	var first error
	for _, object := range removed {
		_, err := c.runStream(ctx, gitStream{stdout: io.Discard}, "cat-file", "-p", object.oid)
		if err == nil {
			continue
		}
		if first == nil {
			first = fmt.Errorf(cacheObjectAbsentErrorFormat, c.Dir, object.oid, object.path, err)
		}
		absent = append(absent, object)
	}
	return absent, first
}

// cacheRepairBacklog is the loose files of a node's cache that a fetch
// removed and did not see come back, once each. Its owner is the handle; it
// is safe for concurrent use.
type cacheRepairBacklog struct {
	mu      sync.Mutex
	objects []cacheRemovedObject
}

// list answers a copy of the backlog.
func (b *cacheRepairBacklog) list() []cacheRemovedObject {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.objects)
}

// add puts objects in the backlog that it does not hold yet.
func (b *cacheRepairBacklog) add(objects []cacheRemovedObject) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, object := range objects {
		if !slices.ContainsFunc(b.objects, func(held cacheRemovedObject) bool { return held.oid == object.oid }) {
			b.objects = append(b.objects, object)
		}
	}
}

// drop takes objects out of the backlog.
func (b *cacheRepairBacklog) drop(objects []cacheRemovedObject) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.objects = slices.DeleteFunc(b.objects, func(held cacheRemovedObject) bool {
		return slices.ContainsFunc(objects, func(object cacheRemovedObject) bool { return object.oid == held.oid })
	})
}
