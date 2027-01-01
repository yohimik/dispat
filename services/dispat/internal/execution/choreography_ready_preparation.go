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
//
// A task is not prepared ahead while a native writer that it does not precede
// can still write a folder its inputs are compared over: the earlier snapshot
// would miss that write where a snapshot taken at the first proposal could
// hold it. A native writer of an unrelated folder does not hold it back,
// because §28.3 lets no unrelated native write invalidate its Result.
//
// The preparer keeps its candidates up to date from the ledger: each pass
// reads only the events appended since the last one and re-evaluates the
// tasks they name, their children and a settled package's tasks, so a pass
// costs the changed tasks rather than every ready task against every writer.

import (
	"context"
	"github.com/yohimik/kit/pkg/logger"
	"slices"
)

const (
	// choreographyPreparationLookAheadCount is how many ready tasks the first
	// node prepares beyond the free node capacity: one, so a node that frees
	// a slot finds a prepared task even while another slot's task is being
	// prepared.
	choreographyPreparationLookAheadCount = 1
	choreographyPreparationNoCapacity     = 0
	choreographyPreparationNoBlockers     = 0
	choreographyPreparationNoEntries      = 0
	choreographyPreparationFirstCandidate = 0
	// choreographyPreparationBeforeEvents is the sequence a candidate found
	// outside the application of one event is recorded at.
	choreographyPreparationBeforeEvents   uint64 = 0
	choreographyPreparationLogTaskField          = "task"
	choreographyPreparationLogTasksField         = "tasks"
	choreographyPreparationLogHeldField          = "heldByWriters"
	choreographyPreparationLogWriterField        = "writers"
	choreographyPreparedAheadMessage             = "a ready task's inputs were prepared before its first proposal"
	choreographyPreparationFailedMessage         = "a ready task's inputs could not be prepared ahead; its first proposal prepares them"
	choreographyPreparationStartedMessage        = "the first node prepares ready tasks ahead once no native writer can still write what they read"
	choreographyPreparationFeedMessage           = "the ledger feed could not be read; every task's preparation state is evaluated again"
)

// choreographyReadyPreparation is the preparer's own state. The broker mutex
// guards it.
type choreographyReadyPreparation struct {
	// order is every executable task in a fixed order, and position each
	// task's index in it.
	order    []string
	position map[string]int
	// packageTasks names each package's executable tasks: a settled package
	// outcome changes all of them at once.
	packageTasks map[string][]string
	// candidates are the positions, in order, of the tasks that are ready,
	// unclaimed, unprepared and held back by no writer.
	candidates []int
	// prepared names the ready, unclaimed tasks that already carry a
	// preparation event; they count against the preparation limit.
	prepared map[string]bool
	// blockers counts, for each task, the unfinished native writers it does
	// not precede that can write a folder its inputs are compared over;
	// blocks names, for each writer, the tasks it holds back.
	blockers map[string]int
	blocks   map[string][]string
	// isWriterEnded marks the writers whose terminal was applied to blockers.
	isWriterEnded map[string]bool
	writers       map[string]bool
	// isDeclined marks tasks whose ahead preparation failed for their
	// current attempt; their first proposal prepares them as before.
	isDeclined map[string]int
	// cursor is the ledger position the preparer has applied; when the feed
	// cannot be read it evaluates every task again and starts over.
	cursor        ChoreographyEventCursor
	isCursorKnown bool
	// applyingSequence is the sequence of the event being applied, and
	// candidateSince, by position, the sequence of the event that made each
	// candidate one; a candidate found by a full evaluation counts as one
	// since before every event.
	applyingSequence uint64
	candidateSince   map[int]uint64
	// evaluations counts how often a task's preparation state was evaluated
	// and writerChecks how often a writer's end was applied to a task it held
	// back: the work the passes do (BenchmarkReadyPreparationPasses).
	evaluations  int
	writerChecks int
}

