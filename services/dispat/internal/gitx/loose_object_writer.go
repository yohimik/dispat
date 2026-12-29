// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"bufio"
	"bytes"
	"cmp"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"

	"github.com/yohimik/dispat/services/dispat/internal/fsx"
	"github.com/yohimik/kit/pkg/logger"
)

// looseObjectWrittenMessage is the trace line of one object written without a
// git process, the counterpart of a git line for `hash-object`: its arguments
// name the object's kind, its id and the message it belongs to.
const looseObjectWrittenMessage = "git object written in process"

const (
	looseObjectLogArgumentsField  = "args"
	looseObjectLogDurationField   = "took"
	looseObjectLogBytesField      = "inBytes"
	looseObjectLogExistingField   = "existing"
	looseObjectLogSyncedField     = "synced"
	looseObjectLogFileField       = "file"
	looseObjectLogOperationName   = "write-object"
	looseObjectStrayFileLogText   = "a temporary object file was not removed"
	looseObjectTemporaryPrefix    = "tmp_obj_"
	looseObjectTemporaryNameRadix = 36
	// looseObjectTemporaryMaximumAttempts bounds the search for a free
	// temporary name, and the folders created again after a concurrent
	// `git gc` removed them as empty.
	looseObjectTemporaryMaximumAttempts = 100
	looseObjectFolderNameLength         = 2
	// looseObjectPackFolderName is the folder of a store that holds its packs.
	looseObjectPackFolderName = "pack"
	// looseObjectMaximumBytes bounds one object written here. A larger one
	// is left to git, and is also more than the batch reader reads back.
	looseObjectMaximumBytes = transportTreeReadMaximumBytes
	looseObjectWriteBuffer  = 32 << 10
	// looseObjectSyncedWriteWorkers bounds the objects and folders a synced
	// write writes and flushes at once: each waits for the disk, so they
	// overlap. An unsynced write costs no wait and writes one at a time.
	looseObjectSyncedWriteWorkers = 8
	// looseObjectNoTemporaryName is a temporary file there is not, or not
	// any more.
	looseObjectNoTemporaryName = ""
	// The modes git creates an object file and a fan-out folder with; the
	// process umask applies to both, as it does to git's.
	looseObjectFileMode   os.FileMode = 0o444
	looseObjectFolderMode os.FileMode = 0o777

	looseObjectPlainNameMaximumBytes = 255
	looseObjectHiddenNamePrefix      = "."
	looseObjectPlainNameCharacters   = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_."
	looseObjectPlainNameRestText     = ""
	looseObjectUnknownTypeName       = ""
	// looseObjectHeaderReadBytes is more than a loose object's header can
	// take: a type, a size and their separators.
	looseObjectHeaderReadBytes  = 64
	looseObjectHeaderTerminator = 0
	looseObjectHeaderSeparator  = " "

	looseObjectFormatErrorFormat     = "%w: the message is in %s and the store in %s"
	looseObjectSizeErrorFormat       = "%w: the %s object %s is %d bytes, at most %d are written here"
	looseObjectEntryErrorFormat      = "%w: git checks the tree entry %q with mode %s by rules of its own"
	looseObjectLookupErrorFormat     = "%w: the objects the message names could not be looked up: %w"
	looseObjectReferenceErrorFormat  = "%w: the store does not hold %s as a %s"
	looseObjectOwnKindErrorFormat    = "%w: the tree entry %q needs a %s, and the message's own object %s is a %s"
	looseObjectPackedErrorFormat     = "%w: the store already holds %s outside its loose objects"
	looseObjectRenewalErrorFormat    = "%w: the time of the loose object %s could not be renewed: %w"
	looseObjectWriteErrorFormat      = "gitx: writing the %s object %s into %s: %w"
	looseObjectTemporaryNameError    = "no free temporary name for the object"
	looseObjectSyncErrorFormat       = "gitx: syncing %s: %w"
	looseObjectUnreadableErrorFormat = "%w: the loose object file %s does not hold the object: %w"
	looseObjectContentMismatchText   = "its content differs"
	looseObjectTrailingContentText   = "it holds more than the object"
	looseObjectTrailingBytesText     = "it holds bytes after its compressed stream"

	looseObjectLogObjectField   = "object"
	looseObjectLogReasonField   = "reason"
	looseObjectLogFileModeField = "mode"
	looseObjectUnheldFileText   = "a loose object file in this node's cache did not hold its object; the object is written again"
	looseObjectUnheldKeptText   = "a loose object name in this node's cache is no regular file; the write is left to git"
	looseObjectUnheldFailedText = "a loose object file in this node's cache that did not hold its object could not be written again"
	// looseObjectUnflushed is a write of one object that is not flushed to
	// disk, as every object of an unsynced write.
	looseObjectUnflushed = false
)

