// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// Ready preparation. A task that needs a prepared input is otherwise prepared
// when a node first proposes it: the first node captures its inputs, signs
// the preparation event, refuses that first proposal as not ready, and the
// node proposes again. The first node instead prepares a task as soon as it
// is ready and could be claimed, so the node's first proposal already binds
// the signed prepared snapshot and is accepted.
//
// SPEC §28.3 fills a template's prepared-input holes "from signed terminal and
// first-node preparation events when ready", and a peer "reads an immutable
// prepared snapshot identified by the signed preparation event". Nothing ties
// the preparation event to a proposal: it is the same event, written by the
// same code (PersistFrameReady, which re-verifies the first node's lock), with
// the same prepared carrier, only earlier. The claim is still validated by
// AcceptClaim against the event's prepared identity.

import (
	"context"
	"slices"
)

const (
	// choreographyPreparationLookAheadCount is how many ready tasks the first
	// node prepares beyond the free node capacity: one, so a node that frees
	// a slot finds a prepared task even while another slot's task is being
	// prepared.
	choreographyPreparationLookAheadCount = 1
	choreographyPreparationNoCapacity     = 0
	choreographyPreparationLogTaskField   = "task"
	choreographyPreparedAheadMessage      = "a ready task's inputs were prepared before its first proposal"
	choreographyPreparationFailedMessage  = "a ready task's inputs could not be prepared ahead; its first proposal prepares them"
)

// choreographyReadyPreparation is the preparer's own state. The broker mutex
// guards it.
type choreographyReadyPreparation struct {
	// order is every executable task in a fixed order, read once per pass.
	order []string
	// writerAncestors names, for each native writer, the tasks that precede
	// it: a native writer can change the inputs of any other task before
	// that task is claimed.
	writerAncestors map[string]map[string]bool
	// isDeclined marks tasks whose ahead preparation failed for their
	// current attempt; their first proposal prepares them as before.
	isDeclined map[string]int
}

// RunReadyPreparation prepares ready tasks until ctx ends. Each pass runs
// after a durable event: readiness, claims and free capacity change only
// with one.
func (b *FirstNodeBroker) RunReadyPreparation(ctx context.Context) {
	if b == nil || b.resolveBindings == nil {
		return
	}
	b.mu.Lock()
	b.preparation = newChoreographyReadyPreparation(b.tasks)
	b.mu.Unlock()
	for ctx.Err() == nil {
		appended := b.EventAppended()
		if appended == nil {
			return
		}
		b.prepareReadyTasks(ctx)
		select {
		case <-ctx.Done():
		case <-appended:
		}
	}
}

func newChoreographyReadyPreparation(tasks map[string]*indexedChoreographyTask) *choreographyReadyPreparation {
	preparation := &choreographyReadyPreparation{writerAncestors: make(map[string]map[string]bool),
		isDeclined: make(map[string]int)}
	for name, task := range tasks {
		if task.spec.Virtual {
			continue
		}
		preparation.order = append(preparation.order, name)
		if task.spec.ExecutorOwned {
			preparation.writerAncestors[name] = collectChoreographyAncestors(tasks, name)
		}
	}
	slices.Sort(preparation.order)
	return preparation
}

func collectChoreographyAncestors(tasks map[string]*indexedChoreographyTask, name string) map[string]bool {
	ancestors := make(map[string]bool)
	queue := slices.Clone(tasks[name].spec.Predecessors)
	for len(queue) > choreographyPreparationNoCapacity {
		next := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if ancestors[next] || tasks[next] == nil {
			continue
		}
		ancestors[next] = true
		queue = append(queue, tasks[next].spec.Predecessors...)
	}
	return ancestors
}

// prepareReadyTasks prepares candidates one at a time until none is left or
// the look-ahead bound is reached.
func (b *FirstNodeBroker) prepareReadyTasks(ctx context.Context) {
	for ctx.Err() == nil {
		b.mu.Lock()
		name, ok := b.nextPreparationCandidateLocked(ctx)
		b.mu.Unlock()
		if !ok {
			return
		}
		if err := b.prepareReadyTask(ctx, name); err != nil {
			b.mu.Lock()
			if task := b.tasks[name]; task != nil {
				b.preparation.isDeclined[name] = task.attempt
			}
			b.mu.Unlock()
			b.log.Debug().Err(err).Str(choreographyPreparationLogTaskField, name).Msg(choreographyPreparationFailedMessage)
		}
	}
}

