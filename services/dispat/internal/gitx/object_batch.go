// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

// One shared batch reader per long-lived store. A coordinating process reads
// small protocol objects (commit parents, message trees, signed documents)
// many times per hand-off, and a reader of their own costs each read a git
// process. A store that keeps an object memo (RememberImmutableObjects) also
// keeps one `git cat-file --batch` running and answers those reads on it.
//
// The reader is started by the first read, ended after a short idle time and
// at the first failure, and started again by the next read. Each end is
// logged once with its cause, and a read the shared reader failed is logged
// with that failure before git answers it in a process of its own.
//
// A read that fails on it, a missing object included, is repeated on a
// reader of its own, which is exactly what the read would have done without
// the shared one: an object another process wrote since the shared reader
// started is found by git's own re-scan of the object store on a miss, and
// the repeat answers any doubt. A read refused for a transport limit is not
// repeated: the object is as large on any reader.
// One read holds the reader at a time, so two goroutines never interleave on
// its pipe. A read whose caller ends kills the reader under it: the read
// answers the caller's error at once, the reader is ended like after any
// other failure, and the next read starts a fresh one. Only the read that
// holds the reader is ever on it, so no other caller's answer is touched.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"github.com/yohimik/kit/pkg/logger"
)

// objectBatchIdleTimeout ends a shared reader nobody used for this long, so
// a store that goes quiet holds no process.
const objectBatchIdleTimeout = 2 * time.Second

const (
	// objectBatchEndedMessage is the one line of each end of a shared
	// reader, whose cause says why it ended.
	objectBatchEndedMessage       = "shared object reader ended"
	objectBatchEndedCauseLogField = "cause"
	objectBatchDirLogField        = "dir"
	objectBatchEndedExitLogField  = "exit"
	objectBatchIdleCause          = "idle"
	objectBatchFailedCause        = "failed"
	objectBatchCallerEndedCause   = "caller ended"
	objectBatchClosedCause        = "closed"

	// objectBatchLeftMessage is the line of a read the shared reader
	// failed, which git then answers in a process of its own.
	objectBatchLeftMessage = "a read left the shared object reader: git answers it in a process of its own"
)

// objectBatchEnd is why a shared reader ends.
type objectBatchEnd struct {
	cause string
	// err is the failure of the read the reader ended under, or nil.
	err error
}

type objectBatch struct {
	// turn is held by the read on the reader, and waited for by the next
	// ones, each of which stops waiting when its own caller ends.
	turn   chan struct{}
	mu     sync.Mutex
	reader *ObjectReader
	// log is the logger of the store whose read started the reader.
	log         zerolog.Logger
	idle        *time.Timer
	idleTimeout time.Duration
	// starts counts the readers started, for tests.
	starts int
}

func newObjectBatch() *objectBatch {
	return &objectBatch{idleTimeout: objectBatchIdleTimeout, turn: make(chan struct{}, 1)}
}

// IsObjectReaderShared reports whether this store answers reads on a shared
// batch reader.
func (c *LocalGitx) IsObjectReaderShared() bool {
	return c.objectBatch() != nil
}

func (c *LocalGitx) objectBatch() *objectBatch {
	c.memoMu.Lock()
	defer c.memoMu.Unlock()
	return c.batch
}

// UseObjectReader runs read on this store's shared batch reader, or on a
// reader of its own when the store keeps none or the shared one failed for
// another reason than a transport limit.
//
// read must leave the reader at an object boundary or fail; every
// ObjectReader method does. Its result is used only from its last run.
func (c *LocalGitx) UseObjectReader(ctx context.Context, read func(*ObjectReader) error) error {
	if batch := c.objectBatch(); batch != nil {
		err := batch.use(ctx, c, read)
		if err == nil || errors.Is(err, ErrTransportLimit) {
			return err
		}
		if err := ctx.Err(); err != nil {
			// The caller ended: a reader of its own would answer the same.
			return err
		}
		if log := gitLogger(c.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(objectBatchLeftMessage,
				logger.Err(err),
				logger.Str(objectBatchDirLogField, c.Dir),
			)
		}
	}
	reader, err := OpenObjectReader(ctx, c)
	if err != nil {
		return err
	}
	return errors.Join(read(reader), reader.Close())
}

