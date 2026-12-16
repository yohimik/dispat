// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
)

// A claim proposal is bound to the ledger position its node read. Under
// bootstrap protocol 5 the first node admits it at a later head when no
// signed event the claim depends on followed that position (§28.3): no event
// naming its task, no membership event naming its node and no run-level
// event. The marks below make that decision O(1) per claim, without a ledger
// walk; capacity and budget are never judged here, the broker charges them
// against its current counters one admission at a time.

const (
	// ChoreographyDependencyTask names a signed event of the claimed task
	// after the claim's ledger position.
	ChoreographyDependencyTask = "task"
	// ChoreographyDependencyMembership names a membership event of the
	// proposing node after the claim's ledger position.
	ChoreographyDependencyMembership = "membership"
	// ChoreographyDependencyRun names a run-level event (execution start,
	// input invalidation, stopping, sealing) after the claim's position.
	ChoreographyDependencyRun = "run"
	// ChoreographyDependencyPosition names a ledger position the first node
	// cannot identify as one it wrote or read since it last started, or any
	// earlier position of a run whose bootstrap does not sign protocol 5.
	ChoreographyDependencyPosition = "ledger-position"

	choreographyDependencyUnchanged    = ""
	choreographyDependencyNoMark       = uint64(0)
	choreographyClaimBindingMovedError = "execution: a signed event the claim depends on followed its ledger position"
)

// errChoreographyClaimBindingMoved reports that a dependency of a claim bound
// to an earlier position changed between the broker's decision and the
// ledger compare-and-swap; the broker refuses the proposal as stale.
var errChoreographyClaimBindingMoved = errors.New(choreographyClaimBindingMovedError)

// choreographyLedgerBinding is the ledger position a proposal is bound to.
type choreographyLedgerBinding struct {
	OID      string
	Sequence uint64
}

// choreographyClaimVerdict is how a claim's ledger binding compares with the
// current head.
type choreographyClaimVerdict struct {
	Binding choreographyLedgerBinding
	Head    ChoreographyEventCursor
	// Changed names the dependency that followed the bound position; empty
	// when the claim may be admitted at the head.
	Changed string
	// Scoped is true in a run whose bootstrap signs protocol 5.
	Scoped bool
}

// IsAdmissible answers whether no dependency of the claim changed.
func (v choreographyClaimVerdict) IsAdmissible() bool {
	return v.Changed == choreographyDependencyUnchanged
}

// IsAtHead answers whether the claim is bound to the current head.
func (v choreographyClaimVerdict) IsAtHead() bool {
	return v.Binding.OID == v.Head.OID
}

// choreographyClaimDependencies owns, for one run in one process, the ledger
// sequence of the last signed event that changed each thing a claim reads,
// and the admission floor: the head this process first read.
// Its size is bounded by the run's graph tasks and admitted nodes, and it is
// released with the run's persistence.
type choreographyClaimDependencies struct {
	scoped   bool
	floor    uint64
	hasFloor bool
	tasks    map[string]uint64
	nodes    map[string]uint64
	run      uint64
}

func newChoreographyClaimDependencies(protocol int) *choreographyClaimDependencies {
	return &choreographyClaimDependencies{scoped: IsDependencyScopedClaimProtocol(protocol),
		tasks: make(map[string]uint64), nodes: make(map[string]uint64)}
}

// record moves the mark of whatever a durable signed event names.
func (d *choreographyClaimDependencies) record(event ChoreographyEvent) {
	switch event.Task {
	case choreographyRunTaskID:
		d.run = event.Sequence
	case choreographyMembershipTaskID:
		d.nodes[event.Node] = event.Sequence
	default:
		d.tasks[event.Task] = event.Sequence
	}
}

// observeFloor fixes the admission floor at the head this process first read
// from the remote ledger. A proposal an earlier process refused because the
// head had moved is bound below it, so it is never admitted after a restart.
func (d *choreographyClaimDependencies) observeFloor(head uint64) {
	if d.hasFloor {
		return
	}
	d.floor, d.hasFloor = head, true
}

