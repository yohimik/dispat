// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	storeRefsBranch           = "dispat-task-0001"
	storeRefsOverlapWait      = 200 * time.Millisecond
	storeRefsFetchEnteredWait = 5 * time.Second
	storeRefsFetchersPerStore = 2
)

// blockingFetchTransport holds every FetchRefs until the test releases it and
// reports each entry, so a test can see whether two fetches overlap.
type blockingFetchTransport struct {
	*gitx.LocalGitx
	entered chan struct{}
	release chan struct{}
}

func (b *blockingFetchTransport) FetchRefs(context.Context, string, []string) error {
	b.entered <- struct{}{}
	<-b.release
	return nil
}

// An interpretation first node holds its coordinator's mailbox and its run's
// own mailbox on one repository. Git refuses a fetched ref update when another
// fetch of the same branch moved it meanwhile ("cannot lock ref"), so the two
// mailboxes must not fetch into that store at once.
func TestMailboxesOfOneStoreNeverFetchIntoItAtOnce(t *testing.T) {
	store := &gitx.LocalGitx{Dir: t.TempDir(), Log: zerolog.Nop()}
	transport := &blockingFetchTransport{LocalGitx: store,
		entered: make(chan struct{}, storeRefsFetchersPerStore), release: make(chan struct{})}
	mailboxes := make([]*GitMailbox, 0, storeRefsFetchersPerStore)
	for range storeRefsFetchersPerStore {
		mailbox := NewGitMailbox("file:///mailbox.git", &gitx.LocalGitx{Dir: store.Dir, Log: zerolog.Nop()},
			nil, zerolog.Nop())
		mailbox.remote = transport
		mailboxes = append(mailboxes, mailbox)
	}
	done := make(chan error, storeRefsFetchersPerStore)
	for _, mailbox := range mailboxes {
		go func() { done <- mailbox.Fetch(t.Context(), []string{storeRefsBranch}) }()
	}

	select {
	case <-transport.entered:
	case <-time.After(storeRefsFetchEnteredWait):
		t.Fatal("no fetch reached the store")
	}
	select {
	case <-transport.entered:
		t.Fatal("a second mailbox of the same store fetched while the first was fetching")
	case <-time.After(storeRefsOverlapWait):
	}
	transport.release <- struct{}{}
	select {
	case <-transport.entered:
	case <-time.After(storeRefsFetchEnteredWait):
		t.Fatal("the second fetch never ran after the first finished")
	}
	transport.release <- struct{}{}
	for range storeRefsFetchersPerStore {
		require.NoError(t, <-done)
	}
}

// Mailboxes of different stores keep fetching independently.
func TestMailboxesOfDifferentStoresFetchIndependently(t *testing.T) {
	transport := &blockingFetchTransport{entered: make(chan struct{}, storeRefsFetchersPerStore),
		release: make(chan struct{})}
	done := make(chan error, storeRefsFetchersPerStore)
	for range storeRefsFetchersPerStore {
		mailbox := NewGitMailbox("file:///mailbox.git", &gitx.LocalGitx{Dir: t.TempDir(), Log: zerolog.Nop()},
			nil, zerolog.Nop())
		mailbox.remote = transport
		go func() { done <- mailbox.Fetch(t.Context(), []string{storeRefsBranch}) }()
	}
	for range storeRefsFetchersPerStore {
		select {
		case <-transport.entered:
		case <-time.After(storeRefsFetchEnteredWait):
			t.Fatal("a fetch into its own store waited for another store")
		}
	}
	close(transport.release)
	for range storeRefsFetchersPerStore {
		require.NoError(t, <-done)
	}
}