// RunReadyPreparation prepares ready tasks until ctx ends. Each pass runs
// after a durable event: readiness, claims and free capacity change only
// with one. scopes says which folders tasks read and native writers write;
// without it every writer is taken to write what every task reads.
func (b *FirstNodeBroker) RunReadyPreparation(ctx context.Context, scopes ChoreographyPreparationScopex) {
	if b == nil || b.resolveBindings == nil {
		return
	}
	b.mu.Lock()
	b.startPreparationLocked(ctx, scopes)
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

// startPreparationLocked evaluates every task once and publishes what can
// make a preparation due.
func (b *FirstNodeBroker) startPreparationLocked(ctx context.Context, scopes ChoreographyPreparationScopex) {
	b.preparation = newChoreographyReadyPreparation(b.tasks, scopes)
	readies := newChoreographyPreparationReadiers(b.tasks)
	if announced := b.readiesPreparation.Load(); announced != nil {
		readies.isStart = announced.isStart
	}
	b.readiesPreparation.Store(&readies)
	// The tasks ready now became ready at the latest with the execution
	// start, so a node that has not read it yet waits for their preparation.
	b.preparation.applyingSequence = b.executionStartSequence
	b.refreshPreparationLocked(ctx)
	b.preparation.applyingSequence = choreographyPreparationBeforeEvents
	b.logPreparationStartLocked()
}

func newChoreographyReadyPreparation(tasks map[string]*indexedChoreographyTask,
	scopes ChoreographyPreparationScopex) *choreographyReadyPreparation {
	preparation := &choreographyReadyPreparation{position: make(map[string]int),
		packageTasks: make(map[string][]string), prepared: make(map[string]bool),
		blockers: make(map[string]int), blocks: make(map[string][]string),
		isWriterEnded: make(map[string]bool), writers: make(map[string]bool), isDeclined: make(map[string]int),
		candidateSince: make(map[int]uint64)}
	for name, task := range tasks {
		if task.spec.Virtual {
			continue
		}
		preparation.order = append(preparation.order, name)
		if task.spec.ExecutorOwned && task.spec.Kind != KindRun {
			preparation.writers[name] = true
		}
	}
	slices.Sort(preparation.order)
	for index, name := range preparation.order {
		preparation.position[name] = index
		pkg := tasks[name].spec.Package
		preparation.packageTasks[pkg] = append(preparation.packageTasks[pkg], name)
	}
	preparation.collectBlockers(tasks, scopes)
	return preparation
}

// collectBlockers counts, once per run, the writers that hold back each task
// that could be prepared ahead: unfinished, not preceded by the task, and
// able to write a folder the task reads.
func (p *choreographyReadyPreparation) collectBlockers(tasks map[string]*indexedChoreographyTask,
	scopes ChoreographyPreparationScopex) {
	writerFolders := newChoreographyWriterFolders()
	for writer := range p.writers {
		if tasks[writer].terminal {
			continue
		}
		writerFolders.add(writer, resolveChoreographyWriteFolders(scopes, tasks[writer].spec))
	}
	writerFolders.seal()
	descendants := newChoreographyDescendants(tasks)
	for _, name := range p.order {
		task := tasks[name]
		if !isChoreographyAheadPreparable(task.spec) || task.terminal {
			continue
		}
		meeting := make(map[string]bool)
		for _, folder := range resolveChoreographyReadFolders(scopes, task.spec) {
			writerFolders.collectMeeting(folder.sortExcept(), meeting)
		}
		descendants.mark(name)
		for writer := range meeting {
			if descendants.isMarked(writer) {
				continue
			}
			p.blockers[name]++
			p.blocks[writer] = append(p.blocks[writer], name)
		}
	}
}

func resolveChoreographyReadFolders(scopes ChoreographyPreparationScopex, spec ChoreographyTaskSpec) []ChoreographyFolder {
	if scopes == nil {
		return choreographyEverywhere
	}
	if folders, ok := scopes.ResolveReadFolders(spec); ok {
		return folders
	}
	return choreographyEverywhere
}

func resolveChoreographyWriteFolders(scopes ChoreographyPreparationScopex, spec ChoreographyTaskSpec) []ChoreographyFolder {
	if scopes == nil {
		return choreographyEverywhere
	}
	if folders, ok := scopes.ResolveWriteFolders(spec); ok {
		return folders
	}
	return choreographyEverywhere
}

// isChoreographyAheadPreparable is whether a task's kind and placement let
// the first node prepare it ahead at all.
func isChoreographyAheadPreparable(spec ChoreographyTaskSpec) bool {
	return spec.NeedsPreparedInput && !spec.ExecutorOwned && !spec.LocalAuthority && !spec.Virtual &&
		spec.TemplateDigest != choreographyBrokerAbsentState
}

// choreographyDescendants marks the tasks one task precedes, reusing one
// mark per task across tasks.
type choreographyDescendants struct {
	tasks      map[string]*indexedChoreographyTask
	marks      map[string]int
	generation int
}

func newChoreographyDescendants(tasks map[string]*indexedChoreographyTask) *choreographyDescendants {
	return &choreographyDescendants{tasks: tasks, marks: make(map[string]int, len(tasks))}
}

func (d *choreographyDescendants) mark(name string) {
	d.generation++
	queue := slices.Clone(d.tasks[name].children)
	for len(queue) > choreographyPreparationNoEntries {
		next := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if d.marks[next] == d.generation || d.tasks[next] == nil {
			continue
		}
		d.marks[next] = d.generation
		queue = append(queue, d.tasks[next].children...)
	}
}

func (d *choreographyDescendants) isMarked(name string) bool {
	return d.marks[name] == d.generation
}

func (b *FirstNodeBroker) logPreparationStartLocked() {
	held := choreographyPreparationNoBlockers
	for _, count := range b.preparation.blockers {
		if count > choreographyPreparationNoBlockers {
			held++
		}
	}
	if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(choreographyPreparationStartedMessage,
			logger.Int(choreographyPreparationLogTasksField, len(b.preparation.order)),
			logger.Int(choreographyPreparationLogWriterField, len(b.preparation.writers)),
			logger.Int(choreographyPreparationLogHeldField, held))
	}
}