// changedSince names the first dependency of a claim of task by node whose
// mark lies after bound, or returns empty.
func (d *choreographyClaimDependencies) changedSince(task, node string, bound uint64) string {
	if d.tasks[task] > bound {
		return ChoreographyDependencyTask
	}
	if d.nodes[node] > bound {
		return ChoreographyDependencyMembership
	}
	if d.run > bound {
		return ChoreographyDependencyRun
	}
	return choreographyDependencyUnchanged
}

// judgeClaimBindingLocked compares a claim's bound position with the current
// head under the persistence lock. It reads only in-memory indexes.
func (g *GitChoreographyPersist) judgeClaimBindingLocked(task, node, ledgerOID string) choreographyClaimVerdict {
	d := g.claimDependencies()
	d.observeFloor(g.sequence)
	sequence, known := g.eventIndex[ledgerOID]
	verdict := choreographyClaimVerdict{Binding: choreographyLedgerBinding{OID: ledgerOID, Sequence: sequence},
		Head: ChoreographyEventCursor{OID: g.ledgerTip, Sequence: g.sequence}, Scoped: d.scoped}
	if verdict.IsAtHead() {
		return verdict
	}
	if !d.scoped || !known || sequence < d.floor {
		verdict.Changed = ChoreographyDependencyPosition
		return verdict
	}
	verdict.Changed = d.changedSince(task, node, sequence)
	return verdict
}

// JudgeClaimBinding syncs the ledger and judges a proposal's binding.
func (g *GitChoreographyPersist) JudgeClaimBinding(ctx context.Context,
	p ChoreographyClaimProposal) (choreographyClaimVerdict, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.syncLedgerLocked(ctx); err != nil {
		return choreographyClaimVerdict{}, err
	}
	return g.judgeClaimBindingLocked(p.Task, p.Node, p.ExpectedLedgerOID), nil
}

// isReplayedClaimBindingValidLocked is the replay rule for an accepted claim
// event whose ledger parent is priorLedgerOID: the claim is bound to that
// parent, or, under protocol 5, to an earlier position of the same ledger
// with no dependency event in between. A replay applies no admission floor.
func (g *GitChoreographyPersist) isReplayedClaimBindingValidLocked(claim ChoreographyClaimProposal,
	priorLedgerOID string) bool {
	if claim.ExpectedLedgerOID == priorLedgerOID {
		return true
	}
	d := g.claimDependencies()
	sequence, known := g.eventIndex[claim.ExpectedLedgerOID]
	return d.scoped && known && sequence < g.sequence &&
		d.changedSince(claim.Task, claim.Node, sequence) == choreographyDependencyUnchanged
}

// IsClaimProposalFenced answers whether the replayed ledger proves that a
// proposal of task by node bound to the position at prior can never be
// admitted: under protocol 5 only a later dependency event proves it, under
// earlier protocols any later position does.
func (g *GitChoreographyPersist) IsClaimProposalFenced(task, node string, prior uint64) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	d := g.claimDependencies()
	if !d.scoped {
		return g.sequence > prior
	}
	return d.changedSince(task, node, prior) != choreographyDependencyUnchanged
}

// claimDependencies is created with the persistence; a persistence built
// without one, or without a bootstrap protocol, keeps the earlier rule.
func (g *GitChoreographyPersist) claimDependencies() *choreographyClaimDependencies {
	if g.dependencies == nil {
		g.dependencies = newChoreographyClaimDependencies(g.opts.BootstrapProtocol)
		for _, event := range g.events {
			g.dependencies.record(event)
		}
	}
	return g.dependencies
}

// choreographyClaimBindingCheck is what a ledger mutation re-judges under the
// persistence lock immediately before its compare-and-swap.
type choreographyClaimBindingCheck struct {
	Task      string
	Node      string
	LedgerOID string
}

// claimLedgerCAS is the ledger condition of a claim or refusal mutation of p:
// the bound position itself under the earlier rule, or under protocol 5 the
// current head, re-judged under the lock.
func (g *GitChoreographyPersist) claimLedgerCAS(p ChoreographyClaimProposal) (string, *choreographyClaimBindingCheck) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.claimDependencies().scoped {
		return p.ExpectedLedgerOID, nil
	}
	return choreographyLedgerMissingIdentity, &choreographyClaimBindingCheck{Task: p.Task, Node: p.Node,
		LedgerOID: p.ExpectedLedgerOID}
}

