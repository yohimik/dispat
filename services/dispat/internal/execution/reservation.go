// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// The coordination refs a run creates on each node's mailbox before its first
// task, and the fixed-size dispatch slots among them.

import (
	"context"
	"errors"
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

type dispatchSlot struct {
	branch   string
	oid      string
	sequence uint64
	inUse    bool
}

type reservationState struct {
	mu   sync.Mutex
	free map[string][]*dispatchSlot
}

type endpointBatch struct {
	mailbox *GitMailbox
	nodes   []string
	refs    map[string]string
	// last are refs created with the final batch of refs, so none of them
	// is ever seen before every ref of refs: a graph root that enumerates
	// the task refs is never ahead of one of them.
	last map[string]string
	// isStopped, where set, is asked before every atomic push after the
	// first: a push not yet sent has no outcome to settle, so a stop keeps
	// it from being sent.
	isStopped func() bool
}

// errInitialRefsStopped is a create of initial refs stopped between two of
// its atomic pushes; the pushes before it settled.
var errInitialRefsStopped = errors.New("execution: the create of the initial refs was stopped between its pushes")

func (c *Coordinator) createInitialRefs(ctx context.Context, endpoint string,
	batch *endpointBatch) error {
	for index, refs := range batch.split() {
		if index > 0 && batch.isStopped != nil && batch.isStopped() {
			return errInitialRefsStopped
		}
		for _, ref := range refs {
			c.recordOwnedRef(ctx, ownedRefStep{node: batch.nodes[0], branch: ref.Branch, oid: ref.OID})
		}
		if err := batch.mailbox.remote.PushCreateAtomic(ctx, endpoint, refs); err != nil {
			if verifyErr := c.verifyInitialRefs(ctx, endpoint, batch.mailbox, refs); verifyErr != nil {
				return &initialRefsError{refs: refs, err: fmt.Errorf("execution: initializing task branches on %s: %w: %w",
					gitx.RedactURL(endpoint), err, verifyErr)}
			}
		}
	}
	return nil
}

// initialRefsError is a create of initial refs that did not settle, with the
// refs of the atomic push that failed; the pushes before it settled.
type initialRefsError struct {
	refs []gitx.CreateRef
	err  error
}

func (e *initialRefsError) Error() string { return e.err.Error() }
func (e *initialRefsError) Unwrap() error { return e.err }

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