// prepareReadyTasks prepares candidates one at a time until none is left or
// the look-ahead bound is reached.
func (b *FirstNodeBroker) prepareReadyTasks(ctx context.Context) {
	for ctx.Err() == nil {
		b.mu.Lock()
		name, ok := b.nextPreparationAfterEventsLocked(ctx)
		b.mu.Unlock()
		if !ok {
			return
		}
		err := b.prepareReadyTask(ctx, name)
		b.mu.Lock()
		if task := b.tasks[name]; task != nil && !task.frameReady {
			// A task left unprepared, whatever the reason, is its first
			// proposal's to prepare; the preparer does not try it again.
			b.preparation.isDeclined[name] = task.attempt
		}
		b.evaluatePreparationLocked(name)
		b.mu.Unlock()
		if err != nil {
			if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
				outputLog.Debug(choreographyPreparationFailedMessage,
					logger.Err(err),
					logger.Str(choreographyPreparationLogTaskField, name))
			}
		}
	}
}

// nextPreparationAfterEventsLocked applies the events appended since the last
// pass and answers the next task to prepare.
func (b *FirstNodeBroker) nextPreparationAfterEventsLocked(ctx context.Context) (string, bool) {
	b.applyPreparationEventsLocked(ctx)
	return b.nextPreparationCandidateLocked(ctx)
}

// applyPreparationEventsLocked re-evaluates the tasks the ledger events since
// the last pass changed.
func (b *FirstNodeBroker) applyPreparationEventsLocked(ctx context.Context) {
	preparation := b.preparation
	if !preparation.isCursorKnown {
		b.refreshPreparationLocked(ctx)
		return
	}
	for {
		page, err := b.persist.ReadEvents(ctx, preparation.cursor, choreographyLedgerPageMaxEvents)
		if err != nil {
			if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
				outputLog.Debug(choreographyPreparationFeedMessage,
					logger.Err(err))
			}
			b.refreshPreparationLocked(ctx)
			return
		}
		for _, event := range page.Events {
			if !event.repeatedSettlement {
				preparation.applyingSequence = event.Sequence
				b.touchPreparationEventLocked(event)
			}
		}
		preparation.applyingSequence = choreographyPreparationBeforeEvents
		preparation.cursor = page.Cursor
		if !page.More {
			return
		}
	}
}

// refreshPreparationLocked evaluates every task and moves the feed past every
// event already appended, all of which the evaluation reflects.
func (b *FirstNodeBroker) refreshPreparationLocked(ctx context.Context) {
	preparation := b.preparation
	for _, name := range preparation.order {
		b.evaluatePreparationLocked(name)
	}
	cursor := ChoreographyEventCursor{}
	for {
		page, err := b.persist.ReadEvents(ctx, cursor, choreographyLedgerPageMaxEvents)
		if err != nil {
			preparation.isCursorKnown = false
			return
		}
		cursor = page.Cursor
		if !page.More {
			preparation.cursor, preparation.isCursorKnown = cursor, true
			return
		}
	}
}

func (b *FirstNodeBroker) touchPreparationEventLocked(event ChoreographyEvent) {
	if event.Package != choreographyBrokerAbsentState {
		for _, name := range b.preparation.packageTasks[event.Package] {
			b.evaluatePreparationLocked(name)
		}
	}
	b.touchPreparationTaskLocked(event.Task)
	for _, name := range event.AffectedTasks {
		b.touchPreparationTaskLocked(name)
	}
}

