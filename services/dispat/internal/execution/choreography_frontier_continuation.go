// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"fmt"
	"slices"
)

// Continuation targets (SPEC §28.3). A node that finishes a task may name one
// more task of the run with its Result. The first node admits the task a node
// can claim that the Result's package settlement makes ready, when it makes
// exactly one such task, or the task its share (chooseFrontierShare, with no
// put-backs counted) assigns to the node. The node names the first where its
// feed shows it and it may run it, and otherwise its share, so a feed that
// lags behind the first node's costs nothing. The node picks its share with
// its own put-back counts, so the two picks can differ; the first node then
// refuses and the node proposes as usual, one refusal per finished task.
const (
	frontierContinuationReadiedEdgeCount = 1
	frontierContinuationSingleTask       = 1
	frontierContinuationNoTask           = ""
	frontierContinuationFound            = true
	frontierContinuationMissing          = false
	frontierContinuationApplied          = true
	frontierContinuationNotApplied       = false
	frontierContinuationReadiedAlone     = true
	frontierContinuationShare            = false

	frontierContinuationStateError    = "execution: continuation target is not a ready task of this frontier"
	frontierContinuationClaimError    = "execution: the signed feed claims the continuation target for another pickup"
	frontierContinuationNotReadyError = "execution: continuation claim names a task whose predecessors are not final"
	frontierContinuationUnnamedError  = "execution: the signed feed claims the continuation without naming the package settlement transaction of its Result"
)

// ContinuationTarget names the task a continuation of the finished task may
// claim, whether it is the one task the settlement makes ready (otherwise it
// is the node's share), and whether there is one. isProposable answers
// whether the node may propose a task at all (no proposal of its own
// pending, not parked).
func (f *ChoreographyFrontier) ContinuationTarget(finished string, isProposable func(string) bool) (string, bool, bool) {
	task := f.tasks[finished]
	if task == nil || f.failed || f.stopped || f.sealed || f.draining || !f.initialized || !f.started ||
		!f.isSettlementOpenToContinuation(task) {
		return frontierContinuationNoTask, frontierContinuationShare, frontierContinuationMissing
	}
	readied := f.claimableReadied(task)
	if len(readied) == frontierContinuationSingleTask && f.isContinuationCandidate(readied[0], isProposable) {
		return readied[0], frontierContinuationReadiedAlone, frontierContinuationFound
	}
	pick, found := f.continuationShare(readied, task.sharePreviousClaim, func(name string) bool {
		return name != finished && isProposable(name)
	})
	if !found || !f.isContinuationTargetable(f.tasks[pick].spec) || !f.isPreparedByItsSettlement(pick, readied) {
		return frontierContinuationNoTask, frontierContinuationShare, frontierContinuationMissing
	}
	return pick, frontierContinuationShare, frontierContinuationFound
}

// isPreparedByItsSettlement answers whether a share task that needs a
// prepared input has one by the settlement transaction: prepared already,
// or made ready by that transaction, which prepares it. A task held back
// from preparation, as by a native writer of what it reads, is refused as a
// continuation, so the node does not send one.
func (f *ChoreographyFrontier) isPreparedByItsSettlement(name string, readied []string) bool {
	task := f.tasks[name]
	return !task.spec.NeedsPreparedInput || task.preparedInputOID != frontierAbsentPreparedInputOID ||
		slices.Contains(readied, name)
}

// isSettlementOpenToContinuation answers whether the finished task's package
// settlement transaction, the only place a continuation is admitted, can
// follow its terminal: only for a task of a package the first node does not
// settle with the terminal itself.
func (f *ChoreographyFrontier) isSettlementOpenToContinuation(task *choreographyFrontierTask) bool {
	return f.graphRootOID != frontierNoGraphRootOID && task.spec.Package != frontierNoPackage &&
		!task.spec.ExecutorOwned
}