// nextPreparationCandidateLocked is the first ready task in the fixed order
// that may be prepared now, while fewer tasks are prepared and unclaimed than
// could be claimed at once.
func (b *FirstNodeBroker) nextPreparationCandidateLocked(ctx context.Context) (string, bool) {
	if !b.executionStarted || b.stopping || b.sealed || b.invalidated || b.fault != nil {
		return choreographyBrokerAbsentState, false
	}
	prepared := choreographyPreparationNoCapacity
	candidate := choreographyBrokerAbsentState
	for _, name := range b.preparation.order {
		task := b.tasks[name]
		if task.terminal || task.remaining != choreographyBrokerNoClaimableEdges ||
			task.claim != choreographyBrokerAbsentState {
			continue
		}
		if task.frameReady {
			prepared++
			continue
		}
		if candidate == choreographyBrokerAbsentState && b.isPreparableLocked(ctx, task) {
			candidate = name
		}
	}
	if candidate == choreographyBrokerAbsentState {
		return choreographyBrokerAbsentState, false
	}
	return candidate, prepared < b.preparationLimitLocked(b.tasks[candidate].spec.Budget)
}

// preparationLimitLocked is how many ready tasks may be prepared and
// unclaimed at once: as many as the admitted nodes' slots and the run budget
// can hold at once, plus the look-ahead. It counts slots, not free slots: a
// limit that grew when a slot freed would make the first node sign a
// preparation event exactly when that slot's node proposes its next task,
// and every such event refuses the proposal as stale.
func (b *FirstNodeBroker) preparationLimitLocked(budget string) int {
	slots := choreographyPreparationNoCapacity
	for node, capacity := range b.nodeCaps {
		if b.members[node].Name != choreographyBrokerAbsentState && !b.draining[node] {
			slots += capacity
		}
	}
	return min(slots, b.budgets[budget]) + choreographyPreparationLookAheadCount
}

// isPreparableLocked answers whether a ready, unclaimed task may be prepared
// now: one that needs a prepared input, is not first-only, is not blocked or
// skipped, and whose inputs no native writer can still change before it is
// claimed. A native writer that this task precedes cannot run before it.
func (b *FirstNodeBroker) isPreparableLocked(ctx context.Context, task *indexedChoreographyTask) bool {
	spec := task.spec
	if !spec.NeedsPreparedInput || spec.ExecutorOwned || spec.LocalAuthority ||
		spec.TemplateDigest == choreographyBrokerAbsentState ||
		task.offeredNode != choreographyBrokerAbsentState || task.queueFence != choreographyBrokerAbsentState ||
		task.preparedBlockedBy != choreographyBrokerAbsentState || b.packageDead(spec.Package) {
		return false
	}
	if attempt, declined := b.preparation.isDeclined[spec.Task]; declined && attempt == task.attempt {
		return false
	}
	for writer, ancestors := range b.preparation.writerAncestors {
		if !b.tasks[writer].terminal && !ancestors[spec.Task] {
			return false
		}
	}
	if b.outcomePolicy != nil && spec.Kind != string(KindPrepare) && spec.Package != choreographyBrokerAbsentState {
		skip, _, err := b.outcomePolicy.ShouldSkip(spec.Package)
		if err != nil || skip {
			return false
		}
	}
	return b.ensureReadyInputsDigestLocked(ctx, task) == nil
}

// prepareReadyTask captures one task's inputs outside the broker mutex, as a
// claim does, under the native input lane, then signs its preparation event
// if the task is still ready, unclaimed and unprepared.
func (b *FirstNodeBroker) prepareReadyTask(ctx context.Context, name string) error {
	b.nativeInputLane.RLock()
	defer b.nativeInputLane.RUnlock()
	resolved, err := b.resolveBindings(ctx, name, b.firstNode)
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	task := b.tasks[name]
	if task == nil || task.frameReady || task.terminal || task.remaining != choreographyBrokerNoClaimableEdges ||
		task.claim != choreographyBrokerAbsentState || b.stopping || b.sealed || b.fault != nil ||
		resolved.PreparedInputOID == choreographyBrokerAbsentState {
		return nil
	}
	if err := b.ensureReadyInputsDigestLocked(ctx, task); err != nil {
		return err
	}
	if err := b.persist.PersistFrameReady(ctx, ChoreographyFrameReadyRequest{
		TaskID: name, Attempt: task.attempt, TaskOID: task.tip,
		PreparedInputOID: resolved.PreparedInputOID, InputsDigest: task.inputsDigest}); err != nil {
		b.latchFrameReadyCASFailure(err)
		return err
	}
	task.frameReady, task.preparedInputOID = choreographyBrokerTaskFrameReady, resolved.PreparedInputOID
	b.log.Debug().Str(choreographyPreparationLogTaskField, name).Msg(choreographyPreparedAheadMessage)
	return nil
}
