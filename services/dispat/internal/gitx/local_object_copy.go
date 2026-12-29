// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

// Copying the objects a set of commits needs from one object store into
// another on the same machine, without pack-objects, unpack-objects or
// index-pack.
//
// The copy leaves an object out only because it is reachable from a commit
// that a ref of the destination points at, as the operation read that ref,
// and that the destination holds and can read: the trust git's own
// connectivity check places in `--not --all`. It never leaves one out because
// the destination holds it, because a store can hold an object without what
// that object names (an interrupted transfer, a killed collection, a
// concurrent prune). So the objects to write are found in the source alone: a
// walk from each new commit back to the destination's ref tips, taking of
// each new commit the parts of its tree that differ from its parents' trees.
// An entry the same as a parent's entry at the same path is reachable from
// that parent, which is a ref tip or itself written.
//
// The walk records each ref it stopped at, with the value it read. The
// caller states every one of them in the transaction that moves the refs:
// the leased refs by their old values, the others by a `verify` line. So a
// ref the walk relied on that moved before the commit fails the transaction,
// and nothing moves. A collection that drops objects at once while a copy
// is in flight, such as a concurrent `git gc --prune=now` or `git repack
// -ad`, is outside this, as it is outside `git push`, whose connectivity
// check and ref update are not atomic either.
//
// Every object read is hashed and refused unless it hashes to its own name,
// because the receiving side of a push or a fetch recomputes every hash and a
// store another node writes into is not trusted to be intact. Every object of
// the copy is written through the destination's loose object writer, under
// that store's own gates, whether or not the store holds it already (the
// writer then renews it, as git does, so that a concurrent prune does not take
// it), and referenced objects first: a blob before its tree, a tree before its
// commit, a parent before its child. A copy past its ceilings, one that meets
// an object it does not carry (a tag, a gitlink, a link, a name git checks by
// rules of its own) or cannot read, and one the writer declines, is left to
// the git transport; everything written by then is a complete closure nothing
// names yet.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	// localObjectCopyMaximumCount and localObjectCopyMaximumBytes bound one
	// copy. Coordination messages are a handful of small objects; a copy
	// beyond them, such as a large build output set, is left to the
	// transport, which streams a pack instead of holding objects in memory.
	localObjectCopyMaximumCount = 1024
	localObjectCopyMaximumBytes = 8 << 20
	// localObjectCopyMaximumReadBytes bounds everything one copy reads, the
	// parents' trees it compares against included.
	localObjectCopyMaximumReadBytes = 4 * localObjectCopyMaximumBytes
	// localObjectCopyDefaultUnpackLimit is git's own default for
	// transfer.unpackLimit: a transfer of this many objects or more is kept
	// as a pack, which the copy does not write.
	localObjectCopyDefaultUnpackLimit = 100
	// localObjectCopyCeilingMemoCount bounds the copies remembered as too
	// large, so a tip past the ceilings is not read again at every attempt.
	localObjectCopyCeilingMemoCount = 64
	// localObjectCopyMessageKind names the copied objects in the writer's
	// trace lines.
	localObjectCopyMessageKind = "closure copy"
	// localClosureMemoLifetime is how long a remembered closure is answered
	// for: far inside git's default prune expiry of two weeks.
	localClosureMemoLifetime = time.Hour
	// localClosureMemoCount bounds the commits remembered per store.
	localClosureMemoCount = 4096
	// localClosureMemoIndexSuffix and localClosureMemoPackSuffix end the
	// names of a pack's index and data files. git reads a pack through its
	// index, and only while the data file is beside it.
	localClosureMemoIndexSuffix    = ".idx"
	localClosureMemoPackSuffix     = ".pack"
	localClosureMemoAlternatesPath = "info/alternates"
	// localClosureMemoAlternatesVariable lends a store's git processes the
	// objects of other stores, as objects/info/alternates does.
	localClosureMemoAlternatesVariable = "GIT_ALTERNATE_OBJECT_DIRECTORIES"
	localClosureMemoVariableSeparator  = "="
	localObjectCopyPruneExpireSetting  = "gc.pruneexpire"
	// localObjectCopyMemoSeparator joins object ids into one memo key.
	localObjectCopyMemoSeparator = ","

	localObjectCopyCommitTreePrefix   = "tree "
	localObjectCopyCommitParentPrefix = "parent "
	localObjectCopyHeaderEnd          = "\n\n"

	localObjectCopyFormatReasonFormat  = "the stores hash objects with %s and %s"
	localObjectCopySourceReasonFormat  = "this side does not hold the object %s"
	localObjectCopyCeilingReasonFormat = "the objects to copy exceed %d objects or %d bytes"
	localObjectCopyUnpackReasonFormat  = "%s or %s of the receiving store keeps a transfer of %d objects " +
		"or more as a pack (a value git cannot read counts as 0)"
	localObjectCopyRememberedReasonText = "the same objects exceeded the copy's ceilings before"
	localObjectCopyTypeReasonFormat     = "the object %s is a %s, which is left to the transport"
	localObjectCopyEntryReasonFormat    = "the tree %s holds an entry of mode %s, which is left to the transport"
	localObjectCopyParseReasonFormat    = "the %s %s is not one the copy reads: %v"
	localObjectCopyHashErrorFormat      = "%w: the object %s read from %s does not hash to its name"
	localObjectCopyReadErrorFormat      = "gitx: reading the objects to copy from %s: %w"
	localObjectCopyDeclinedErrorFormat  = "%w: %s"
	localObjectCopyCeilingErrorFormat   = "%w: %w: %s"
	localObjectCopyCommitHeaderError    = "the commit header names no tree, or an id that is not one"
	localObjectCopyReaderSizeError      = "gitx: the object %s is %d bytes, at most %d are copied: %w"
	localObjectCopyReaderContentError   = "gitx: reading the %d bytes of %s: %w"
	localObjectCopyReaderTerminatorText = "gitx: the object %s has no terminating newline"
	localObjectCopyReaderBrokenText     = "gitx: the object reader stopped at an earlier object: %w"

	localClosureMemoForgottenMessage = "the closures copied before into this store are forgotten: " +
		"its packs changed, and a pack they rested on may be gone"
	localClosureMemoUnlistedMessage = "the closures copied before into this store are not consulted: " +
		"its pack folder could not be listed"
	localClosureMemoBorrowingMessage = "the closures copied before into this store are not consulted: " +
		"it borrows objects from another store through objects/info/alternates or GIT_ALTERNATE_OBJECT_DIRECTORIES"
	// localClosureMemoRepositoryLogField names the repository a line is
	// about, localClosureMemoPackFolderLogField the pack folder it listed.
	localClosureMemoRepositoryLogField = "dir"
	localClosureMemoPackFolderLogField = "packFolder"
	localClosureMemoPacksLogField      = "packs"
	localClosureMemoCountLogField      = "commits"
)