// claimableReadied names the children whose last held edge the finished
// task's settlement releases and that a node can claim: the first node
// counts only those for the "exactly one task made ready" rule, so an
// executor-owned stage or a virtual task never decides the continuation.
func (f *ChoreographyFrontier) claimableReadied(task *choreographyFrontierTask) []string {
	var readied []string
	for _, name := range task.children {
		child := f.tasks[name]
		if child != nil && child.state != frontierTerminal && child.remaining == frontierContinuationReadiedEdgeCount &&
			!child.spec.Virtual && !child.spec.ExecutorOwned {
			readied = append(readied, name)
		}
	}
	slices.Sort(readied)
	return readied
}

// IsTaskPackageSettled answers whether the feed shows the task's package
// settled: by its terminal, or by the package settlement transaction that
// followed it. No later transaction can then carry its continuation.
func (f *ChoreographyFrontier) IsTaskPackageSettled(name string) bool {
	task := f.tasks[name]
	return task != nil && task.state == frontierTerminal && task.packageSettled
}

// continuationShare is the node's share of the tasks that are ready now or
// that the settlement makes ready, prepared ones first, as spreadHead orders
// them with this node's own put-back counts, counted from since, the feed
// sequence of this node's claim before the finished task's.
func (f *ChoreographyFrontier) continuationShare(readied []string, since uint64,
	isProposable func(string) bool) (string, bool) {
	var ready, prepared []frontierShareCandidate
	for _, name := range f.order {
		task := f.tasks[name]
		isReady := task.remaining == frontierNoPredecessors || slices.Contains(readied, name)
		if !isReady || task.state != frontierReady || task.spec.Virtual || task.spec.ExecutorOwned ||
			!f.isEligible(task.spec) || !isProposable(name) {
			continue
		}
		candidate := frontierShareCandidate{task: name, pathLength: task.pathLength,
			putBackCount: task.putBackCount, weight: task.spec.Weight, eligibleNodes: task.spec.EligibleNodes}
		ready = append(ready, candidate)
		if task.preparedInputOID != frontierAbsentPreparedInputOID {
			prepared = append(prepared, candidate)
		}
	}
	pool := ready
	if len(prepared) != frontierSpreadNoShare {
		pool = prepared
	}
	slices.SortFunc(pool, compareFrontierShareCandidates)
	pick := chooseFrontierShare(pool, f.node, f.shareTakerSince(since))
	if pick == frontierShareNoEntry {
		return frontierContinuationNoTask, frontierContinuationMissing
	}
	return pool[pick].task, frontierContinuationFound
}

func (f *ChoreographyFrontier) isContinuationCandidate(name string, isProposable func(string) bool) bool {
	task := f.tasks[name]
	return task != nil && task.state == frontierReady && !task.spec.Virtual && !task.spec.ExecutorOwned &&
		f.isEligible(task.spec) && isProposable(name) && f.isContinuationTargetable(task.spec)
}

// isContinuationTargetable excludes the tasks whose input identity the node
// cannot verify from the feed alone: a pinned input identity needs the
// node's own derived frame, and a virtual predecessor has no terminal object.
func (f *ChoreographyFrontier) isContinuationTargetable(spec ChoreographyTaskSpec) bool {
	if spec.IsInputIdentityPinned() {
		return false
	}
	return !slices.ContainsFunc(spec.Predecessors, func(name string) bool {
		predecessor := f.tasks[name]
		return predecessor == nil || predecessor.spec.Virtual
	})
}

// SelectContinuation marks the continuation target locally pending, as
// SelectReady does for an ordinary proposal, whether or not it is ready yet.
func (f *ChoreographyFrontier) SelectContinuation(name string) (ChoreographyReadyTask, error) {
	task := f.tasks[name]
	if task == nil || task.state != frontierReady {
		return ChoreographyReadyTask{}, fmt.Errorf(frontierContinuationStateError)
	}
	task.state = frontierPending
	task.preparedSinceSelection = frontierFrameNotPrepared
	return ChoreographyReadyTask{Spec: task.spec, Attempt: task.attempt}, nil
}