// heldObjects is what the store holds under the names of a write's objects
// when the write starts.
type heldObjects struct {
	// isHeld marks each object the store holds already.
	isHeld []bool
	// unheld is, for a regular file in a dispensable cache that is not the
	// whole object of its name, why it is not: the write replaces it.
	unheld map[int]error
}

// looseObjectUnheldError is a loose object file that does not hold the
// object of its name, and what was found wrong with it.
type looseObjectUnheldError struct {
	path  string
	cause error
}

func (e looseObjectUnheldError) Error() string {
	return fmt.Errorf(looseObjectUnreadableErrorFormat, errObjectWriteLeftToGit, e.path, e.cause).Error()
}

func (e looseObjectUnheldError) Unwrap() []error {
	return []error{errObjectWriteLeftToGit, e.cause}
}

// objectTypesReadable answers the type of each object a store holds, and
// transportAbsentObjectText for one it does not hold.
type objectTypesReadable interface {
	readObjectTypes(ctx context.Context, oids []string) ([]string, error)
}

type looseObjectWriterOptions struct {
	store   looseObjectStore
	objects objectTypesReadable
	log     zerolog.Logger
	// isDispensable marks a node's own cache (LocalGitx.MarkDispensableCache).
	isDispensable bool
}

// looseObjectWriter writes message objects as loose object files, the way git
// does: a read-only temporary file in the object's own folder, linked to its
// final name when it is complete. A process that ends in between leaves a
// `tmp_obj_` file, which git ignores and `git gc` removes. It holds nothing
// between two writes.
//
// The check of the objects a message names proves that the store's shared
// reader answered for them just before the write. That reader lives longer
// than one unpack-objects and keeps the packs it has open, so it can still
// answer for an object that a concurrent `git gc --prune=now` has removed.
type looseObjectWriter struct {
	store   looseObjectStore
	objects objectTypesReadable
	log     zerolog.Logger
	// isDispensable replaces a loose file that does not hold its object, as
	// a node's own cache may; any other store leaves it to git.
	isDispensable bool
	// flush syncs one open file or folder to disk.
	flush func(*os.File) error
}

func newLooseObjectWriter(options looseObjectWriterOptions) *looseObjectWriter {
	return &looseObjectWriter{store: options.store, objects: options.objects, log: options.log,
		isDispensable: options.isDispensable, flush: (*os.File).Sync}
}

// objectReference is an object a message names and the type it must have.
type objectReference struct {
	oid        string
	objectType string
}

// writeObjects checks the whole message before it writes any of it.
func (w *looseObjectWriter) writeObjects(ctx context.Context, request transportObjectWrite) error {
	if err := w.checkObjects(request); err != nil {
		return err
	}
	held, err := w.findHeldObjects(ctx, request)
	if err != nil {
		w.replaceUnheldFiles(ctx, request, held)
		return err
	}
	if request.isSynced {
		return w.writeSyncedObjects(ctx, request, held)
	}
	compressor, err := zlib.NewWriterLevel(io.Discard, zlib.BestSpeed)
	if err != nil {
		return err
	}
	for index, object := range request.objects {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf(looseObjectWriteErrorFormat, object.kind, object.oid, w.store.directory, err)
		}
		started := time.Now()
		if !held.isHeld[index] {
			if err := w.writeObject(object, compressor, held.unheld[index]); err != nil {
				return &looseObjectWriteError{err: fmt.Errorf(looseObjectWriteErrorFormat, object.kind, object.oid,
					w.store.directory, err)}
			}
		}
		w.logObjectWritten(request, index, held.isHeld[index], time.Since(started))
	}
	return nil
}