// localObjectCopyIntegerSuffixes are the units git reads after an integer
// setting.
var localObjectCopyIntegerSuffixes = map[string]int{"k": 1 << 10, "m": 1 << 20, "g": 1 << 30}

// errLocalCopyDeclined is a copy this file does not make: nothing the
// operation depends on was written, and the transport takes over.
var errLocalCopyDeclined = errors.New("gitx: the objects are left to the git transport")

// errLocalCopyOverCeiling is a declined copy that was too large.
var errLocalCopyOverCeiling = errors.New("gitx: the objects exceed the copy's ceilings")

// localObjectCopy copies object closures from source into destination.
type localObjectCopy struct {
	source      *LocalGitx
	destination *LocalGitx
	// boundary is the commits refs of the destination point at, as this
	// operation read them, each with one ref that points at it: the only
	// reason an object is left out.
	boundary map[string]string
	// widenBoundary, when set, answers every ref of the destination with its
	// commit. It is asked at most once, the first time the walk meets a
	// parent outside boundary, so a chain that extends a leased tip costs no
	// listing.
	widenBoundary func() map[string]string
	// stops, when set, receives each ref the walk stopped at with the value
	// it was read at; the caller verifies them where it moves the refs.
	stops map[string]string
	// maxCount is the most objects the copy writes: its own ceiling, below
	// the destination's unpack limit when one is set.
	maxCount int
	// unpackSetting is the receiving side's own unpack limit setting, named
	// with transfer.unpackLimit when a stated limit leaves every copy to git.
	unpackSetting string
	// syncCount, when above zero, is the object count from which the copy
	// syncs what it wrote before it returns.
	syncCount int
	// holdsCommit, when set, reports whether the destination holds a commit
	// it can read. A boundary value it does not hold is no boundary: the ref
	// names a commit its store lost, and the commit is copied as a new one.
	holdsCommit func(oid string) bool
	// checked is the boundary values holdsCommit answered for.
	checked map[string]bool
	// closures, when set, is the commits this process copied whole into the
	// destination a short while ago; the walk stops at them as at a ref.
	closures *localClosureMemo
	// holdsLooseCommit and objectFolder are the destination's, set while
	// closures is consulted; loose is the commits holdsLooseCommit answered
	// for.
	holdsLooseCommit func(oid string) bool
	objectFolder     string
	loose            map[string]bool
}

// readableCommitHolder is a destination writer that can tell a commit it
// holds and can read.
type readableCommitHolder interface {
	holdsReadableCommit(ctx context.Context, oid string) bool
}

// looseStoreLocated is a destination writer that names its store's object
// folder and tells a commit it holds as a whole loose file.
type looseStoreLocated interface {
	objectFolder() string
	holdsLooseCommit(oid string) bool
}

// copiedObject is one object read from the source, with what it names.
type copiedObject struct {
	object  transportObject
	entries []TreeEntry
	parents []string
	// tree is a commit's tree.
	tree string
	// references are the objects this one names: a commit's tree and
	// parents, a tree's entries.
	references []string
}

