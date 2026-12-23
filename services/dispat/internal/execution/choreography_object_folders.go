// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"time"
)

const (
	objectFoldersMadeMessage    = "loose object folders made ahead of the run's transactions"
	objectFoldersNotMadeMessage = "loose object folders were not all made ahead; each is made by its first object"
	objectFoldersMadeLogField   = "made"
)

// makeObjectFoldersAhead creates, beside the run, the loose object folders
// that the first node's store and the canonical mailbox's store do not have
// yet. Every package settlement transaction writes its objects into both, and
// a fresh clone has none of the folders, so otherwise the first object of
// each pays for creating its folder inside a transaction (about 0.2 ms each
// in a container, up to 512 of them in a run). An object written into a
// folder made here is synced with the store directory as any new folder is.
// Close stops it and waits for it.
func (c *Coordinator) makeObjectFoldersAhead(mailbox *GitMailbox) {
	if mailbox == nil || mailbox.plumbing == nil {
		return
	}
	ctx, stop := context.WithCancel(context.Background())
	c.stopObjectFolders = stop
	c.objectFolders.Add(1)
	go func() {
		defer c.objectFolders.Done()
		started := time.Now()
		made, err := mailbox.plumbing.MakeObjectFolders(ctx, mailbox.endpoint)
		if err != nil && ctx.Err() == nil {
			c.Log.Debug().Err(err).Int(objectFoldersMadeLogField, made).Msg(objectFoldersNotMadeMessage)
			return
		}
		c.Log.Debug().Int(objectFoldersMadeLogField, made).Dur(ChoreographyTookLogField, time.Since(started)).
			Msg(objectFoldersMadeMessage)
	}()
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