// replaceUnheldFiles writes again the unheld files a write found before the
// write is left to git, which keeps such a file and fails over it. Each one
// is the object the write brings under its own name, so it depends on
// nothing else of the write, and git then finds it whole.
func (w *looseObjectWriter) replaceUnheldFiles(ctx context.Context, request transportObjectWrite, held heldObjects) {
	if len(held.unheld) == 0 || ctx.Err() != nil {
		return
	}
	compressor, err := zlib.NewWriterLevel(io.Discard, zlib.BestSpeed)
	if err != nil {
		if log := gitLogger(w.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(looseObjectUnheldFailedText,
				logger.Err(err),
			)
		}
		return
	}
	for _, index := range slices.Sorted(maps.Keys(held.unheld)) {
		object := request.objects[index]
		path := w.formatObjectPath(object.oid)
		temporary, err := w.prepareObject(object, compressor, request.isSynced)
		if err == nil {
			err = w.publishPrepared(object, temporary, held.unheld[index])
		}
		if err == nil && request.isSynced {
			err = w.syncPath(filepath.Dir(path))
		}
		if err != nil {
			if log := gitLogger(w.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
				log.Debug(looseObjectUnheldFailedText,
					logger.Err(err),
					logger.Str(looseObjectLogObjectField, object.oid),
					logger.Str(looseObjectLogFileField, path),
				)
			}
		}
	}
}

// writeSyncedObjects writes a synced write in three passes. Each object goes
// to a temporary file of its own, which is flushed to disk; the files are
// written at once, as none of them is seen by anybody. Then every object
// gets its name, layer by layer, so that no name appears before the objects
// it names. Then the folders that hold the names are flushed, and the store
// last. So every object is on disk before its name is, as when each one is
// written and flushed in turn, while the write waits for the disk a few
// times rather than once for each object.
func (w *looseObjectWriter) writeSyncedObjects(ctx context.Context, request transportObjectWrite, held heldObjects) error {
	compressors := make([]*zlib.Writer, looseObjectSyncedWriteWorkers)
	for index := range compressors {
		compressor, err := zlib.NewWriterLevel(io.Discard, zlib.BestSpeed)
		if err != nil {
			return err
		}
		compressors[index] = compressor
	}
	temporaries := make([]string, len(request.objects))
	tooks := make([]time.Duration, len(request.objects))
	errs := make([]error, len(request.objects))
	defer func() {
		for _, temporary := range temporaries {
			if temporary != looseObjectNoTemporaryName {
				w.removeTemporary(temporary)
			}
		}
	}()
	runLooseObjectWorkers(len(request.objects), looseObjectSyncedWriteWorkers, func(worker, index int) {
		started := time.Now()
		object := request.objects[index]
		if err := ctx.Err(); err != nil {
			errs[index] = err
			return
		}
		if held.isHeld[index] {
			// A held file may be one an earlier copy wrote and never synced.
			errs[index] = w.syncPath(w.formatObjectPath(object.oid))
		} else {
			temporaries[index], errs[index] = w.prepareObject(object, compressors[worker], request.isSynced)
		}
		tooks[index] = time.Since(started)
	})
	for index, object := range request.objects {
		if errs[index] != nil {
			return &looseObjectWriteError{err: fmt.Errorf(looseObjectWriteErrorFormat, object.kind, object.oid,
				w.store.directory, errs[index])}
		}
	}
	folders := make(map[string]bool)
	for _, layer := range request.formatLayers() {
		runLooseObjectWorkers(layer.end-layer.start, looseObjectSyncedWriteWorkers, func(_, offset int) {
			index := layer.start + offset
			if held.isHeld[index] {
				return
			}
			started := time.Now()
			errs[index] = w.publishPrepared(request.objects[index], temporaries[index], held.unheld[index])
			temporaries[index] = looseObjectNoTemporaryName
			tooks[index] += time.Since(started)
		})
		for index := layer.start; index < layer.end; index++ {
			object := request.objects[index]
			if errs[index] != nil {
				return &looseObjectWriteError{err: fmt.Errorf(looseObjectWriteErrorFormat, object.kind, object.oid,
					w.store.directory, errs[index])}
			}
			folders[filepath.Dir(w.formatObjectPath(object.oid))] = true
			w.logObjectWritten(request, index, held.isHeld[index], tooks[index])
		}
	}
	// The folders hold the new names; the store holds any new folder, so it
	// is synced after them.
	synced := slices.Sorted(maps.Keys(folders))
	folderErrs := make([]error, len(synced))
	runLooseObjectWorkers(len(synced), looseObjectSyncedWriteWorkers, func(_, index int) {
		folderErrs[index] = w.syncPath(synced[index])
	})
	for index, folder := range synced {
		if folderErrs[index] != nil {
			return &looseObjectWriteError{err: fmt.Errorf(looseObjectSyncErrorFormat, folder, folderErrs[index])}
		}
	}
	if err := w.syncPath(w.store.directory); err != nil {
		return &looseObjectWriteError{err: fmt.Errorf(looseObjectSyncErrorFormat, w.store.directory, err)}
	}
	return nil
}