// copyClosures makes every object the tips need present in the destination.
func (c localObjectCopy) copyClosures(ctx context.Context, tips []string) error {
	format, err := c.resolveFormat(ctx)
	if err != nil {
		return err
	}
	writer := c.destination.preferredObjectWriter(ctx)
	if declined, isDeclined := writer.(declinedObjectWriter); isDeclined {
		err := fmt.Errorf(localObjectCopyDeclinedErrorFormat, errLocalCopyDeclined, declined.reason)
		if isOperatorStated(declined.reason) {
			return operatorStatedError{err: err}
		}
		return err
	}
	// Only a stated unpack limit keeps every transfer as a pack.
	if c.maxCount <= 0 {
		return operatorStatedError{err: fmt.Errorf(localObjectCopyDeclinedErrorFormat, errLocalCopyDeclined,
			fmt.Sprintf(localObjectCopyUnpackReasonFormat, c.unpackSetting, localRemoteTransferUnpackLimitSetting,
				max(c.maxCount+1, 0)))}
	}
	if holder, isHolder := writer.(readableCommitHolder); isHolder {
		c.holdsCommit = func(oid string) bool { return holder.holdsReadableCommit(ctx, oid) }
	}
	generation := c.consultClosures(writer)
	collected, err := c.collect(ctx, format, tips)
	if err != nil || len(collected) == 0 {
		return err
	}
	request := transportObjectWrite{kind: localObjectCopyMessageKind, format: format, isCopy: true,
		isSynced: c.syncCount > 0 && len(collected) >= c.syncCount}
	for _, layer := range orderCopiedLayers(collected) {
		for _, object := range layer {
			request.objects = append(request.objects, object.object)
			request.entries = append(request.entries, object.entries...)
			request.parents = append(request.parents, object.parents...)
			if object.tree != "" {
				request.trees = append(request.trees, object.tree)
			}
		}
		request.layerEnds = append(request.layerEnds, len(request.objects))
	}
	err = writer.writeObjects(ctx, request)
	if errors.Is(err, errObjectWriteLeftToGit) {
		return fmt.Errorf(localObjectCopyDeclinedErrorFormat, errLocalCopyDeclined, err)
	}
	if err == nil {
		c.rememberCopied(collected, generation)
	}
	return err
}

// rememberCopied adds a written copy's commits to the memo, unless the store
// started borrowing objects during the copy.
func (c *localObjectCopy) rememberCopied(collected map[string]*copiedObject, generation uint64) {
	if c.closures == nil || c.isDestinationBorrowing() {
		return
	}
	c.closures.remember(collected, generation)
}

// isDestinationBorrowing reports whether the destination reads objects of
// another store: through objects/info/alternates, or through
// GIT_ALTERNATE_OBJECT_DIRECTORIES in the environment the destination's own
// git processes receive, its reader among them. A collection in the lender
// is not seen in this store's pack folder.
func (c *localObjectCopy) isDestinationBorrowing() bool {
	return isBorrowingStore(c.objectFolder) || isBorrowingEnvironment(c.destination.formatEnvironment())
}

// consultClosures checks the memo against the destination before the walk
// trusts it, and answers the memo's generation the copy may remember into.
// It sets c's memo fields, c being copyClosures' own copy of the copier. A
// destination that borrows objects, or whose packs cannot be listed, is
// copied without the memo: a collection in the lender is not seen in this
// store's pack folder.
func (c *localObjectCopy) consultClosures(writer transportObjectWritable) uint64 {
	if c.closures == nil {
		return 0
	}
	located, isLocated := writer.(looseStoreLocated)
	if !isLocated {
		c.closures = nil
		return 0
	}
	c.objectFolder = located.objectFolder()
	if c.isDestinationBorrowing() {
		c.closures.logDecline(c.destination, localClosureMemoBorrowingMessage, nil)
		c.closures = nil
		return 0
	}
	generation, err := c.closures.checkPacks(filepath.Join(c.objectFolder, looseObjectPackFolderName), c.destination.Log)
	if err != nil {
		c.closures.logDecline(c.destination, localClosureMemoUnlistedMessage, err)
		c.closures = nil
		return 0
	}
	c.holdsLooseCommit = located.holdsLooseCommit
	return generation
}

// isBorrowingStore reports whether a store reads objects of another store
// through objects/info/alternates. A file that cannot be told absent counts
// as borrowing.
func isBorrowingStore(objectFolder string) bool {
	_, err := os.Lstat(filepath.Join(objectFolder, localClosureMemoAlternatesPath))
	return !errors.Is(err, fs.ErrNotExist)
}

// isBorrowingEnvironment reports whether a git process environment names
// stores to borrow objects from.
func isBorrowingEnvironment(environment []string) bool {
	for _, variable := range environment {
		name, value, _ := strings.Cut(variable, localClosureMemoVariableSeparator)
		if name == localClosureMemoAlternatesVariable && value != "" {
			return true
		}
	}
	return false
}

func (c localObjectCopy) resolveFormat(ctx context.Context) (string, error) {
	sourceFormat, err := c.source.resolveObjectFormat(ctx)
	if err != nil {
		return "", err
	}
	destinationFormat, err := c.destination.resolveObjectFormat(ctx)
	if err != nil {
		return "", err
	}
	if sourceFormat != destinationFormat {
		return "", fmt.Errorf(localObjectCopyDeclinedErrorFormat, errLocalCopyDeclined,
			fmt.Sprintf(localObjectCopyFormatReasonFormat, sourceFormat, destinationFormat))
	}
	return sourceFormat, nil
}

