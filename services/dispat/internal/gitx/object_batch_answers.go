// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

// Answers about exact object IDs on the store's shared batch reader. The type
// of an object and the tree a commit names are part of the object's bytes,
// which its ID is a digest of, so the reader that already runs answers them as
// a one-shot `cat-file -t` or `rev-parse <commit>^{tree}` would, without a
// process of its own. Nothing is kept: each answer is a fresh read. An object
// the shared reader does not hold, a store that keeps no shared reader and a
// read that fails are all left to the one-shot command, so a miss is answered
// exactly as it was before.

import (
	"context"

	"github.com/yohimik/kit/pkg/logger"
)

const (
	// ObjectBatchAnswerMessage is the trace line of one question a one-shot
	// git process used to answer, answered on the shared reader instead.
	ObjectBatchAnswerMessage = "answered by the shared object reader"

	objectBatchAnswerQuestionLogField = "question"
	objectBatchAnswerObjectLogField   = "object"
	objectBatchAnswerLogField         = "answer"

	objectBatchTypeQuestion       = "object type"
	objectBatchCommitTreeQuestion = "commit tree"
)

// sharedObjectType answers the type of an exact object the store holds, on
// its shared reader. It reports false for anything it leaves to `cat-file`.
//
// Only the shared reader is asked. A read it fails is not repeated on a reader
// of the read's own: the one-shot command is what answers a store without a
// shared reader, and it answers a store whose reader failed just as well.
func (c *LocalGitx) sharedObjectType(ctx context.Context, oid string) (string, bool) {
	batch := c.objectBatch()
	if batch == nil || !transportOID(oid) {
		return transportAbsentObjectText, false
	}
	var types []string
	err := batch.use(ctx, c, func(reader *ObjectReader) error {
		var err error
		types, err = reader.readObjectTypes([]string{oid})
		return err
	})
	if err != nil || len(types) != 1 || types[0] == transportAbsentObjectText {
		c.logLeftRead(ctx, err)
		return transportAbsentObjectText, false
	}
	if log := gitLogger(c.Log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
		log.Trace(ObjectBatchAnswerMessage,
			logger.Str(objectBatchAnswerQuestionLogField, objectBatchTypeQuestion),
			logger.Str(objectBatchAnswerObjectLogField, oid),
			logger.Str(objectBatchAnswerLogField, types[0]),
		)
	}
	return types[0], true
}

// sharedCommitTree answers the tree of an exact commit the store holds, read
// from the commit's own bytes on the shared reader. It reports false for
// anything it leaves to `rev-parse`, an object that is no commit included.
func (c *LocalGitx) sharedCommitTree(ctx context.Context, commit string) (string, bool) {
	batch := c.objectBatch()
	if batch == nil || !transportOID(commit) {
		return transportAbsentObjectText, false
	}
	var tree string
	err := batch.use(ctx, c, func(reader *ObjectReader) error {
		answered, isCommit, err := reader.commitTreeIfCommit(commit)
		if err != nil {
			return err
		}
		if !isCommit {
			return errObjectBatchNotACommit
		}
		tree = answered
		return nil
	})
	if err != nil {
		c.logLeftRead(ctx, err)
		return transportAbsentObjectText, false
	}
	if log := gitLogger(c.Log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
		log.Trace(ObjectBatchAnswerMessage,
			logger.Str(objectBatchAnswerQuestionLogField, objectBatchCommitTreeQuestion),
			logger.Str(objectBatchAnswerObjectLogField, commit),
			logger.Str(objectBatchAnswerLogField, tree),
		)
	}
	return tree, true
}

// logLeftRead logs a read the shared reader failed, which the one-shot
// command then answers. An answer about the object is no failure, and a
// caller that ended is answered by nobody.
func (c *LocalGitx) logLeftRead(ctx context.Context, err error) {
	if err == nil || isObjectBatchAnswer(err) || ctx.Err() != nil {
		return
	}
	if log := gitLogger(c.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
		log.Debug(objectBatchLeftMessage,
			logger.Err(err),
			logger.Str(objectBatchDirLogField, c.Dir),
		)
	}
}
