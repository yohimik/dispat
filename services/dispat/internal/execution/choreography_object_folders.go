// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"slices"
	"time"

	"github.com/rs/zerolog"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	objectFoldersMadeMessage    = "loose object folders made ahead of the run's transactions"
	objectFoldersNoneMessage    = "every loose object folder was there already"
	objectFoldersNotMadeMessage = "loose object folders were not all made ahead; each is made by its first object"
	objectFoldersStoppedMessage = "making loose object folders ahead stopped with the run; each left is made by its first object"
	objectFoldersMadeLogField   = "made"
)

// makeObjectFoldersAhead creates, beside the run, the loose object folders
// that the first node's store and the canonical mailbox's store do not have
// yet. Every package settlement transaction writes its objects into both, and
// a fresh clone has none of the folders, so otherwise the first object of
// each pays for creating its folder inside a transaction (about 0.2 ms each
// in a container, up to 512 of them in a run). An object written into a
// folder made here is synced with the store directory as any new folder is.
// It ends with ctx, and Close stops it and waits for it.
func (c *Coordinator) makeObjectFoldersAhead(ctx context.Context, mailbox *GitMailbox) {
	if mailbox == nil || mailbox.plumbing == nil {
		return
	}
	ctx, stop := context.WithCancel(ctx)
	c.stopObjectFolders = stop
	c.objectFolders.Add(1)
	go func() {
		defer c.objectFolders.Done()
		started := time.Now()
		made, err := mailbox.plumbing.MakeObjectFolders(ctx, mailbox.endpoint)
		logObjectFolders(ctx, c.Log, made, err, started)
	}()
}

// makeNodeObjectFoldersAhead is makeObjectFoldersAhead for a node: its
// cache, the store of its mailbox, and the mailbox's own store when it is a
// repository on this machine, into which a node's fetches, pending refs and
// Results write. It runs once the node prepared its stores, at its first
// poll: a fresh node's cache is no repository before. The returned channel
// is closed once it has ended.
func (w *Worker) makeNodeObjectFoldersAhead(ctx context.Context) <-chan struct{} {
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
		logObjectFolders(ctx, w.Log, made, err, started)
	}()
	return done
}

// logObjectFolders says what making the folders ahead came to: how many it
// made, that there were none to make, that it failed, or that it stopped
// with the run, with how many it had made by then.
func logObjectFolders(ctx context.Context, log zerolog.Logger, made int, err error, started time.Time) {
	switch {
	case ctx.Err() != nil:
		log.Debug().Int(objectFoldersMadeLogField, made).Msg(objectFoldersStoppedMessage)
	case err != nil:
		log.Debug().Err(err).Int(objectFoldersMadeLogField, made).Msg(objectFoldersNotMadeMessage)
	case made == 0:
		log.Trace().Dur(ChoreographyTookLogField, time.Since(started)).Msg(objectFoldersNoneMessage)
	default:
		log.Debug().Int(objectFoldersMadeLogField, made).Dur(ChoreographyTookLogField, time.Since(started)).
			Msg(objectFoldersMadeMessage)
	}
}

// stopObjectFoldersAhead ends makeObjectFoldersAhead and waits for it.
func (c *Coordinator) stopObjectFoldersAhead() {
	if c.stopObjectFolders == nil {
		return
	}
	c.stopObjectFolders()
	c.objectFolders.Wait()
	c.stopObjectFolders = nil
}