// collect answers the objects the tips need beyond the boundary, each read
// from the source and checked against its name. The walk runs on the source's
// reader; a reader that broke is the reader's failure, which UseObjectReader
// repeats on a reader of its own, and anything else is the walk's answer.
func (c localObjectCopy) collect(ctx context.Context, format string, tips []string) (map[string]*copiedObject, error) {
	var collected map[string]*copiedObject
	var walkErr error
	err := c.source.UseObjectReader(ctx, func(reader *ObjectReader) error {
		walk := newClosureWalk(&c, reader, format)
		walkErr = walk.run(tips)
		if walkErr != nil && reader.isBroken {
			return walkErr
		}
		collected = walk.collected
		return nil
	})
	if ctxErr := ctx.Err(); ctxErr != nil && (err != nil || walkErr != nil) {
		// The caller's end kills the reader, and a read on a broken reader
		// reports a transport limit: the copy was cut short, not too large,
		// and must not be remembered as a copy past the ceilings.
		return nil, fmt.Errorf(localObjectCopyReadErrorFormat, c.source.Dir, errors.Join(ctxErr, err, walkErr))
	}
	if errors.Is(err, ErrTransportLimit) {
		return nil, c.declineCeiling()
	}
	if err != nil {
		return nil, fmt.Errorf(localObjectCopyReadErrorFormat, c.source.Dir, err)
	}
	if errors.Is(walkErr, ErrTransportLimit) {
		return nil, c.declineCeiling()
	}
	if walkErr != nil {
		return nil, walkErr
	}
	return collected, nil
}

func (c localObjectCopy) declineCeiling() error {
	return fmt.Errorf(localObjectCopyCeilingErrorFormat, errLocalCopyDeclined, errLocalCopyOverCeiling,
		fmt.Sprintf(localObjectCopyCeilingReasonFormat, c.maxCount, localObjectCopyMaximumBytes))
}

// isBoundary reports whether a ref of the destination points at oid and the
// destination holds that commit. The boundary is widened once, when allowed,
// the first time a commit is not in it.
func (c *localObjectCopy) isBoundary(oid string, isWideningAllowed bool) bool {
	if _, isTip := c.boundary[oid]; !isTip && isWideningAllowed && c.widenBoundary != nil {
		c.widen()
	}
	ref, isTip := c.boundary[oid]
	if !isTip || !c.isHeldCommit(oid) {
		return false
	}
	if c.stops != nil {
		c.stops[ref] = oid
	}
	return true
}

// widen adds every ref of the destination to the boundary, once. A value the
// operation read already keeps the ref it was read from.
func (c *localObjectCopy) widen() {
	listed := c.widenBoundary()
	c.widenBoundary = nil
	widened := maps.Clone(c.boundary)
	if widened == nil {
		widened = make(map[string]string, len(listed))
	}
	for _, ref := range slices.Sorted(maps.Keys(listed)) {
		if _, isKnown := widened[listed[ref]]; !isKnown {
			widened[listed[ref]] = ref
		}
	}
	c.boundary = widened
}

// isLooseCommit asks the destination once per remembered commit the walk
// meets whether it holds it as a whole loose file.
func (c *localObjectCopy) isLooseCommit(oid string) bool {
	if c.holdsLooseCommit == nil {
		return false
	}
	if isLoose, isChecked := c.loose[oid]; isChecked {
		return isLoose
	}
	if c.loose == nil {
		c.loose = make(map[string]bool)
	}
	c.loose[oid] = c.holdsLooseCommit(oid)
	return c.loose[oid]
}

// isHeldCommit asks the destination once per boundary value the walk meets.
func (c *localObjectCopy) isHeldCommit(oid string) bool {
	if c.holdsCommit == nil {
		return true
	}
	if isHeld, isChecked := c.checked[oid]; isChecked {
		return isHeld
	}
	if c.checked == nil {
		c.checked = make(map[string]bool)
	}
	c.checked[oid] = c.holdsCommit(oid)
	return c.checked[oid]
}

// closureWalk is one walk of a copy on one reader.
type closureWalk struct {
	copy   *localObjectCopy
	reader *ObjectReader
	format string
	// collected is the objects to write; read is every object read, for
	// comparison or to write, by id.
	collected map[string]*copiedObject
	read      map[string]*copiedObject
	newBytes  int64
	readBytes int64
}

func newClosureWalk(c *localObjectCopy, reader *ObjectReader, format string) *closureWalk {
	return &closureWalk{copy: c, reader: reader, format: format,
		collected: make(map[string]*copiedObject), read: make(map[string]*copiedObject)}
}

// run walks the commits from the tips back to the boundary.
func (w *closureWalk) run(tips []string) error {
	queued := make(map[string]bool, len(tips))
	var queue []string
	for _, tip := range tips {
		// A tip is never asked to widen the boundary: every new tip would
		// pay the listing.
		if !queued[tip] && !w.isRemembered(tip) && !w.copy.isBoundary(tip, false) {
			queued[tip] = true
			queue = append(queue, tip)
		}
	}
	for len(queue) > 0 {
		oid := queue[0]
		queue = queue[1:]
		commit, err := w.collect(oid, transportCommitObjectTypeName)
		if err != nil {
			return err
		}
		var bases []string
		for _, parent := range commit.parents {
			if !queued[parent] && !w.isRemembered(parent) && !w.copy.isBoundary(parent, true) {
				queued[parent] = true
				queue = append(queue, parent)
			}
			base, isRead, err := w.readForComparison(parent, transportCommitObjectTypeName)
			if err != nil {
				return err
			}
			if isRead {
				bases = append(bases, base.tree)
			}
		}
		if err := w.collectTree(commit.tree, bases); err != nil {
			return err
		}
	}
	return nil
}