// logObjectWritten is the trace line of one object of a write.
func (w *looseObjectWriter) logObjectWritten(request transportObjectWrite, index int, isHeld bool, took time.Duration) {
	object := request.objects[index]
	if log := gitLogger(w.log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
		log.Trace(looseObjectWrittenMessage,
			logger.Strs(looseObjectLogArgumentsField, []string{looseObjectLogOperationName, object.kind, object.oid, transportMessagePrefix + request.kind}),
			logger.Duration(looseObjectLogDurationField, took),
			logger.Int(looseObjectLogBytesField, len(object.content)),
			logger.Bool(looseObjectLogExistingField, isHeld),
			logger.Bool(looseObjectLogSyncedField, request.isSynced),
		)
	}
}

// looseObjectLayer is the objects of one layer of a write: [start, end).
type looseObjectLayer struct {
	start int
	end   int
}

// formatLayers answers the request's layers, and one layer per object when
// it states none.
func (r transportObjectWrite) formatLayers() []looseObjectLayer {
	var layers []looseObjectLayer
	if len(r.layerEnds) == 0 {
		for index := range r.objects {
			layers = append(layers, looseObjectLayer{start: index, end: index + 1})
		}
		return layers
	}
	start := 0
	for _, end := range r.layerEnds {
		if end > start {
			layers = append(layers, looseObjectLayer{start: start, end: end})
		}
		start = end
	}
	return layers
}

// runLooseObjectWorkers calls do for every index below count on at most
// workers goroutines, each with its own worker number, and returns when all
// calls have.
func runLooseObjectWorkers(count, workers int, do func(worker, index int)) {
	if workers <= 1 || count <= 1 {
		for index := range count {
			do(0, index)
		}
		return
	}
	indexes := make(chan int)
	var group sync.WaitGroup
	for worker := range min(workers, count) {
		group.Go(func() {
			for index := range indexes {
				do(worker, index)
			}
		})
	}
	for index := range count {
		indexes <- index
	}
	close(indexes)
	group.Wait()
}

// syncPath syncs a file or a folder to disk, as git's fsync method does: on
// macOS Go's Sync is a full flush, as git's is there.
func (w *looseObjectWriter) syncPath(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(w.flush(file), file.Close())
}

// checkObjects declines what `unpack-objects --strict` judges by rules that
// are not repeated here. A copy is not written with --strict by the
// transport either, so its entry names are not judged.
func (w *looseObjectWriter) checkObjects(request transportObjectWrite) error {
	if request.format != w.store.format {
		return fmt.Errorf(looseObjectFormatErrorFormat, errObjectWriteLeftToGit, request.format, w.store.format)
	}
	for _, object := range request.objects {
		if len(object.content) > looseObjectMaximumBytes {
			return fmt.Errorf(looseObjectSizeErrorFormat, errObjectWriteLeftToGit, object.kind, object.oid,
				len(object.content), looseObjectMaximumBytes)
		}
	}
	for _, entry := range request.entries {
		if !request.isCopy && !isPlainEntryName(entry.Name) {
			return fmt.Errorf(looseObjectEntryErrorFormat, errObjectWriteLeftToGit, entry.Name, entry.Mode)
		}
	}
	return nil
}

// findPlainEntryType is the object type a tree entry of this mode names. A
// gitlink has none in this store, and some releases of git read the target of
// a symbolic link in their strict check, so both are left to git.
func findPlainEntryType(mode string) (string, bool) {
	switch canonicalizeTreeMode(mode) {
	case transportTreeDirectoryMode:
		return transportTreeObjectTypeName, true
	case transportTreeRegularFileMode, transportTreeExecutableFileMode:
		return transportBlobObjectTypeName, true
	}
	return looseObjectUnknownTypeName, false
}

// isPlainEntryName reports whether a name is outside every rule git's strict
// check has for names: it is not hidden, so it is no spelling of .git,
// .gitmodules or a dot folder, and it holds no byte a file system folds or
// expands, such as `~`, a backslash or a non-ASCII character.
func isPlainEntryName(name string) bool {
	return len(name) <= looseObjectPlainNameMaximumBytes && !strings.HasPrefix(name, looseObjectHiddenNamePrefix) &&
		strings.Trim(name, looseObjectPlainNameCharacters) == looseObjectPlainNameRestText
}

