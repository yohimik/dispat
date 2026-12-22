// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"bufio"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog"

	"github.com/yohimik/dispat/services/dispat/internal/fsx"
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
	// looseObjectMaximumBytes bounds one object written here. A larger one
	// is left to git, and is also more than the batch reader reads back.
	looseObjectMaximumBytes = transportTreeReadMaximumBytes
	looseObjectWriteBuffer  = 32 << 10
	// The modes git creates an object file and a fan-out folder with; the
	// process umask applies to both, as it does to git's.
	looseObjectFileMode   os.FileMode = 0o444
	looseObjectFolderMode os.FileMode = 0o777

	looseObjectPlainNameMaximumBytes = 255
	looseObjectHiddenNamePrefix      = "."
	looseObjectPlainNameCharacters   = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_."
	looseObjectPlainNameRestText     = ""
	looseObjectUnknownTypeName       = ""

	looseObjectFormatErrorFormat    = "%w: the message is in %s and the store in %s"
	looseObjectSizeErrorFormat      = "%w: the %s object %s is %d bytes, at most %d are written here"
	looseObjectEntryErrorFormat     = "%w: git checks the tree entry %q with mode %s by rules of its own"
	looseObjectLookupErrorFormat    = "%w: the objects the message names could not be looked up: %w"
	looseObjectReferenceErrorFormat = "%w: the store does not hold %s as a %s"
	looseObjectOwnKindErrorFormat   = "%w: the tree entry %q needs a %s, and the message's own object %s is a %s"
	looseObjectPackedErrorFormat    = "%w: the store already holds %s outside its loose objects"
	looseObjectRenewalErrorFormat   = "%w: the time of the loose object %s could not be renewed: %w"
	looseObjectWriteErrorFormat     = "gitx: writing the %s object %s into %s: %w"
	looseObjectTemporaryNameError   = "no free temporary name for the object"
)

// objectTypesReadable answers the type of each object a store holds, and
// transportAbsentObjectText for one it does not hold.
type objectTypesReadable interface {
	readObjectTypes(ctx context.Context, oids []string) ([]string, error)
}

type looseObjectWriterOptions struct {
	store   looseObjectStore
	objects objectTypesReadable
	log     zerolog.Logger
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
}

func newLooseObjectWriter(options looseObjectWriterOptions) *looseObjectWriter {
	return &looseObjectWriter{store: options.store, objects: options.objects, log: options.log}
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
		return err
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
		if !held[index] {
			if err := w.writeObject(object, compressor); err != nil {
				return fmt.Errorf(looseObjectWriteErrorFormat, object.kind, object.oid, w.store.directory, err)
			}
		}
		w.log.Trace().
			Strs(looseObjectLogArgumentsField, []string{looseObjectLogOperationName, object.kind, object.oid, transportMessagePrefix + request.kind}).
			Dur(looseObjectLogDurationField, time.Since(started)).Int(looseObjectLogBytesField, len(object.content)).
			Bool(looseObjectLogExistingField, held[index]).Msg(looseObjectWrittenMessage)
	}
	return nil
}

// checkObjects declines what `unpack-objects --strict` judges by rules that
// are not repeated here.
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
		if !isPlainEntryName(entry.Name) {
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
func (w *looseObjectWriter) findHeldObjects(ctx context.Context, request transportObjectWrite) ([]bool, error) {
	references, err := collectObjectReferences(request)
	if err != nil {
		return nil, err
	}
	oids := make([]string, 0, len(request.objects)+len(references))
	for _, object := range request.objects {
		oids = append(oids, object.oid)
	}
	for _, reference := range references {
		oids = append(oids, reference.oid)
	}
	types, err := w.objects.readObjectTypes(ctx, oids)
	if err != nil {
		return nil, fmt.Errorf(looseObjectLookupErrorFormat, errObjectWriteLeftToGit, err)
	}
	own, named := types[:len(request.objects)], types[len(request.objects):]
	for index, reference := range references {
		if named[index] != reference.objectType {
			return nil, fmt.Errorf(looseObjectReferenceErrorFormat, errObjectWriteLeftToGit, reference.oid, reference.objectType)
		}
	}
	held := make([]bool, len(own))
	for index, objectType := range own {
		if objectType == transportAbsentObjectText {
			continue
		}
		// Git renews the time of an object it is asked to write again, so
		// that a collection does not expire it. A pack is renewed by git.
		err := fsx.SetModificationTime(w.formatObjectPath(request.objects[index].oid), time.Now())
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf(looseObjectPackedErrorFormat, errObjectWriteLeftToGit, request.objects[index].oid)
		}
		if err != nil {
			return nil, fmt.Errorf(looseObjectRenewalErrorFormat, errObjectWriteLeftToGit, request.objects[index].oid, err)
		}
		held[index] = true
	}
	return held, nil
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
	for _, parent := range request.parents {
		references = append(references, objectReference{oid: parent, objectType: transportCommitObjectTypeName})
	}
	return references, nil
}

func (w *looseObjectWriter) formatObjectPath(oid string) string {
	return filepath.Join(w.store.directory, oid[:looseObjectFolderNameLength], oid[looseObjectFolderNameLength:])
}

// writeObject stores one object the store does not hold. Another writer of
// the same object may finish first: its file has the same content and stays.
func (w *looseObjectWriter) writeObject(object transportObject, compressor *zlib.Writer) error {
	path := w.formatObjectPath(object.oid)
	temporary, err := createTemporaryObject(filepath.Dir(path))
	if err != nil {
		return err
	}
	err = errors.Join(writeObjectContent(temporary, object, compressor), temporary.Close())
	if err == nil {
		err = publishObject(temporary.Name(), path)
	}
	// Gone already after a rename; still there after a link or a failure.
	if removeErr := os.Remove(temporary.Name()); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
		w.log.Warn().Err(removeErr).Str(looseObjectLogFileField, temporary.Name()).Msg(looseObjectStrayFileLogText)
	}
	return err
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

// publishObject gives a complete temporary file its final name. A link never
// replaces a file that is there. A file system without links gets a rename, as
// it does from git.
func publishObject(temporary, path string) error {
	err := os.Link(temporary, path)
	if err == nil || errors.Is(err, fs.ErrExist) {
		return nil
	}
	return renameNewObject(temporary, path)
}

// renameNewObject renames a complete temporary file unless the final name is
// taken. A file that takes the name between the check and the rename is
// replaced: the name is the hash of the content, so both hold the same object.
func renameNewObject(temporary, path string) error {
	if _, err := os.Lstat(path); err == nil {
		return nil
	}
	return os.Rename(temporary, path)
}