// isRemembered reports whether the walk stops at a commit this process
// copied whole a short while ago. The destination must still hold it as the
// loose file the copy wrote, and the source too: git push reads every commit
// no ref of the destination reaches, so a source that lost one makes the
// push fail, and so the copy. The destination's object reader is not asked:
// a remembered commit that is no longer loose was packed by a collection the
// memo did not see, and a reader that lives across collections can still
// answer for it from a pack a later collection deleted.
func (w *closureWalk) isRemembered(oid string) bool {
	if !w.copy.closures.isWhole(oid) || !w.copy.isLooseCommit(oid) {
		return false
	}
	_, isRead, err := w.readForComparison(oid, transportCommitObjectTypeName)
	return err == nil && isRead
}

// collectTree adds a tree and the parts of it that differ from bases, the
// trees at the same path in the parents of the commit it belongs to.
func (w *closureWalk) collectTree(tree string, bases []string) error {
	if slices.Contains(bases, tree) || w.collected[tree] != nil {
		return nil
	}
	object, err := w.collect(tree, transportTreeObjectTypeName)
	if err != nil {
		return err
	}
	var baseEntries []TreeEntry
	for _, base := range bases {
		read, isRead, err := w.readForComparison(base, transportTreeObjectTypeName)
		if err != nil {
			return err
		}
		if isRead {
			baseEntries = append(baseEntries, read.entries...)
		}
	}
	for _, entry := range object.entries {
		if isEntryInBases(entry, baseEntries) {
			continue
		}
		objectType, _ := findPlainEntryType(entry.Mode)
		if objectType == transportTreeObjectTypeName {
			if err := w.collectTree(entry.OID, findSubtrees(entry.Name, baseEntries)); err != nil {
				return err
			}
			continue
		}
		if w.collected[entry.OID] == nil {
			if _, err := w.collect(entry.OID, transportBlobObjectTypeName); err != nil {
				return err
			}
		}
	}
	return nil
}

// isEntryInBases reports whether a parent holds the same object at the same
// path, so the object is reachable from that parent.
func isEntryInBases(entry TreeEntry, bases []TreeEntry) bool {
	return slices.ContainsFunc(bases, func(base TreeEntry) bool {
		_, isPlain := findPlainEntryType(base.Mode)
		return isPlain && base.Name == entry.Name && base.OID == entry.OID
	})
}

func findSubtrees(name string, bases []TreeEntry) []string {
	var subtrees []string
	for _, base := range bases {
		if objectType, _ := findPlainEntryType(base.Mode); objectType == transportTreeObjectTypeName && base.Name == name {
			subtrees = append(subtrees, base.OID)
		}
	}
	return subtrees
}

// collect adds one object the copy writes, of the type its referrer says it
// has. An object this side does not hold, or one of another type, is left to
// the transport, which judges it.
func (w *closureWalk) collect(oid, objectType string) (*copiedObject, error) {
	if object := w.collected[oid]; object != nil {
		return object, nil
	}
	object, isRead, err := w.readForComparison(oid, objectType)
	if err != nil {
		return nil, err
	}
	if !isRead {
		return nil, fmt.Errorf(localObjectCopyDeclinedErrorFormat, errLocalCopyDeclined,
			fmt.Sprintf(localObjectCopySourceReasonFormat, oid))
	}
	if err := checkCopiedEntries(object); err != nil {
		return nil, err
	}
	w.newBytes += int64(len(object.object.content))
	if len(w.collected) >= w.copy.maxCount || w.newBytes > localObjectCopyMaximumBytes {
		return nil, w.copy.declineCeiling()
	}
	w.collected[oid] = object
	return object, nil
}

// checkCopiedEntries declines a tree whose entries the copy does not write: a
// gitlink and a link. It is asked before anything is written, so such a tree
// costs no write. Entry names are not judged: the transport writes them
// without unpack-objects --strict, and a .gitignore is in most trees.
func checkCopiedEntries(object *copiedObject) error {
	for _, entry := range object.entries {
		if _, isPlain := findPlainEntryType(entry.Mode); !isPlain {
			return fmt.Errorf(localObjectCopyDeclinedErrorFormat, errLocalCopyDeclined,
				fmt.Sprintf(localObjectCopyEntryReasonFormat, object.object.oid, entry.Mode))
		}
	}
	return nil
}

// readForComparison reads one object of the given type from the source and
// checks it against its name. isRead is false for an object the source does
// not hold. Anything the copy cannot read or parse is left to the transport;
// an object that does not hash to its name is corrupt.
func (w *closureWalk) readForComparison(oid, objectType string) (*copiedObject, bool, error) {
	if object := w.read[oid]; object != nil {
		return object, w.requireType(object, objectType) == nil, w.requireType(object, objectType)
	}
	// An object this process wrote a moment ago, and whose loose file is still
	// in the store, is read from memory; it is hashed below as any other.
	kind, content, isRecent := w.copy.source.recentObjects.load(oid)
	var err error
	switch {
	case !isRecent:
		kind, content, err = w.reader.readWholeObject(oid, localObjectCopyMaximumReadBytes-w.readBytes)
	case int64(len(content)) > localObjectCopyMaximumReadBytes-w.readBytes:
		err = fmt.Errorf(localObjectCopyReaderSizeError, oid, len(content), localObjectCopyMaximumReadBytes-w.readBytes, ErrTransportLimit)
	}
	if errors.Is(err, ErrObjectMissing) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	w.readBytes += int64(len(content))
	if formatObjectID(w.format, kind, content) != oid {
		return nil, false, fmt.Errorf(localObjectCopyHashErrorFormat, errLocalCopyCorrupt, oid, w.copy.source.Dir)
	}
	object, err := parseCopiedObject(oid, kind, content)
	if err != nil {
		return nil, false, err
	}
	w.read[oid] = object
	if err := w.requireType(object, objectType); err != nil {
		return nil, false, err
	}
	return object, true, nil
}