// use answers read on the shared reader. Any failure ends the reader; the
// caller then repeats the read on one of its own.
func (b *objectBatch) use(ctx context.Context, git *LocalGitx, read func(*ObjectReader) error) error {
	select {
	case b.turn <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-b.turn }()
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if b.reader == nil {
		// The reader outlives the read that started it: it is ended by the
		// idle timer, by a failure, by CloseObjectReader or by the end of
		// the caller of a read in progress on it, never by the context of
		// a read that already returned.
		reader, err := OpenObjectReader(context.WithoutCancel(ctx), git)
		if err != nil {
			return err
		}
		b.reader, b.log = reader, git.Log
		b.starts++
	}
	// The read cannot see the caller's context, so the context's end kills
	// the reader's process: a read blocked on its pipe then returns.
	reader := b.reader
	stopKill := context.AfterFunc(ctx, reader.kill)
	err := read(reader)
	if isKilled := !stopKill(); isKilled {
		// The reader was killed under the read: whatever the read answered,
		// the reader is gone, and the caller has ended.
		reader.isBroken = true
		b.closeLocked(objectBatchEnd{cause: objectBatchCallerEndedCause, err: err})
		if err == nil {
			return nil
		}
		return errors.Join(ctx.Err(), err, errObjectBatchBroken)
	}
	if err != nil || b.reader.isBroken {
		// An answer about the object (absent, or not a commit) leaves the
		// pipe at an object boundary; anything else ends the reader.
		if b.reader.isBroken || !isObjectBatchAnswer(err) {
			b.closeLocked(objectBatchEnd{cause: objectBatchFailedCause, err: err})
		}
		return errors.Join(err, errObjectBatchBroken)
	}
	if b.idle == nil {
		b.idle = time.AfterFunc(b.idleTimeout, b.closeIdle)
	} else {
		b.idle.Reset(b.idleTimeout)
	}
	return nil
}

// kill ends the reader's process at once. Its context's cancellation asks
// politely, which a process that stopped answering (stopped, or blocked in
// the kernel) never hears; the kill is what ends a read blocked on its pipe.
func (r *ObjectReader) kill() {
	r.stop()
	if r.cmd.Process != nil {
		_ = r.cmd.Process.Kill()
	}
}

var errObjectBatchBroken = errors.New("gitx: the shared object reader was ended")

func (b *objectBatch) closeIdle() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closeLocked(objectBatchEnd{cause: objectBatchIdleCause})
}

// closeLocked ends the running reader, if any, and logs why once.
func (b *objectBatch) closeLocked(end objectBatchEnd) {
	if b.reader == nil {
		return
	}
	// The reader's exit status is not an answer to any read: every read it
	// served was checked object by object, and a failed one is repeated. It
	// is logged beside the cause.
	exit := b.reader.Close()
	b.reader = nil
	if log := gitLogger(b.log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
		log.Trace(objectBatchEndedMessage,
			logger.Str(objectBatchEndedCauseLogField, end.cause),
			logger.Err(end.err),
			logger.NamedErr(objectBatchEndedExitLogField, exit),
		)
	}
}

// CloseObjectReader ends the store's shared batch reader, if one runs. The
// next read starts it again.
func (c *LocalGitx) CloseObjectReader() {
	batch := c.objectBatch()
	if batch == nil {
		return
	}
	batch.mu.Lock()
	defer batch.mu.Unlock()
	if batch.idle != nil {
		batch.idle.Stop()
	}
	batch.closeLocked(objectBatchEnd{cause: objectBatchClosedCause})
}

// objectBatchTreeMaximumDepth bounds the walk below. A deeper tree is listed
// by `ls-tree` instead, which answers the same entries.
const objectBatchTreeMaximumDepth = 32

// ObjectBatchTreeWalkMessage is the trace line of one tree walked on the
// shared reader, the walk's counterpart of a git line for `ls-tree`.
const (
	ObjectBatchTreeWalkMessage  = "tree walked on the shared object reader"
	objectBatchTreeWalkLogField = "commit"

	objectBatchTreeNameErrorFormat = "gitx: the tree %q is not named by an exact object ID"
)

var errObjectBatchTreeTooDeep = errors.New("gitx: the tree is deeper than the batch walk reads")