// isRefusalUnfencedByHead answers whether a proposal refused at a later head
// could still be admitted, because no dependency event followed its bound
// position: its refusal must then be written to the ledger to fence it.
func (g *GitChoreographyPersist) isRefusalUnfencedByHead(p ChoreographyClaimProposal) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.judgeClaimBindingLocked(p.Task, p.Node, p.ExpectedLedgerOID).IsAdmissible()
}

const (
	choreographyClaimJudgedMessage       = "claim ledger binding judged"
	choreographyClaimLaterHeadMessage    = "claim admitted at a later ledger head: nothing it depends on changed"
	choreographyClaimStaleMessage        = "claim refused as stale: something it depends on changed after its ledger position"
	choreographyClaimBindingMovedMessage = "claim refused as stale: something it depends on changed before its ledger write"
	choreographyBoundSequenceLogField    = "boundSequence"
	choreographyHeadSequenceLogField     = "headSequence"
	choreographyDependencyLogField       = "dependency"
	choreographyDependenciesLogField     = "dependencies"
	choreographyCheckedDependencies      = ChoreographyDependencyTask + "," + ChoreographyDependencyMembership + "," + ChoreographyDependencyRun
)

// choreographyClaimBindingJudge is the persistence that can judge a claim's
// ledger binding by its dependencies. A persistence without it keeps the
// earlier rule: a claim is admitted only at the position it is bound to.
type choreographyClaimBindingJudge interface {
	JudgeClaimBinding(context.Context, ChoreographyClaimProposal) (choreographyClaimVerdict, error)
}

// judgeClaimBinding answers the verdict and whether the run judges claims by
// their dependencies at all (protocol 5).
func (b *FirstNodeBroker) judgeClaimBinding(ctx context.Context,
	p ChoreographyClaimProposal) (choreographyClaimVerdict, bool, error) {
	judge, ok := b.persist.(choreographyClaimBindingJudge)
	if !ok {
		return choreographyClaimVerdict{}, false, nil
	}
	verdict, err := judge.JudgeClaimBinding(ctx, p)
	if err != nil {
		return choreographyClaimVerdict{}, false, err
	}
	b.log.Trace().Str(ChoreographyRunLogField, p.Run).Str(ChoreographyTaskLogField, p.Task).
		Str(ChoreographyWorkerLogField, p.Node).Str(choreographyDependencyLogField, verdict.Changed).
		Uint64(choreographyBoundSequenceLogField, verdict.Binding.Sequence).
		Uint64(choreographyHeadSequenceLogField, verdict.Head.Sequence).Msg(choreographyClaimJudgedMessage)
	return verdict, verdict.Scoped, nil
}

func (b *FirstNodeBroker) logStaleClaim(p ChoreographyClaimProposal, verdict choreographyClaimVerdict) {
	b.log.Debug().Str(ChoreographyRunLogField, p.Run).Str(ChoreographyTaskLogField, p.Task).
		Str(ChoreographyWorkerLogField, p.Node).Str(choreographyDependencyLogField, verdict.Changed).
		Uint64(choreographyBoundSequenceLogField, verdict.Binding.Sequence).
		Uint64(choreographyHeadSequenceLogField, verdict.Head.Sequence).Msg(choreographyClaimStaleMessage)
}

func (b *FirstNodeBroker) logLaterHeadAdmission(p ChoreographyClaimProposal, verdict choreographyClaimVerdict) {
	b.log.Debug().Str(ChoreographyRunLogField, p.Run).Str(ChoreographyTaskLogField, p.Task).
		Str(ChoreographyWorkerLogField, p.Node).Str(choreographyDependenciesLogField, choreographyCheckedDependencies).
		Uint64(choreographyBoundSequenceLogField, verdict.Binding.Sequence).
		Uint64(choreographyHeadSequenceLogField, verdict.Head.Sequence).Msg(choreographyClaimLaterHeadMessage)
}