func (w *closureWalk) requireType(object *copiedObject, objectType string) error {
	if object.object.kind == objectType {
		return nil
	}
	return fmt.Errorf(localObjectCopyDeclinedErrorFormat, errLocalCopyDeclined,
		fmt.Sprintf(localObjectCopyTypeReasonFormat, object.object.oid, object.object.kind))
}

// parseCopiedObject answers what one object names. A kind the copy does not
// carry, and an object it cannot parse, is left to the transport: the object
// hashed to its name, so it is git's to judge.
func parseCopiedObject(oid, kind string, content []byte) (*copiedObject, error) {
	object := &copiedObject{object: transportObject{kind: kind, oid: oid, content: content}}
	switch kind {
	case transportBlobObjectTypeName:
		return object, nil
	case transportCommitObjectTypeName:
		tree, parents, err := parseCopiedCommit(content)
		if err != nil {
			return nil, fmt.Errorf(localObjectCopyDeclinedErrorFormat, errLocalCopyDeclined,
				fmt.Sprintf(localObjectCopyParseReasonFormat, kind, oid, err))
		}
		object.tree, object.parents = tree, parents
		object.references = append([]string{tree}, parents...)
		return object, nil
	case transportTreeObjectTypeName:
		entries, err := parseTreeObject(oid, content)
		if err != nil {
			return nil, fmt.Errorf(localObjectCopyDeclinedErrorFormat, errLocalCopyDeclined,
				fmt.Sprintf(localObjectCopyParseReasonFormat, kind, oid, err))
		}
		for _, entry := range entries {
			object.references = append(object.references, entry.OID)
		}
		object.entries = entries
		return object, nil
	}
	return nil, fmt.Errorf(localObjectCopyDeclinedErrorFormat, errLocalCopyDeclined,
		fmt.Sprintf(localObjectCopyTypeReasonFormat, oid, kind))
}

// parseCopiedCommit reads a commit's tree and parents from its header. A
// continuation line of a multi-line header, such as a signature, starts with
// a space and is never taken for a tree or a parent.
func parseCopiedCommit(content []byte) (string, []string, error) {
	header, _, _ := bytes.Cut(content, []byte(localObjectCopyHeaderEnd))
	tree := ""
	var parents []string
	for line := range strings.Lines(string(header)) {
		line = strings.TrimSuffix(line, transportObjectLineSeparatorText)
		if value, isTree := strings.CutPrefix(line, localObjectCopyCommitTreePrefix); isTree && tree == "" {
			tree = value
			continue
		}
		if value, isParent := strings.CutPrefix(line, localObjectCopyCommitParentPrefix); isParent {
			parents = append(parents, value)
		}
	}
	if !transportOID(tree) || slices.ContainsFunc(parents, func(parent string) bool { return !transportOID(parent) }) {
		return "", nil, errors.New(localObjectCopyCommitHeaderError)
	}
	return tree, parents, nil
}

// orderCopiedLayers groups the collected objects so that each layer names
// only objects of earlier layers or objects reachable from the boundary:
// writing the layers in order never leaves an object without its closure.
func orderCopiedLayers(collected map[string]*copiedObject) [][]*copiedObject {
	depths := make(map[string]int, len(collected))
	var resolveDepth func(oid string) int
	resolveDepth = func(oid string) int {
		if depth, isKnown := depths[oid]; isKnown {
			return depth
		}
		depth := 0
		for _, reference := range collected[oid].references {
			if _, isCollected := collected[reference]; isCollected {
				depth = max(depth, resolveDepth(reference)+1)
			}
		}
		depths[oid] = depth
		return depth
	}
	oids := make([]string, 0, len(collected))
	for oid := range collected {
		oids = append(oids, oid)
	}
	slices.Sort(oids)
	var layers [][]*copiedObject
	for _, oid := range oids {
		depth := resolveDepth(oid)
		for len(layers) <= depth {
			layers = append(layers, nil)
		}
		layers[depth] = append(layers[depth], collected[oid])
	}
	return layers
}

// resolveUnpackLimit is the object count from which a store keeps a transfer
// as a pack, as git reads it: the side's own setting when it is not negative,
// else transfer.unpackLimit when that is not negative, else git's default,
// and whether a setting stated it. A value this file does not read as git
// does is answered as a stated zero, which declines every copy.
func resolveUnpackLimit(values settingValues, name string) (int, bool) {
	for _, setting := range []string{name, localRemoteTransferUnpackLimitSetting} {
		value, isSet := values[setting]
		if !isSet {
			continue
		}
		limit, isRead := parseGitInteger(value.value)
		if !isRead {
			return 0, true
		}
		if limit >= 0 {
			return limit, true
		}
	}
	return localObjectCopyDefaultUnpackLimit, false
}

