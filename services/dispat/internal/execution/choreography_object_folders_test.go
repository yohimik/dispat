// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// The first node makes the loose object folders of its own store and of the
// canonical mailbox beside the run, and Close waits for that to end before it
// touches the mailbox.
func TestTheFirstNodeMakesItsObjectFoldersAheadAndCloseWaitsForIt(t *testing.T) {
	fixture := newMailboxFixture(t)
	t.Cleanup(fixture.git.CloseObjectReader)
	t.Cleanup(fixture.git.CloseLocalRemotes)
	c := &Coordinator{Log: zerolog.Nop()}
	c.makeObjectFoldersAhead(t.Context(), fixture.mailbox)
	require.NotNil(t, c.stopObjectFolders)
	c.objectFolders.Wait()
	for _, store := range []string{fixture.store, fixture.endpoint} {
		for _, folder := range []string{"00", "7f", "ff"} {
			require.DirExists(t, filepath.Join(store, "objects", folder))
		}
	}
	c.stopObjectFoldersAhead()
	require.Nil(t, c.stopObjectFolders)
	c.stopObjectFoldersAhead()
	entries, err := os.ReadDir(filepath.Join(fixture.store, "objects"))
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(entries), 256)
}

// A node makes the loose object folders of its cache and of its mailbox's
// stores while it serves, and has stopped doing so once Serve returns.
func TestANodeMakesItsObjectFoldersAheadWhileItServes(t *testing.T) {
	fixture := newMailboxFixture(t)
	t.Cleanup(fixture.git.CloseObjectReader)
	t.Cleanup(fixture.git.CloseLocalRemotes)
	cache := t.TempDir()
	runGitIn(t, cache, "init", "-q", "--bare")
	cacheGit := &gitx.LocalGitx{Dir: cache, Log: zerolog.Nop()}
	cacheGit.RememberImmutableObjects()
	t.Cleanup(cacheGit.CloseObjectReader)
	w := &Worker{Mailbox: fixture.mailbox, Cache: cacheGit, Log: zerolog.Nop()}
	<-w.makeNodeObjectFoldersAhead(t.Context())
	for _, store := range []string{fixture.store, fixture.endpoint, cache} {
		require.DirExists(t, filepath.Join(store, "objects", "a5"))
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	<-w.makeNodeObjectFoldersAhead(ctx)
}

// A fresh node's cache is no repository before its first poll prepares it.
// The node makes its folders once its stores are prepared, so the cache
// prepared then gets them too, once, and the node says how many it made.
func TestAFreshNodeMakesTheFoldersOfTheCacheItsFirstPollPrepares(t *testing.T) {
	fixture := newMailboxFixture(t)
	t.Cleanup(fixture.git.CloseObjectReader)
	t.Cleanup(fixture.git.CloseLocalRemotes)
	cache := filepath.Join(t.TempDir(), "cache")
	require.NoError(t, os.MkdirAll(cache, 0o755))
	cacheGit := &gitx.LocalGitx{Dir: cache, Log: zerolog.Nop()}
	t.Cleanup(cacheGit.CloseObjectReader)
	t.Cleanup(cacheGit.CloseLocalRemotes)
	signer, err := NewSigner("folders")
	require.NoError(t, err)
	var logged bytes.Buffer
	prepared := 0
	// As a node runs: its mailbox's store is its cache.
	w := &Worker{Mailbox: NewGitMailbox(fixture.endpoint, cacheGit, signer, zerolog.Nop()), Cache: cacheGit,
		Log: zerolog.New(&logged).Level(zerolog.DebugLevel),
		PrepareStore: func(ctx context.Context) error {
			prepared++
			return cacheGit.InitBareStore(ctx)
		}}
	w.objectFoldersCtx = t.Context()
	require.NoError(t, w.prepareStores(t.Context()))
	require.NotNil(t, w.objectFolders)
	<-w.objectFolders
	for _, store := range []string{fixture.endpoint, cache} {
		require.DirExists(t, filepath.Join(store, "objects", "a5"))
	}
	require.Contains(t, logged.String(), objectFoldersMadeMessage)
	started := w.objectFolders
	require.NoError(t, w.prepareStores(t.Context()))
	require.Equal(t, started, w.objectFolders, "a store prepared again after a failure starts nothing more")
	require.Equal(t, 2, prepared)
}

// A node whose folders were all there already says so at trace level only,
// and never that it made any.
func TestANodeWithEveryFolderSaysNothingWasMade(t *testing.T) {
	fixture := newMailboxFixture(t)
	t.Cleanup(fixture.git.CloseObjectReader)
	t.Cleanup(fixture.git.CloseLocalRemotes)
	w := &Worker{Mailbox: fixture.mailbox, Log: zerolog.Nop()}
	<-w.makeNodeObjectFoldersAhead(t.Context())
	var logged bytes.Buffer
	w.Log = zerolog.New(&logged).Level(zerolog.TraceLevel)
	<-w.makeNodeObjectFoldersAhead(t.Context())
	require.NotContains(t, logged.String(), objectFoldersMadeMessage)
	require.Contains(t, logged.String(), objectFoldersNoneMessage)
}
