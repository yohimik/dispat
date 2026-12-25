// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// Preallocated task attempts and fixed-size dispatch slots for protocol v2.

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// ReservationTask is one logical task that may be placed on a worker. It
// names only stable plan facts; snapshots and predecessor outcomes are filled
// into its assignment when the task becomes ready.
type ReservationTask struct {
	Task      string
	Kind      string
	Platforms []string
	Placement Placement
}

type reservedAttempt struct {
	branch string
	oid    string
}

type reservedTask struct {
	kind     string
	nodes    map[string]bool
	eligible []string
	attempts [maxPlacementAttempts]reservedAttempt
}

type dispatchSlot struct {
	branch   string
	oid      string
	sequence uint64
	inUse    bool
}

type reservationState struct {
	mu    sync.Mutex
	tasks map[string]*reservedTask
	free  map[string][]*dispatchSlot
	ready bool
}

type claimedReservation struct {
	attempt reservedAttempt
	slot    *dispatchSlot
	prior   string
	next    uint64
}

type reservationClaim struct {
	lease   *Lease
	task    string
	kind    string
	attempt int
}

func (c *Coordinator) claimReservedAttempt(input reservationClaim) (claimedReservation, error) {
	state := c.reservations
	if state == nil {
		return claimedReservation{}, fmt.Errorf("execution: task branches were not initialized")
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if !state.ready {
		return claimedReservation{}, fmt.Errorf("execution: task branches are not ready")
	}
	reserved := state.tasks[input.task]
	if reserved == nil || reserved.kind != input.kind || !reserved.nodes[input.lease.Node] ||
		input.attempt < 1 || input.attempt > maxPlacementAttempts {
		return claimedReservation{}, fmt.Errorf("execution: %s attempt %d has no reservation on %s",
			input.task, input.attempt, input.lease.Node)
	}
	free := state.free[input.lease.Node]
	if len(free) != 0 {
		slot := free[len(free)-1]
		state.free[input.lease.Node] = free[:len(free)-1]
		slot.inUse = true
		input.lease.onSettle = func(reason string) {
			if reason != "" {
				return
			}
			state.mu.Lock()
			if slot.inUse {
				slot.inUse = false
				state.free[input.lease.Node] = append(state.free[input.lease.Node], slot)
			}
			state.mu.Unlock()
		}
		return claimedReservation{attempt: reserved.attempts[input.attempt-1], slot: slot,
			prior: slot.oid, next: slot.sequence + 1}, nil
	}
	return claimedReservation{}, fmt.Errorf("execution: %s has no free dispatch slot on %s", input.task, input.lease.Node)
}

func (c *Coordinator) commitSlotNotice(ctx context.Context, node string,
	claimed claimedReservation, oid string) {
	state := c.reservations
	state.mu.Lock()
	claimed.slot.oid = oid
	claimed.slot.sequence = claimed.next
	state.mu.Unlock()
	c.recordOwnedRef(ctx, ownedRefStep{
		node: node, branch: claimed.slot.branch, oid: oid, parent: claimed.prior})
}

type endpointBatch struct {
	mailbox *GitMailbox
	nodes   []string
	refs    map[string]string
	// last are refs created with the final batch of refs, so none of them
	// is ever seen before every ref of refs: a graph root that enumerates
	// the task refs is never ahead of one of them.
	last map[string]string
}

func (c *Coordinator) createInitialRefs(ctx context.Context, endpoint string,
	batch *endpointBatch) error {
	for _, refs := range batch.split() {
		for _, ref := range refs {
			c.recordOwnedRef(ctx, ownedRefStep{node: batch.nodes[0], branch: ref.Branch, oid: ref.OID})
		}
		if err := batch.mailbox.remote.PushCreateAtomic(ctx, endpoint, refs); err != nil {
			if verifyErr := c.verifyInitialRefs(ctx, endpoint, batch.mailbox, refs); verifyErr != nil {
				return fmt.Errorf("execution: initializing task branches on %s: %w: %w",
					gitx.RedactURL(endpoint), err, verifyErr)
			}
		}
	}
	return nil
}

// split orders the batch's refs by name into atomic pushes of at most
// gitx.MaxTransportBatch refs, and puts its last refs into the final push
// when they fit there, or into one push of their own after it.
func (b *endpointBatch) split() [][]gitx.CreateRef {
	var pushes [][]gitx.CreateRef
	for _, refs := range []map[string]string{b.refs, b.last} {
		names := slices.Sorted(maps.Keys(refs))
		for _, branch := range names {
			final := len(pushes) - 1
			if final < 0 || len(pushes[final]) == gitx.MaxTransportBatch {
				pushes = append(pushes, nil)
				final++
			}
			pushes[final] = append(pushes[final], gitx.CreateRef{Branch: branch, OID: refs[branch]})
		}
	}
	return pushes
}

// verifyInitialRefs accepts an ambiguous or aliased create only when every
// exact branch already points at the very signed object this run prepared.
func (c *Coordinator) verifyInitialRefs(ctx context.Context, endpoint string,
	mailbox *GitMailbox, refs []gitx.CreateRef) error {
	for _, ref := range refs {
		heads, err := mailbox.remote.ListRemoteHeads(ctx, endpoint, "refs/heads/"+ref.Branch)
		if err != nil {
			return err
		}
		matched := false
		for _, head := range heads {
			if head.Name != ref.Branch {
				continue
			}
			if head.OID != ref.OID {
				return fmt.Errorf("%s has a foreign object", ref.Branch)
			}
			matched = true
		}
		if !matched {
			return fmt.Errorf("%s is absent", ref.Branch)
		}
	}
	return nil
}