// localCopyLimits are the most objects a copy writes and the count from
// which it syncs them.
type localCopyLimits struct {
	maxCount  int
	syncCount int
}

// resolveCopyLimits applies a store's unpack limit to a copy. A limit an
// operator stated is obeyed: a copy of that many objects or more is left to
// the transport, which keeps it as a pack. With git's default, the copy goes
// up to its own ceilings, and one of as many objects as the default syncs
// what it wrote, as git syncs the pack it would have kept.
func resolveCopyLimits(values settingValues, name string) localCopyLimits {
	limit, isStated := resolveUnpackLimit(values, name)
	if isStated {
		return localCopyLimits{maxCount: min(localObjectCopyMaximumCount, limit-1)}
	}
	return localCopyLimits{maxCount: localObjectCopyMaximumCount, syncCount: limit}
}

// parseGitInteger reads an integer setting as git does, with its k, m and g
// suffixes.
func parseGitInteger(value string) (int, bool) {
	text := strings.ToLower(strings.TrimSpace(value))
	scale := 1
	for suffix, factor := range localObjectCopyIntegerSuffixes {
		if trimmed, isScaled := strings.CutSuffix(text, suffix); isScaled {
			text, scale = trimmed, factor
			break
		}
	}
	number, err := strconv.Atoi(text)
	if err != nil {
		return 0, false
	}
	return number * scale, true
}

// localClosureMemo remembers the commits whose whole closure this process
// wrote into one store: every commit a copy collected, once the copy wrote or
// renewed all of it, the rest of its closure being reachable from the refs
// and remembered commits the copy stopped at. A later copy stops at such a
// commit as at a ref, so an object is never left out because the store holds
// it, only because this process wrote it there.
//
// The closure stays whole while nothing removes its objects. Every object
// the copy wrote or renewed is loose, and git prunes an unreachable loose
// object only when it is older than gc.pruneExpire, two weeks by default,
// keeping what a younger object reaches; a prune that expires everything
// takes the remembered commit with its closure. So a commit is answered for
// an hour after it was remembered, only while its loose file is there, and
// the owner consults the memo only for a store that states no gc.pruneExpire
// and borrows no objects, through objects/info/alternates or
// GIT_ALTERNATE_OBJECT_DIRECTORIES.
//
// The rest of the closure can live in packs, and `git repack -ad` drops an
// unreachable packed object at once, whatever its age, while a younger loose
// child stays readable. So the memo keeps the packs the store held when it
// was last checked, and the modification time of their folder, and is
// emptied when the set differs in any way, a pack gone or a pack added, or
// when the time differs; its generation counts those times, so that a copy
// that began before cannot remember into the emptied memo. Two limits
// remain. A collection that drops objects at once while a copy is in flight
// is outside it, as it is outside a push. And a pack that a collection makes
// and a later one deletes, both between two checks, is not seen when the
// store's packs are the same before and after and the folder's time, as this
// process reads it, has not moved: a loose remembered commit above the
// history that pack held then still counts. The time moves with every name
// added to or removed from the folder, but a file system can keep it coarser
// than two collections apart.
//
// It is bounded and safe for concurrent use; its owner is the
// localRepositoryRemote that copies into the store.
type localClosureMemo struct {
	mu         sync.Mutex
	remembered map[string]time.Time
	// packs is every pack the store held at the last check, by name without
	// suffix; nil before the first check. packFolderTime is the folder's
	// modification time at that check. A copy that publishes a pack of its
	// own must take both again after publishing.
	packs          map[string]bool
	packFolderTime time.Time
	generation     uint64
	// reportedDecline is the last reason the memo was not consulted, so that
	// a lasting reason is a debug line once and trace after; a check of the
	// packs clears it, so a reason that comes back is a debug line again.
	reportedDecline string
}

func (m *localClosureMemo) isWhole(oid string) bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	at, isRemembered := m.remembered[oid]
	return isRemembered && time.Since(at) < localClosureMemoLifetime
}

// logDecline writes the line that says why a copy does not consult the
// memo: debug the first time for a reason, trace while it repeats.
func (m *localClosureMemo) logDecline(git *LocalGitx, reason string, err error) {
	m.mu.Lock()
	isRepeated := m.reportedDecline == reason
	m.reportedDecline = reason
	m.mu.Unlock()
	level := logger.LevelDebug
	if isRepeated {
		level = logger.LevelTrace
	}
	if log := gitLogger(git.Log, level); log.IsEnabled(level) {
		log.Log(level, reason, logger.Err(err), logger.Str(localClosureMemoRepositoryLogField, git.Dir))
	}
}

// checkPacks lists the pack folder and empties the memo when its packs or
// its modification time differ from the last check's, and answers the
// generation a copy that starts now remembers into. The folder is listed
// under the lock, so the checks of two copies see the folder in the order
// they keep.
func (m *localClosureMemo) checkPacks(folder string, log zerolog.Logger) (uint64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	packs, packFolderTime, err := listPackFolder(folder)
	if err != nil {
		return m.generation, err
	}
	m.reportedDecline = ""
	if m.packs != nil && (!maps.Equal(m.packs, packs) || !m.packFolderTime.Equal(packFolderTime)) {
		if len(m.remembered) > 0 {
			if log := gitLogger(log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
				log.Debug(localClosureMemoForgottenMessage,
					logger.Str(localClosureMemoPackFolderLogField, folder),
					logger.Int(localClosureMemoPacksLogField, len(packs)),
					logger.Int(localClosureMemoCountLogField, len(m.remembered)),
				)
			}
		}
		m.remembered = nil
		m.generation++
	}
	m.packs = packs
	m.packFolderTime = packFolderTime
	return m.generation, nil
}