// WalkCommitTree visits every entry of a commit's tree that `ls-tree -r`
// lists, in the same order and with the same full names, but without blob
// sizes (Size is -1). The walk reads tree objects on the store's batch
// reader; a visit that fails stops it with the visit's own error.
//
// It answers an error, and visits nothing, for anything but an exact commit
// ID of an object the store holds, and when the store keeps no shared reader:
// the caller then lists the tree with `ls-tree`. A failure part-way is
// answered too, after which the caller starts again from nothing.
func (c *LocalGitx) WalkCommitTree(ctx context.Context, commit string, visit func(TreeEntry) error) error {
	batch := c.objectBatch()
	if batch == nil || !transportOID(commit) {
		return errObjectBatchNotACommit
	}
	if log := gitLogger(c.Log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
		log.Trace(ObjectBatchTreeWalkMessage,
			logger.Str(objectBatchTreeWalkLogField, commit),
		)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return batch.use(ctx, c, func(reader *ObjectReader) error {
		tree, isCommit, err := reader.commitTreeIfCommit(commit)
		if err != nil {
			return err
		}
		if !isCommit {
			return errObjectBatchNotACommit
		}
		return walkTreeEntries(reader, tree, "", objectBatchTreeMaximumDepth, visit)
	})
}

var errObjectBatchNotACommit = errors.New("gitx: not an exact commit the shared reader can walk")

// WalkTree visits every entry of an exact tree that `ls-tree -r` lists, in the
// same order and with the same full names, but without blob sizes (Size is
// -1). It answers an error for a tree or folder the store lacks, and for one
// it leaves to `ls-tree` because of its depth, its size or an unusual mode;
// what it visited before the error is then incomplete.
func (r *ObjectReader) WalkTree(tree string, visit func(TreeEntry) error) error {
	if !transportOID(tree) {
		return fmt.Errorf(objectBatchTreeNameErrorFormat, tree)
	}
	return walkTreeEntries(r, tree, "", objectBatchTreeMaximumDepth, visit)
}

func walkTreeEntries(reader *ObjectReader, tree, prefix string, depth int, visit func(TreeEntry) error) error {
	if depth == 0 {
		return errObjectBatchTreeTooDeep
	}
	entries, err := reader.ReadTreeEntries(tree)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		entry.Name = prefix + entry.Name
		if len(entry.Name) > TreeEntryPathMaximumBytes {
			return fmt.Errorf(transportTreeReadEntryLimitError, tree, TreeEntryPathMaximumBytes, ErrTransportLimit)
		}
		if entry.Type == transportTreeObjectTypeName {
			if err := walkTreeEntries(reader, entry.OID, entry.Name+"/", depth-1, visit); err != nil {
				return err
			}
			continue
		}
		if err := visit(entry); err != nil {
			return err
		}
	}
	return nil
}

var errObjectBatchNotATopEntry = errors.New("gitx: not a top-level name of an exact commit")

// topTreeEntry answers what `ls-tree <commit> -- <name>` answers for one
// top-level name of an exact commit, on the store's batch reader. Anything
// else (another revision form, a nested path, a store without the reader)
// is left to `ls-tree`.
func (c *LocalGitx) topTreeEntry(ctx context.Context, commit, name string) (TreeEntry, bool, error) {
	if !c.IsObjectReaderShared() || !transportOID(commit) || !isTopTreeName(name) {
		return TreeEntry{}, false, errObjectBatchNotATopEntry
	}
	var entry TreeEntry
	var found bool
	err := c.UseObjectReader(ctx, func(reader *ObjectReader) error {
		entry, found = TreeEntry{}, false
		tree, err := reader.ReadCommitTree(commit)
		if err != nil {
			return err
		}
		entries, err := reader.ReadTreeEntries(tree)
		if err != nil {
			return err
		}
		for _, candidate := range entries {
			if candidate.Name == name {
				entry, found = candidate, true
				return nil
			}
		}
		return nil
	})
	if err != nil {
		return TreeEntry{}, false, err
	}
	return TreeEntry{Mode: entry.Mode, OID: entry.OID, Name: name}, found, nil
}

func isTopTreeName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\\x00*?[")
}

func isObjectBatchAnswer(err error) bool {
	return errors.Is(err, ErrObjectMissing) || errors.Is(err, errObjectBatchNotACommit) ||
		errors.Is(err, errTreeListingOverBound)
}

// commitTreeIfCommit answers the tree of a commit, or that the object is no
// commit. Another object's content is read past, so the reader stays usable.
func (r *ObjectReader) commitTreeIfCommit(oid string) (string, bool, error) {
	objectType, size, err := r.requestAnyType(oid)
	if err != nil {
		return "", false, err
	}
	if objectType != transportCommitObjectTypeName {
		if size > transportTreeReadMaximumBytes {
			r.isBroken = true
			return "", false, fmt.Errorf("gitx: the object %s is %d bytes, at most %d: %w",
				oid, size, transportTreeReadMaximumBytes, ErrTransportLimit)
		}
		if _, err := io.CopyN(io.Discard, r.stdout, size+1); err != nil {
			r.isBroken = true
			return "", false, fmt.Errorf("gitx: reading past %s: %w", oid, err)
		}
		return "", false, nil
	}
	if size > transportTreeReadMaximumBytes {
		r.isBroken = true
		return "", false, fmt.Errorf("gitx: the commit %s is %d bytes, at most %d: %w",
			oid, size, transportTreeReadMaximumBytes, ErrTransportLimit)
	}
	content := make([]byte, size+1)
	if _, err := io.ReadFull(r.stdout, content); err != nil {
		r.isBroken = true
		return "", false, fmt.Errorf("gitx: reading the commit %s: %w", oid, err)
	}
	if content[size] != '\n' {
		r.isBroken = true
		return "", false, fmt.Errorf("gitx: the object %s has no terminating newline", oid)
	}
	line, _, _ := bytes.Cut(content[:size], []byte{'\n'})
	tree, found := strings.CutPrefix(string(line), transportCommitTreeHeaderPrefix)
	if !found || !transportOID(tree) {
		return "", false, fmt.Errorf(transportTreeReadCommitError, oid)
	}
	return tree, true, nil
}