// findHeldObjects answers which of the message's objects the store holds
// already, after it verified that the store holds every object they name.
//
// A loose file answers both questions without the reader: a held loose object
// is read back whole, compared with the object and renewed in place, and a
// named one's type is in its own header. The reader is asked only about the
// rest, so an object is streamed through it only when it is held outside the
// loose objects. A loose file that does not hold its object, such as the
// empty or cut file an unsynced write leaves after a power loss, leaves the
// write to git, which neither trusts nor replaces it. A node's own cache is
// the exception: it is dispensable, so such a file there, when it is a
// regular file, is replaced by the object the write brings. There every loose
// file of the write is looked at before the write is declined, so the unheld
// files it answers can be replaced before git is asked; elsewhere the first
// decline ends the look.
func (w *looseObjectWriter) findHeldObjects(ctx context.Context, request transportObjectWrite) (heldObjects, error) {
	held := heldObjects{isHeld: make([]bool, len(request.objects)), unheld: make(map[int]error)}
	references, err := collectObjectReferences(request)
	if err != nil {
		return held, err
	}
	var asked []string
	var askedOwn []int
	var declined error
	renewalErrors := make(map[int]error)
	for index, object := range request.objects {
		// Git renews the time of an object it is asked to write again, so
		// that a collection does not expire it. A pack is renewed by git.
		path := w.formatObjectPath(object.oid)
		err := verifyLooseObject(path, object)
		if err == nil {
			err = fsx.SetModificationTime(path, time.Now())
		}
		if err == nil {
			held.isHeld[index] = true
			continue
		}
		var unheld looseObjectUnheldError
		if errors.As(err, &unheld) && w.isUnheldFileReplaceable(path, object.oid) {
			// The object is written loose again, whatever else holds it,
			// so the reader is not asked about it.
			held.unheld[index] = unheld.cause
			continue
		}
		if errors.Is(err, errObjectWriteLeftToGit) {
			// Only a cache replaces unheld files, so only a cache reads on.
			if !w.isDispensable {
				return held, err
			}
			declined = cmp.Or(declined, err)
			continue
		}
		if !errors.Is(err, fs.ErrNotExist) {
			renewalErrors[index] = err
		}
		asked, askedOwn = append(asked, object.oid), append(askedOwn, index)
	}
	if declined != nil {
		return held, declined
	}
	var askedReferences []objectReference
	for _, reference := range references {
		objectType, isLoose := w.readLooseObjectType(reference.oid)
		if !isLoose {
			asked, askedReferences = append(asked, reference.oid), append(askedReferences, reference)
			continue
		}
		if objectType != reference.objectType {
			return held, fmt.Errorf(looseObjectReferenceErrorFormat, errObjectWriteLeftToGit, reference.oid, reference.objectType)
		}
	}
	if len(asked) == 0 {
		return held, nil
	}
	types, err := w.objects.readObjectTypes(ctx, asked)
	if err != nil {
		return held, fmt.Errorf(looseObjectLookupErrorFormat, errObjectWriteLeftToGit, err)
	}
	own, named := types[:len(askedOwn)], types[len(askedOwn):]
	for index, reference := range askedReferences {
		if named[index] != reference.objectType {
			return held, fmt.Errorf(looseObjectReferenceErrorFormat, errObjectWriteLeftToGit, reference.oid, reference.objectType)
		}
	}
	for index, objectType := range own {
		if objectType == transportAbsentObjectText {
			continue
		}
		object := request.objects[askedOwn[index]]
		if err := renewalErrors[askedOwn[index]]; err != nil {
			return held, fmt.Errorf(looseObjectRenewalErrorFormat, errObjectWriteLeftToGit, object.oid, err)
		}
		// Another write to the same store can land the loose file between
		// the look at the file and the lookup, so the file is read again
		// before the object is judged to be in a pack.
		isLoose, err := w.isLooseNow(object)
		if err != nil {
			return held, err
		}
		if !isLoose {
			return held, fmt.Errorf(looseObjectPackedErrorFormat, errObjectWriteLeftToGit, object.oid)
		}
		held.isHeld[askedOwn[index]] = true
	}
	return held, nil
}

// isUnheldFileReplaceable reports whether a loose object file found not to
// hold its object may be replaced: only in a dispensable cache, and only a
// regular file. A name that is a folder or a link is kept, and said so at
// debug, since git fails over it for good.
func (w *looseObjectWriter) isUnheldFileReplaceable(path, oid string) bool {
	if !w.isDispensable {
		return false
	}
	info, err := os.Lstat(path)
	if err == nil && info.Mode().IsRegular() {
		return true
	}
	if log := gitLogger(w.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
		detail := logger.Err(err)
		if err == nil {
			detail = logger.Stringer(looseObjectLogFileModeField, info.Mode())
		}
		log.Debug(looseObjectUnheldKeptText,
			logger.Str(looseObjectLogObjectField, oid), logger.Str(looseObjectLogFileField, path), detail)
	}
	return false
}