// touchPreparationTaskLocked evaluates a task and the tasks its end can make
// ready, through virtual tasks, which complete without an event of their own.
func (b *FirstNodeBroker) touchPreparationTaskLocked(name string) {
	task := b.tasks[name]
	if task == nil {
		return
	}
	b.evaluatePreparationLocked(name)
	for _, childName := range task.children {
		child := b.tasks[childName]
		if child == nil {
			continue
		}
		if child.spec.Virtual {
			b.touchPreparationTaskLocked(childName)
			continue
		}
		b.evaluatePreparationLocked(childName)
	}
}

// evaluatePreparationLocked brings one task's place in the candidates and the
// prepared set up to date, and releases the tasks an ended writer held back.
func (b *FirstNodeBroker) evaluatePreparationLocked(name string) {
	preparation := b.preparation
	task := b.tasks[name]
	position, known := preparation.position[name]
	if task == nil || !known {
		return
	}
	preparation.evaluations++
	if preparation.writers[name] && task.terminal && !preparation.isWriterEnded[name] {
		preparation.isWriterEnded[name] = true
		for _, held := range preparation.blocks[name] {
			preparation.writerChecks++
			preparation.blockers[held]--
			b.evaluatePreparationLocked(held)
		}
	}
	isOpen := !task.terminal && task.remaining == choreographyBrokerNoClaimableEdges &&
		task.claim == choreographyBrokerAbsentState
	if isOpen && task.frameReady {
		preparation.prepared[name] = true
	} else {
		delete(preparation.prepared, name)
	}
	preparation.setCandidate(position, isOpen && !task.frameReady && b.isPreparationCandidateLocked(task))
}

func (p *choreographyReadyPreparation) setCandidate(position int, isCandidate bool) {
	index, found := slices.BinarySearch(p.candidates, position)
	if isCandidate && !found {
		p.candidates = slices.Insert(p.candidates, index, position)
		p.candidateSince[position] = p.applyingSequence
		return
	}
	if !isCandidate && found {
		p.candidates = slices.Delete(p.candidates, index, index+1)
		delete(p.candidateSince, position)
	}
}

// isPreparationCandidateLocked is everything about a ready, unclaimed task
// that the events keep current: its kind and placement, its offer and fence,
// its package's outcome, a declined attempt and the writers holding it back.
func (b *FirstNodeBroker) isPreparationCandidateLocked(task *indexedChoreographyTask) bool {
	spec := task.spec
	if !isChoreographyAheadPreparable(spec) ||
		task.offeredNode != choreographyBrokerAbsentState || task.queueFence != choreographyBrokerAbsentState ||
		task.preparedBlockedBy != choreographyBrokerAbsentState || b.packageDead(spec.Package) ||
		b.preparation.blockers[spec.Task] > choreographyPreparationNoBlockers {
		return false
	}
	attempt, declined := b.preparation.isDeclined[spec.Task]
	return !declined || attempt != task.attempt
}

// nextPreparationCandidateLocked is the first candidate in the fixed order
// that may be prepared now, while fewer tasks are prepared and unclaimed than
// could be claimed at once.
func (b *FirstNodeBroker) nextPreparationCandidateLocked(ctx context.Context) (string, bool) {
	if !b.executionStarted || b.stopping || b.sealed || b.invalidated || b.fault != nil {
		return choreographyBrokerAbsentState, false
	}
	preparation := b.preparation
	for len(preparation.candidates) > choreographyPreparationNoEntries {
		name := preparation.order[preparation.candidates[choreographyPreparationFirstCandidate]]
		task := b.tasks[name]
		if !b.isPreparableLocked(ctx, task) {
			preparation.setCandidate(preparation.position[name], false)
			continue
		}
		return name, len(preparation.prepared) < b.preparationLimitLocked(task.spec.Budget)
	}
	return choreographyBrokerAbsentState, false
}

// choreographyPreparationReadiers names the events that can make a task
// ready that the preparer prepares ahead: the end of one of tasks, or, where
// isStart, the execution start, which readies such a task with no unfinished
// predecessor.
type choreographyPreparationReadiers struct {
	tasks   map[string]bool
	isStart bool
}

func newChoreographyPreparationReadiers(tasks map[string]*indexedChoreographyTask) choreographyPreparationReadiers {
	readiers := choreographyPreparationReadiers{tasks: collectChoreographyPreparationReadiers(tasks)}
	for _, task := range tasks {
		if task.remaining == choreographyBrokerNoClaimableEdges && !task.terminal &&
			isChoreographyAheadPreparable(task.spec) {
			readiers.isStart = true
			break
		}
	}
	return readiers
}