// listPackFolder answers the packs of a pack folder that git can read, by
// name without suffix: an index with its data file beside it. git installs a
// pack's index last and removes it first, and finds packs by their indexes,
// so a data file left without its index is no pack. It also answers the
// folder's modification time, from the handle the listing reads. A folder
// that is not there holds none, at the zero time. It is the one listing of
// the folder a copy makes.
func listPackFolder(folder string) (map[string]bool, time.Time, error) {
	handle, err := os.Open(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]bool{}, time.Time{}, nil
	}
	if err != nil {
		return nil, time.Time{}, err
	}
	defer handle.Close()
	info, err := handle.Stat()
	if err != nil {
		return nil, time.Time{}, err
	}
	entries, err := handle.ReadDir(-1)
	if err != nil {
		return nil, time.Time{}, err
	}
	files := make(map[string]bool, len(entries))
	for _, entry := range entries {
		files[entry.Name()] = true
	}
	packs := make(map[string]bool)
	for name := range files {
		if base, isIndex := strings.CutSuffix(name, localClosureMemoIndexSuffix); isIndex && files[base+localClosureMemoPackSuffix] {
			packs[base] = true
		}
	}
	return packs, info.ModTime(), nil
}

// remember adds the commits of a copy that began at generation; the copy of
// an emptied memo's earlier generation adds nothing.
func (m *localClosureMemo) remember(collected map[string]*copiedObject, generation uint64) {
	if m == nil {
		return
	}
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	if generation != m.generation {
		return
	}
	if m.remembered == nil || len(m.remembered)+len(collected) > localClosureMemoCount {
		m.remembered = make(map[string]time.Time)
	}
	for oid, object := range collected {
		if object.object.kind == transportCommitObjectTypeName {
			m.remembered[oid] = now
		}
	}
}

// selectClosureMemo is the memo a copy into a store with these settings
// consults: none when the store states its own prune expiry.
func selectClosureMemo(memo *localClosureMemo, values settingValues) *localClosureMemo {
	if _, isSet := values[localObjectCopyPruneExpireSetting]; isSet {
		return nil
	}
	return memo
}

// localCopyCeilingMemo remembers the copies that were too large, so an
// operation that repeats one goes to the transport without reading it again.
// Its owner is the localRepositoryRemote; it is bounded and safe for
// concurrent use.
type localCopyCeilingMemo struct {
	mu   sync.Mutex
	keys map[string]bool
}

func formatCopyMemoKey(tips []string, boundary map[string]string, maxCount int) string {
	return strings.Join(slices.Sorted(slices.Values(tips)), localObjectCopyMemoSeparator) +
		localObjectCopyMemoSeparator + strconv.Itoa(maxCount) + localObjectCopyMemoSeparator +
		strings.Join(slices.Sorted(maps.Keys(boundary)), localObjectCopyMemoSeparator)
}

func (m *localCopyCeilingMemo) isRemembered(key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.keys[key]
}

func (m *localCopyCeilingMemo) remember(key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.keys == nil || len(m.keys) >= localObjectCopyCeilingMemoCount {
		m.keys = make(map[string]bool)
	}
	m.keys[key] = true
}

// copyWithMemo runs a copy unless the same copy was too large before, and
// remembers one that is.
func (m *localCopyCeilingMemo) copyWithMemo(ctx context.Context, copier localObjectCopy, tips []string) error {
	key := formatCopyMemoKey(tips, copier.boundary, copier.maxCount)
	if m.isRemembered(key) {
		return fmt.Errorf(localObjectCopyCeilingErrorFormat, errLocalCopyDeclined, errLocalCopyOverCeiling,
			localObjectCopyRememberedReasonText)
	}
	err := copier.copyClosures(ctx, tips)
	if errors.Is(err, errLocalCopyOverCeiling) {
		m.remember(key)
	}
	return err
}

// readWholeObject reads one object of any type, refusing one larger than
// maxBytes before a byte of it is read. A missing object is ErrObjectMissing
// and leaves the reader at an object boundary.
func (r *ObjectReader) readWholeObject(oid string, maxBytes int64) (string, []byte, error) {
	if r.isBroken {
		return "", nil, fmt.Errorf(localObjectCopyReaderBrokenText, ErrTransportLimit)
	}
	kind, size, err := r.requestAnyType(oid)
	if err != nil {
		return "", nil, err
	}
	if size > maxBytes {
		r.isBroken = true
		return "", nil, fmt.Errorf(localObjectCopyReaderSizeError, oid, size, maxBytes, ErrTransportLimit)
	}
	content := make([]byte, size)
	if _, err := io.ReadFull(r.stdout, content); err != nil {
		r.isBroken = true
		return "", nil, fmt.Errorf(localObjectCopyReaderContentError, size, oid, err)
	}
	ending, err := r.stdout.ReadByte()
	if err != nil || ending != transportObjectHeaderLineDelimiterByte {
		r.isBroken = true
		return "", nil, fmt.Errorf(localObjectCopyReaderTerminatorText, oid)
	}
	return kind, content, nil
}
