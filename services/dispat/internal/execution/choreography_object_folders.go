// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"slices"
	"time"

	"github.com/rs/zerolog"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	objectFoldersMadeMessage    = "loose object folders made ahead of the run's transactions"
	objectFoldersNoneMessage    = "every loose object folder was there already"
	objectFoldersNotMadeMessage = "loose object folders were not all made ahead; each is made by its first object"
	objectFoldersStoppedMessage = "making loose object folders ahead stopped with the run; each left is made by its first object"
	objectFoldersMadeLogField   = "made"
	// objectFoldersStartedByLogField names, on every line that says what a
	// making came to, what started it.
	objectFoldersStartedByLogField = "startedBy"
	objectFoldersByFirstCommand    = "first task command"
	objectFoldersByFirstClaim      = "first accepted claim"
	objectFoldersByCompaction      = "idle compaction"
)

// makeObjectFoldersAhead creates, beside the run, the loose object folders
// that the first node's store and the canonical mailbox's store do not have
// yet. Every package settlement transaction writes its objects into both, and
// a fresh clone has none of the folders, so otherwise the first object of
// each pays for creating its folder inside a transaction (about 0.2 ms each
// in a container, up to 512 of them in a run). An object written into a
// folder made here is synced with the store directory as any new folder is.
// It runs once per run: a second call, or one after Close stopped it, starts
// nothing. It ends with ctx, and Close stops it and waits for it. startedBy
// names what started it in the line that says what it came to.
func (c *Coordinator) makeObjectFoldersAhead(ctx context.Context, mailbox *GitMailbox, startedBy string) {
	if mailbox == nil || mailbox.plumbing == nil {
		return
	}
	c.objectFoldersMu.Lock()
	defer c.objectFoldersMu.Unlock()
	if c.stopObjectFolders != nil || c.isObjectFoldersStopped {
		return
	}
	ctx, stop := context.WithCancel(ctx)
	c.stopObjectFolders = stop
	c.objectFolders.Add(1)
	go func() {
		defer c.objectFolders.Done()
		started := time.Now()
		made, err := mailbox.plumbing.MakeObjectFolders(ctx, mailbox.endpoint)
		logObjectFolders(ctx, c.Log, made, err, started, startedBy)
	}()
}

// armObjectFoldersAtFirstClaim has broker start makeObjectFoldersAhead for
// the canonical mailbox, under ctx, once it accepts its first claim.
func (c *Coordinator) armObjectFoldersAtFirstClaim(ctx context.Context, broker *FirstNodeBroker) {
	c.objectFoldersMu.Lock()
	c.objectFoldersCtx = ctx
	c.objectFoldersMu.Unlock()
	broker.afterClaimAccepted = c.makeObjectFoldersAtFirstClaim
}

// makeObjectFoldersAtFirstClaim is what the attached broker calls for each
// claim AcceptClaim answers as accepted: the first one starts
// makeObjectFoldersAhead under the context AttachChoreography was given.
// The run's start, up to the first task's build, then has the processor to
// itself. The writes before most folders are needed, the claim's own and a
// node's pickup, are a few objects that make their own folders, as any write
// does, and so does a settlement written before they are all made.
func (c *Coordinator) makeObjectFoldersAtFirstClaim() {
	c.objectFoldersMu.Lock()
	ctx := c.objectFoldersCtx
	c.objectFoldersMu.Unlock()
	if ctx != nil && ctx.Err() == nil {
		c.makeObjectFoldersAhead(ctx, c.canonicalMailbox, objectFoldersByFirstClaim)
	}
}

// makeNodeObjectFoldersAhead is makeObjectFoldersAhead for a node: its
// cache, the store of its mailbox, and the mailbox's own store when it is a
// repository on this machine, into which a node's fetches, pending refs and
// Results write. It runs once the node prepared its stores, when its first
// task command starts (a fresh node's cache is no repository before its
// first poll), and after each idle compaction; startedBy names which. The
// returned channel is closed once it has ended.
func (w *Worker) makeNodeObjectFoldersAhead(ctx context.Context, startedBy string) <-chan struct{} {
	done := make(chan struct{})
	var stores []*gitx.LocalGitx
	var remotes []string
	if mailbox, isGit := w.Mailbox.(*GitMailbox); isGit && mailbox.plumbing != nil {
		stores, remotes = append(stores, mailbox.plumbing), append(remotes, mailbox.endpoint)
	}
	if w.Cache != nil && !slices.Contains(stores, w.Cache) {
		stores = append(stores, w.Cache)
	}
	go func() {
		defer close(done)
		started, made := time.Now(), 0
		var err error
		for _, store := range stores {
			// The mailbox's remote is named with the first store only.
			var count int
			count, err = store.MakeObjectFolders(ctx, remotes...)
			remotes = nil
			made += count
			if err != nil {
				break
			}
		}
		logObjectFolders(ctx, w.Log, made, err, started, startedBy)
	}()
	return done
}

// logObjectFolders says what making the folders ahead came to: how many it
// made, that there were none to make, that it failed, or that it stopped
// with the run, with how many it had made by then, and what started it.
func logObjectFolders(ctx context.Context, log zerolog.Logger, made int, err error, started time.Time, startedBy string) {
	log = log.With().Str(objectFoldersStartedByLogField, startedBy).Logger()
	switch {
	case ctx.Err() != nil:
		if outputLog := executionLogger(log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(objectFoldersStoppedMessage,
				logger.Int(objectFoldersMadeLogField, made))
		}
	case err != nil:
		if outputLog := executionLogger(log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(objectFoldersNotMadeMessage,
				logger.Err(err),
				logger.Int(objectFoldersMadeLogField, made))
		}
	case made == 0:
		if outputLog := executionLogger(log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
			outputLog.Trace(objectFoldersNoneMessage,
				logger.Duration(ChoreographyTookLogField, time.Since(started)))
		}
	default:
		if outputLog := executionLogger(log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(objectFoldersMadeMessage,
				logger.Int(objectFoldersMadeLogField, made),
				logger.Duration(ChoreographyTookLogField, time.Since(started)))
		}
	}
}

// stopObjectFoldersAhead ends makeObjectFoldersAhead and waits for it.
// A claim accepted after it starts no making.
func (c *Coordinator) stopObjectFoldersAhead() {
	c.objectFoldersMu.Lock()
	stop := c.stopObjectFolders
	c.stopObjectFolders, c.isObjectFoldersStopped = nil, true
	c.objectFoldersCtx = nil
	c.objectFoldersMu.Unlock()
	if stop == nil {
		return
	}
	stop()
	c.objectFolders.Wait()
}