// isLooseNow reads an object's loose file again once the store said it holds
// the object: true when the file is whole, false when there is none.
func (w *looseObjectWriter) isLooseNow(object transportObject) (bool, error) {
	path := w.formatObjectPath(object.oid)
	err := verifyLooseObject(path, object)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err == nil {
		err = fsx.SetModificationTime(path, time.Now())
	}
	if errors.Is(err, errObjectWriteLeftToGit) {
		return false, err
	}
	if err != nil {
		return false, fmt.Errorf(looseObjectRenewalErrorFormat, errObjectWriteLeftToGit, object.oid, err)
	}
	return true, nil
}

// readLooseObjectType answers the type a loose object file states in its
// header, as git reads it, or isLoose false when there is no such file or it
// cannot be read, which the reader then answers.
func (w *looseObjectWriter) readLooseObjectType(oid string) (string, bool) {
	if !transportOID(oid) {
		return looseObjectUnknownTypeName, false
	}
	file, err := os.Open(w.formatObjectPath(oid))
	if err != nil {
		return looseObjectUnknownTypeName, false
	}
	defer func() { _ = file.Close() }()
	inflated, err := zlib.NewReader(file)
	if err != nil {
		return looseObjectUnknownTypeName, false
	}
	defer func() { _ = inflated.Close() }()
	header, err := bufio.NewReaderSize(inflated, looseObjectHeaderReadBytes).ReadSlice(looseObjectHeaderTerminator)
	if err != nil {
		return looseObjectUnknownTypeName, false
	}
	objectType, _, isHeader := strings.Cut(string(header), looseObjectHeaderSeparator)
	return objectType, isHeader
}

