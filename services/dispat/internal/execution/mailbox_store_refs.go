// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"path/filepath"
	"sync"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// mailboxStoreRefsSlotCount is how many writers of one store's transport refs
// may run at once.
const mailboxStoreRefsSlotCount = 1

// mailboxStoreNoHolders is a fetched ref no mailbox of the store holds.
const mailboxStoreNoHolders = 0

// mailboxStoreRefs holds the transport-ref state of every local object store
// in this process, by absolute store directory.
//
// Git updates a fetched ref with a compare-and-swap against the value it read
// when the fetch began, so two fetches of the same branch into the same store
// fail with "cannot lock ref" when they overlap and the branch moved between
// them. One process can hold several mailboxes on one store: an
// interpretation first node opens its own run mailbox on the repository its
// coordinator already fetches into. The writer semaphore and the count of
// mailboxes holding each fetched ref therefore belong to the store, not to the
// mailbox.
var mailboxStoreRefs sync.Map

// mailboxStoreState is one store's transport refs as this process shares
// them: one writer at a time, and how many mailboxes hold each fetched ref.
type mailboxStoreState struct {
	// writers serializes fetches into the transport refs and their deletion.
	// It is a channel rather than a mutex so that a caller waiting for it
	// leaves when its context ends.
	writers chan struct{}
	mu      sync.Mutex
	// holders counts, per branch, the mailboxes that fetched its ref and have
	// not given it back. A ref is deleted only when no mailbox holds it.
	holders map[string]int
	// isOwned marks a store a serving node claimed as its own; any other may
	// be used by other processes, and only a node's own cache has ref locks
	// this process may call abandoned.
	isOwned bool
}

func newMailboxStoreState() *mailboxStoreState {
	return &mailboxStoreState{writers: make(chan struct{}, mailboxStoreRefsSlotCount), holders: map[string]int{}}
}

// mailboxStoreFor answers the state every mailbox of this store shares. A
// mailbox without a store writes no transport ref and gets one of its own.
func mailboxStoreFor(store *gitx.LocalGitx) *mailboxStoreState {
	if store == nil {
		return newMailboxStoreState()
	}
	key := store.Dir
	if absolute, err := filepath.Abs(store.Dir); err == nil {
		key = absolute
	}
	state, _ := mailboxStoreRefs.LoadOrStore(filepath.Clean(key), newMailboxStoreState())
	return state.(*mailboxStoreState)
}

// hold records one more mailbox holding each branch's fetched ref.
func (s *mailboxStoreState) hold(branches []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, branch := range branches {
		s.holders[branch]++
	}
}

// release gives back the mailbox's holds on the branches it held, and answers
// those of the named branches whose refs no mailbox holds any more: only
// those may be deleted. A branch the mailbox never held is deletable only
// while no other mailbox holds it either.
func (s *mailboxStoreState) release(branches []string, isHeld func(string) bool) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	deletable := make([]string, 0, len(branches))
	for _, branch := range branches {
		if isHeld(branch) && s.holders[branch] > mailboxStoreNoHolders {
			s.holders[branch]--
		}
		if s.holders[branch] > mailboxStoreNoHolders {
			continue
		}
		delete(s.holders, branch)
		deletable = append(deletable, branch)
	}
	return deletable
}

// own records that a serving node owns the store.
func (s *mailboxStoreState) own() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.isOwned = true
}

// isOwnedStore reports whether a serving node claimed the store.
func (s *mailboxStoreState) isOwnedStore() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.isOwned
}