// ReturnContinuation undoes SelectContinuation after the continuation was
// refused or not answered. The task is not counted as put back: the node did
// not pass it over, the first node declined it. A refusal event the feed
// already applied may have requeued it; then only its refusal mark goes.
func (f *ChoreographyFrontier) ReturnContinuation(name string) {
	task := f.tasks[name]
	if task == nil {
		return
	}
	task.refusedNotReady = frontierNotReadyCleared
	if task.state != frontierPending {
		return
	}
	task.state = frontierReady
	if task.remaining == frontierNoPredecessors {
		f.ready = append(f.ready, name)
	}
}

// ContinuationTipOID is the target's signed task tip the proposal expects.
func (f *ChoreographyFrontier) ContinuationTipOID(name string) string {
	if task := f.tasks[name]; task != nil {
		return task.tipOID
	}
	return frontierNoTaskOID
}

// ChoreographyContinuationClaim names a continuation's claim in the feed:
// the claimed task, the pickup and claim commit, and the finished task whose
// Result the continuation accompanied.
type ChoreographyContinuationClaim struct {
	Task, PickupID, ClaimOID, FinishedTask string
}

// ContinuationClaimInputs derives the input identity a granted continuation's
// claim must bind, once the feed has applied that claim: the inputs digest
// and predecessor identities from the predecessors' signed terminals, and the
// signed preparation. It answers false while the feed has not reached it.
func (f *ChoreographyFrontier) ContinuationClaimInputs(claim ChoreographyContinuationClaim) (string, ChoreographyTaskBindings, bool, error) {
	name, pickupID, claimOID := claim.Task, claim.PickupID, claim.ClaimOID
	task := f.tasks[name]
	if task == nil {
		return frontierNoInputsDigest, ChoreographyTaskBindings{}, frontierContinuationNotApplied,
			fmt.Errorf(frontierContinuationStateError)
	}
	if task.pickups[pickupID] == nil {
		return frontierNoInputsDigest, ChoreographyTaskBindings{}, frontierContinuationNotApplied, nil
	}
	if task.pickups[pickupID].claimOID != claimOID {
		return frontierNoInputsDigest, ChoreographyTaskBindings{}, frontierContinuationNotApplied,
			fmt.Errorf(frontierContinuationClaimError)
	}
	if settled, isSettlement := f.packageSettlements[task.pickups[pickupID].settlementLedgerOID]; !isSettlement ||
		settled != claim.FinishedTask {
		return frontierNoInputsDigest, ChoreographyTaskBindings{}, frontierContinuationNotApplied,
			fmt.Errorf(frontierContinuationUnnamedError)
	}
	finality := make([]ChoreographyInputFinality, frontierInitialInputCount, len(task.spec.Predecessors))
	ids := make([]string, frontierInitialInputCount, len(task.spec.Predecessors))
	for _, predecessorName := range task.spec.Predecessors {
		predecessor := f.tasks[predecessorName]
		if predecessor == nil || predecessor.state != frontierTerminal || predecessor.spec.Virtual ||
			predecessor.terminal.TaskOID == frontierNoTaskOID {
			return frontierNoInputsDigest, ChoreographyTaskBindings{}, frontierContinuationNotApplied,
				fmt.Errorf(frontierContinuationNotReadyError)
		}
		finality = append(finality, ChoreographyInputFinality{Task: predecessorName,
			OID: predecessor.terminal.TaskOID, Succeeded: predecessor.terminal.Succeeded})
		ids = append(ids, choreographyPredecessorIdentity(predecessor.terminal.OutputOID, predecessor.terminal.TaskOID))
	}
	digest, err := ChoreographyReadyInputsDigest(f.binding, name, finality)
	if err != nil {
		return frontierNoInputsDigest, ChoreographyTaskBindings{}, frontierContinuationNotApplied, err
	}
	return digest, ChoreographyTaskBindings{PredecessorResultOIDs: ids, PreparedInputOID: task.preparedInputOID},
		frontierContinuationApplied, nil
}
