// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// A waiter for a node slot learns that a lease was released in this process
// at once rather than at its next poll. The slots are a durable cross-process
// authority, so a release by another process still reaches a waiter by its
// poll alone; this signal only spares the waiters of this process the wait
// for a slot one of its own tasks gave back. Like nodeSlotProcessMu it is the
// process's: every authority object of the process releases through it.

import "sync"

// nodeSlotReleaseSignal is a broadcast: each release closes the channel the
// waiters hold and replaces it.
type nodeSlotReleaseSignal struct {
	mu       sync.Mutex
	released chan struct{}
}

var nodeSlotReleases nodeSlotReleaseSignal

// next is the channel the next release closes.
func (s *nodeSlotReleaseSignal) next() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.released == nil {
		s.released = make(chan struct{})
	}
	return s.released
}

// broadcast wakes every waiter holding the current channel.
func (s *nodeSlotReleaseSignal) broadcast() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.released != nil {
		close(s.released)
	}
	s.released = make(chan struct{})
}

// ReleaseWake is a channel closed once a lease of a node slot authority is
// next released in this process. Take it before TryReserve, so a release
// between a refused reservation and the wait is not missed.
func (a *NodeSlotAuthority) ReleaseWake() <-chan struct{} {
	return nodeSlotReleases.next()
}
