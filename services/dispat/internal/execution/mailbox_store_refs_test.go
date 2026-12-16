// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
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

// recordingRefsTransport fetches nothing and records every deletion of a
// local transport ref.
type recordingRefsTransport struct {
	*gitx.LocalGitx
	mu      sync.Mutex
	deleted []string
}

func (r *recordingRefsTransport) FetchRefs(context.Context, string, []string) error { return nil }

func (r *recordingRefsTransport) DeleteLocalTransportRefs(_ context.Context, branches []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.deleted = append(r.deleted, branches...)
	return nil
}

// TestAMailboxLeavesTheRefsAnotherMailboxOfItsStoreStillHolds: the run
// mailbox an interpretation first node opens on its coordinator's repository
// closes before the coordinator's mailbox does. Closing it must not delete a
// fetched ref the coordinator's mailbox fetched too and still reads; the ref
// is deleted when the last mailbox holding it gives it back.
func TestAMailboxLeavesTheRefsAnotherMailboxOfItsStoreStillHolds(t *testing.T) {
	store := &gitx.LocalGitx{Dir: t.TempDir(), Log: zerolog.Nop()}
	transport := &recordingRefsTransport{LocalGitx: store}
	coordinator := NewGitMailbox("file:///mailbox.git", &gitx.LocalGitx{Dir: store.Dir, Log: zerolog.Nop()}, nil, zerolog.Nop())
	run := NewGitMailbox("file:///mailbox.git", &gitx.LocalGitx{Dir: store.Dir, Log: zerolog.Nop()}, nil, zerolog.Nop())
	coordinator.remote, run.remote = transport, transport
	const onlyRun = "dispat-task-0002"
	require.NoError(t, coordinator.Fetch(t.Context(), []string{storeRefsBranch}))
	require.NoError(t, run.Fetch(t.Context(), []string{storeRefsBranch, onlyRun}))

	_, err := run.Close(t.Context(), nil)

	require.NoError(t, err)
	assert.Equal(t, []string{onlyRun}, transport.deleted,
		"the run mailbox deletes only the ref no other mailbox of the store holds")
	_, err = coordinator.Close(t.Context(), nil)
	require.NoError(t, err)
	assert.Equal(t, []string{onlyRun, storeRefsBranch}, transport.deleted,
		"the last mailbox holding the ref deletes it")
}