// announceReadyPreparationLocked tells feed readers, at the execution start,
// that the preparer is about to prepare the tasks the start makes ready: the
// first node starts it right after the start is signed, and a node reading
// the start in between would otherwise propose those tasks before their
// preparation and be refused as stale.
func (b *FirstNodeBroker) announceReadyPreparationLocked() {
	if b.resolveBindings == nil || b.readiesPreparation.Load() != nil {
		return
	}
	readies := newChoreographyPreparationReadiers(b.tasks)
	b.readiesPreparation.Store(&readies)
}

// IsPreparationDueAfter reports whether the preparer is about to sign, or is
// signing, the preparation of a task that an event after the cursor made
// ready. A node that reads the feed in between proposes that task before its
// preparation and is refused as stale (§28.3), so a feed read waits for the
// preparation (see awaitPreparation).
//
// The answer is cheap where nothing can be due: no event after the cursor
// names a task whose end can ready a task prepared ahead, which the graph
// decides, and then no lock is taken. Otherwise it needs the broker mutex,
// which a claim decision holds for a whole ledger write; a busy mutex answers
// true, and the reader asks again shortly, within its bounded hold.
func (b *FirstNodeBroker) IsPreparationDueAfter(ctx context.Context, cursor ChoreographyEventCursor) bool {
	if b == nil {
		return false
	}
	readies := b.readiesPreparation.Load()
	if readies == nil || !b.isReadyingEventAfter(ctx, *readies, cursor) {
		return false
	}
	if !b.mu.TryLock() {
		return true
	}
	defer b.mu.Unlock()
	return b.isPreparationDueAfterLocked(ctx, cursor.Sequence)
}

// isPreparationDueAfterLocked is the decision of IsPreparationDueAfter: the
// next task the preparer would prepare now became a candidate by an event
// after the sequence.
func (b *FirstNodeBroker) isPreparationDueAfterLocked(ctx context.Context, sequence uint64) bool {
	if b.preparation == nil {
		readies := b.readiesPreparation.Load()
		return readies != nil && readies.isStart
	}
	name, ok := b.nextPreparationAfterEventsLocked(ctx)
	if !ok {
		return false
	}
	return b.preparation.candidateSince[b.preparation.position[name]] > sequence
}

// isReadyingEventAfter reports whether an event after the cursor names a
// task whose end can ready a task the preparer prepares ahead, or is the
// execution start that readies one.
func (b *FirstNodeBroker) isReadyingEventAfter(ctx context.Context, readies choreographyPreparationReadiers,
	cursor ChoreographyEventCursor) bool {
	page, err := b.persist.ReadEvents(ctx, cursor, choreographyLedgerPageMaxEvents)
	if err != nil {
		return false
	}
	for _, event := range page.Events {
		if readies.tasks[event.Task] || readies.isStart && event.Kind == ChoreographyExecutionStarted {
			return true
		}
		for _, name := range event.AffectedTasks {
			if readies.tasks[name] {
				return true
			}
		}
	}
	return false
}

// collectChoreographyPreparationReadiers names the tasks with a child,
// directly or through virtual tasks, that the preparer prepares ahead.
func collectChoreographyPreparationReadiers(tasks map[string]*indexedChoreographyTask) map[string]bool {
	readies := make(map[string]bool)
	for name, task := range tasks {
		queue := slices.Clone(task.children)
		seen := make(map[string]bool)
		for len(queue) > choreographyPreparationNoEntries {
			next := queue[len(queue)-1]
			queue = queue[:len(queue)-1]
			child := tasks[next]
			if child == nil || seen[next] {
				continue
			}
			seen[next] = true
			if child.spec.Virtual {
				queue = append(queue, child.children...)
				continue
			}
			if isChoreographyAheadPreparable(child.spec) {
				readies[name] = true
				break
			}
		}
	}
	return readies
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

// isPreparableLocked answers whether a candidate may be prepared now: it is
// still ready, unclaimed and unprepared, still a candidate, the release's
// outcome policy keeps its package, and its ready inputs are known.
func (b *FirstNodeBroker) isPreparableLocked(ctx context.Context, task *indexedChoreographyTask) bool {
	b.preparation.evaluations++
	spec := task.spec
	if task.terminal || task.remaining != choreographyBrokerNoClaimableEdges ||
		task.claim != choreographyBrokerAbsentState || task.frameReady || !b.isPreparationCandidateLocked(task) {
		return false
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
	ctx = withLedgerReadStep(ctx)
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
	if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(choreographyPreparedAheadMessage,
			logger.Str(choreographyPreparationLogTaskField, name))
	}
	return nil
}