// holdsReadableCommit reports whether the store holds oid as a commit it can
// read: a loose file that inflates whole and hashes to its name, or else an
// object the store's reader types as a commit. A ref can name an object its
// store lost, as a power loss after an unsynced write leaves it.
func (w *looseObjectWriter) holdsReadableCommit(ctx context.Context, oid string) bool {
	if !transportOID(oid) {
		return false
	}
	file, err := os.Open(w.formatObjectPath(oid))
	if err == nil {
		defer func() { _ = file.Close() }()
		return isLooseObjectWhole(file, oid, w.store.format, transportCommitObjectTypeName)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	types, err := w.objects.readObjectTypes(ctx, []string{oid})
	return err == nil && len(types) == 1 && types[0] == transportCommitObjectTypeName
}

// holdsLooseCommit reports whether the store holds oid as a loose commit
// file that inflates whole and hashes to its name. The reader is not asked.
func (w *looseObjectWriter) holdsLooseCommit(oid string) bool {
	if !transportOID(oid) {
		return false
	}
	file, err := os.Open(w.formatObjectPath(oid))
	if err != nil {
		return false
	}
	defer func() { _ = file.Close() }()
	return isLooseObjectWhole(file, oid, w.store.format, transportCommitObjectTypeName)
}

// isLooseObjectWhole reports whether a loose object file inflates whole into
// an object of the given type that hashes to oid, as the cache's check reads
// it (readLooseFile). The file's size is not asked for: it only lets a cut
// file be judged before it is read, and this check reads one small commit.
func isLooseObjectWhole(file io.Reader, oid, format, objectType string) bool {
	object, err := readLooseFile(file, format, looseFileSizeUnknown)
	return err == nil && object.kind == objectType && object.oid == oid
}

// collectObjectReferences is every object the message names and does not
// bring itself. An entry whose mode names no plain type, or another type than
// the message's own object has, is declined.
func collectObjectReferences(request transportObjectWrite) ([]objectReference, error) {
	var references []objectReference
	for _, entry := range request.entries {
		objectType, isPlain := findPlainEntryType(entry.Mode)
		if !isPlain {
			return nil, fmt.Errorf(looseObjectEntryErrorFormat, errObjectWriteLeftToGit, entry.Name, entry.Mode)
		}
		own := slices.IndexFunc(request.objects, func(object transportObject) bool { return object.oid == entry.OID })
		if own < 0 {
			references = append(references, objectReference{oid: entry.OID, objectType: objectType})
			continue
		}
		if kind := request.objects[own].kind; kind != objectType {
			return nil, fmt.Errorf(looseObjectOwnKindErrorFormat, errObjectWriteLeftToGit, entry.Name, objectType, entry.OID, kind)
		}
	}
	for _, tree := range request.trees {
		reference, err := findOwnOrReference(request, tree, tree, transportTreeObjectTypeName)
		if err != nil {
			return nil, err
		}
		references = append(references, reference...)
	}
	for _, parent := range request.parents {
		reference, err := findOwnOrReference(request, parent, parent, transportCommitObjectTypeName)
		if err != nil {
			return nil, err
		}
		references = append(references, reference...)
	}
	return references, nil
}

// findOwnOrReference checks a commit's tree or parent the message brings
// itself, or answers it as a reference the store has to hold.
func findOwnOrReference(request transportObjectWrite, name, oid, objectType string) ([]objectReference, error) {
	own := slices.IndexFunc(request.objects, func(object transportObject) bool { return object.oid == oid })
	if own < 0 {
		return []objectReference{{oid: oid, objectType: objectType}}, nil
	}
	if kind := request.objects[own].kind; kind != objectType {
		return nil, fmt.Errorf(looseObjectOwnKindErrorFormat, errObjectWriteLeftToGit, name, objectType, oid, kind)
	}
	return nil, nil
}

// objectFolder is the store's object folder.
func (w *looseObjectWriter) objectFolder() string {
	return w.store.directory
}

func (w *looseObjectWriter) formatObjectPath(oid string) string {
	return filepath.Join(w.store.directory, oid[:looseObjectFolderNameLength], oid[looseObjectFolderNameLength:])
}

// verifyLooseObject reads a loose object file back whole and answers nil
// when it holds the object, fs.ErrNotExist when there is no file, and
// errObjectWriteLeftToGit when the file holds anything else, cannot be
// inflated, or has bytes after its compressed stream. The content is
// compared byte for byte, which also proves the name, since the name is the
// hash of the content.
func verifyLooseObject(path string, object transportObject) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	unreadable := func(cause error) error {
		return looseObjectUnheldError{path: path, cause: cause}
	}
	compressed := bufio.NewReaderSize(file, looseObjectWriteBuffer)
	inflated, err := zlib.NewReader(compressed)
	if err != nil {
		return unreadable(err)
	}
	defer func() { _ = inflated.Close() }()
	header := fmt.Appendf(nil, transportObjectHeaderFormat, object.kind, len(object.content))
	for _, expected := range [][]byte{header, object.content} {
		if err := readExpected(inflated, expected); err != nil {
			return unreadable(err)
		}
	}
	// Reading to the end also checks zlib's trailing checksum.
	extra, err := io.ReadFull(inflated, make([]byte, 1))
	switch {
	case extra > 0:
		return unreadable(errors.New(looseObjectTrailingContentText))
	case !errors.Is(err, io.EOF):
		return unreadable(err)
	}
	if !isStreamEnd(compressed) {
		return unreadable(errors.New(looseObjectTrailingBytesText))
	}
	return nil
}

// isStreamEnd reports whether a loose object file ends where its zlib stream
// ended, as git requires: it refuses a file with bytes after the stream as
// "garbage at end of loose object". zlib reads a buffered file byte by byte,
// so the buffer stands right after the stream's checksum.
func isStreamEnd(compressed *bufio.Reader) bool {
	_, err := compressed.ReadByte()
	return errors.Is(err, io.EOF)
}

// readExpected reads as many bytes as expected holds and answers an error
// when they differ.
func readExpected(actual io.Reader, expected []byte) error {
	buffer := make([]byte, min(len(expected), looseObjectWriteBuffer))
	for len(expected) > 0 {
		count := min(len(expected), len(buffer))
		if _, err := io.ReadFull(actual, buffer[:count]); err != nil {
			return err
		}
		if !bytes.Equal(buffer[:count], expected[:count]) {
			return errors.New(looseObjectContentMismatchText)
		}
		expected = expected[count:]
	}
	return nil
}

// writeObject stores one object of an unsynced write that the store does not
// hold. Another writer of the same object may finish first: its file stays,
// and it must hold the object, or the write is left to git.
func (w *looseObjectWriter) writeObject(object transportObject, compressor *zlib.Writer, unheld error) error {
	temporary, err := w.prepareObject(object, compressor, looseObjectUnflushed)
	if err != nil {
		return err
	}
	return w.publishPrepared(object, temporary, unheld)
}

// prepareObject writes one object to a new temporary file beside its final
// name, flushed to disk when isSynced, and answers the file's name. A file
// it could not complete is removed.
func (w *looseObjectWriter) prepareObject(object transportObject, compressor *zlib.Writer, isSynced bool) (string, error) {
	temporary, err := createTemporaryObject(filepath.Dir(w.formatObjectPath(object.oid)))
	if err != nil {
		return looseObjectNoTemporaryName, err
	}
	err = writeObjectContent(temporary, object, compressor)
	if err == nil && isSynced {
		err = w.flush(temporary)
	}
	if err = errors.Join(err, temporary.Close()); err != nil {
		w.removeTemporary(temporary.Name())
		return looseObjectNoTemporaryName, err
	}
	return temporary.Name(), nil
}

// publishPrepared gives a prepared temporary file the object's name. Another
// writer of the same object may finish first: its file stays, and it must
// hold the object, or the write is left to git. A file found not to hold the
// object, unheld being why, is replaced in one rename, so the name never
// stands empty, and the replacement is reported once it is done; a file a
// concurrent writer put there meanwhile holds the same object.
func (w *looseObjectWriter) publishPrepared(object transportObject, temporary string, unheld error) error {
	path := w.formatObjectPath(object.oid)
	if unheld != nil {
		err := os.Rename(temporary, path)
		w.removeTemporary(temporary)
		if err == nil {
			if log := gitLogger(w.log, logger.LevelWarn); log.IsEnabled(logger.LevelWarn) {
				log.Warn(looseObjectUnheldFileText,
					logger.Str(looseObjectLogObjectField, object.oid),
					logger.Str(looseObjectLogFileField, path),
					logger.Str(looseObjectLogReasonField, unheld.Error()),
				)
			}
		}
		return err
	}
	isExisting, err := publishObject(temporary, path)
	if err == nil && isExisting {
		err = verifyLooseObject(path, object)
	}
	// Gone already after a rename; still there after a link or a failure.
	w.removeTemporary(temporary)
	return err
}

// removeTemporary removes a temporary object file that is still there.
func (w *looseObjectWriter) removeTemporary(temporary string) {
	if err := os.Remove(temporary); err != nil && !errors.Is(err, fs.ErrNotExist) {
		if log := gitLogger(w.log, logger.LevelWarn); log.IsEnabled(logger.LevelWarn) {
			log.Warn(looseObjectStrayFileLogText,
				logger.Err(err),
				logger.Str(looseObjectLogFileField, temporary),
			)
		}
	}
}

// createTemporaryObject opens a new read-only file beside the object's final
// name, and creates the fan-out folder when it is missing. The object
// directory itself is never created: a store that is gone is a failure.
func createTemporaryObject(folder string) (*os.File, error) {
	for range looseObjectTemporaryMaximumAttempts {
		name := looseObjectTemporaryPrefix + strconv.FormatUint(rand.Uint64(), looseObjectTemporaryNameRadix)
		file, err := os.OpenFile(filepath.Join(folder, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, looseObjectFileMode)
		if err == nil {
			return file, nil
		}
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		if err := os.Mkdir(folder, looseObjectFolderMode); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
	}
	return nil, errors.New(looseObjectTemporaryNameError)
}

func writeObjectContent(file io.Writer, object transportObject, compressor *zlib.Writer) error {
	buffered := bufio.NewWriterSize(file, looseObjectWriteBuffer)
	compressor.Reset(buffered)
	if _, err := fmt.Fprintf(compressor, transportObjectHeaderFormat, object.kind, len(object.content)); err != nil {
		return err
	}
	if _, err := compressor.Write(object.content); err != nil {
		return err
	}
	if err := compressor.Close(); err != nil {
		return err
	}
	return buffered.Flush()
}

// publishObject gives a complete temporary file its final name, and answers
// whether a file had that name already, which it keeps. A link never replaces
// a file that is there. A file system without links gets a rename, as it does
// from git.
func publishObject(temporary, path string) (bool, error) {
	err := os.Link(temporary, path)
	if err == nil {
		return false, nil
	}
	if errors.Is(err, fs.ErrExist) {
		return true, nil
	}
	return renameNewObject(temporary, path)
}

// renameNewObject renames a complete temporary file unless the final name is
// taken. A file that takes the name between the check and the rename is
// replaced: the name is the hash of the content, so both hold the same object.
func renameNewObject(temporary, path string) (bool, error) {
	if _, err := os.Lstat(path); err == nil {
		return true, nil
	}
	return false, os.Rename(temporary, path)
}
