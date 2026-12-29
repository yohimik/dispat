// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"fmt"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	choreographyReservationInitMissingIdentity  = ""
	choreographyInitFirstAttempt                = 1
	choreographyInitTaskSeen                    = true
	choreographyInitStarted                     = true
	choreographyInitPreflightRequiredError      = "execution: choreography task initialization requires preflight"
	choreographyInitDuplicateTaskError          = "execution: duplicate or empty choreography task"
	choreographyInitNoncommandBranchErrorFormat = "execution: noncommand task %s has a branch"
	choreographyInitInvalidTaskErrorFormat      = "execution: invalid choreography task %s"
	choreographyInitDuplicateIndexError         = "execution: duplicate choreography participation index"
	choreographyInitLedgerCollisionErrorFormat  = "execution: ledger branch %s collides with a task or slot branch of the run"
	choreographyInitLedgerAbsentMessage         = "the ledger create was refused and no ledger exists: the run's inert refs are deleted"
	choreographyInitLedgerPresentMessage        = "the ledger create was refused, but the ledger or the graph root exists: the run's refs are retained"
	choreographyInitLedgerUnreadMessage         = "whether the refused ledger create left a ledger cannot be read: the run's refs are retained"
	choreographyInitBranchesLogField            = "branches"
)

// refusedLedgerCreate is phase B's create of the ledger and the graph root
// that the mailbox refused. An atomic push it refused applied nothing and
// never will, so the close may read the two branches back and, where both
// are absent, delete the run's inert refs: no claim can exist without a
// ledger (§28.4).
type refusedLedgerCreate struct {
	branches []string
}

// ChoreographyInitialization names the retained bootstrap and the exact
// independently compiled task shapes. Only branch-bearing tasks get refs;
// virtual gates and first-only native effects use the signed ledger instead.
type ChoreographyInitialization struct {
	BootstrapOID        string
	Tasks               []ChoreographyTaskSpec
	Templates           []ChoreographyCompiledTemplate
	PackagePolicies     []ChoreographyPackagePolicy
	SemanticGraphDigest string
	Budgets             []ChoreographyRuntimeBudget
	// OnPreparedLedger must durably record the exact root before any remote
	// create, so a crash during the initial batch can resume or clean it.
	OnPreparedLedger func(ChoreographyLedgerReservation) error
}

type InitializedChoreography struct {
	Ledger                    ChoreographyLedgerReservation
	InitializationCompleteOID string
	Tasks                     []ChoreographyTaskSpec
	Templates                 []ChoreographyCompiledTemplate
	PackagePolicies           []ChoreographyPackagePolicy
}

// InitializeChoreographyTasks precreates one task ref per logical command
// and one ledger ref in bounded atomic batches before any task frame runs.
// Every worker must read the same canonical endpoint. A partial
// create leaves this run unavailable; Close cleans the refs it can prove.
func (c *Coordinator) InitializeChoreographyTasks(ctx context.Context,
	opts ChoreographyInitialization) (InitializedChoreography, error) {
	if c == nil || c.Pool == nil || c.choreographyInitialized ||
		c.reservations != nil || opts.BootstrapOID == choreographyReservationInitMissingIdentity ||
		c.BootstrapOID != opts.BootstrapOID || c.Run == choreographyReservationInitMissingIdentity ||
		c.Generation == choreographyReservationInitMissingIdentity || c.PlanDigest == choreographyReservationInitMissingIdentity || c.GraphDigest == choreographyReservationInitMissingIdentity ||
		c.canonicalMailbox == nil || c.CanonicalEndpoint == choreographyReservationInitMissingIdentity {
		return InitializedChoreography{}, fmt.Errorf(choreographyInitPreflightRequiredError)
	}
	mailbox := c.canonicalMailbox
	result := InitializedChoreography{Tasks: append([]ChoreographyTaskSpec(nil), opts.Tasks...),
		Templates:       append([]ChoreographyCompiledTemplate(nil), opts.Templates...),
		PackagePolicies: append([]ChoreographyPackagePolicy(nil), opts.PackagePolicies...)}
	binding := ChoreographyRunBinding{Run: c.Run, Generation: c.Generation,
		PlanDigest: c.PlanDigest, GraphDigest: c.GraphDigest}
	batch := &endpointBatch{mailbox: mailbox, nodes: []string{c.Local.Name}, refs: map[string]string{}}
	slots := &reservationState{free: make(map[string][]*dispatchSlot)}
	seen := map[string]bool{}
	taken, err := c.takeReservationsAhead(ctx)
	if err != nil {
		return InitializedChoreography{}, err
	}
	pushedAhead := &refsAheadUse{refs: taken.refs}
	isPushedAhead, err := pushedAhead.isPushed()
	if err != nil {
		return InitializedChoreography{}, err
	}
	ahead := &reservationsAheadUse{roots: taken.roots, log: c.Log, isPushedAhead: isPushedAhead}
	for index := range result.Tasks {
		task := &result.Tasks[index]
		if task.Task == choreographyReservationInitMissingIdentity || seen[task.Task] {
			return InitializedChoreography{}, fmt.Errorf(choreographyInitDuplicateTaskError)
		}
		seen[task.Task] = choreographyInitTaskSeen
		if task.Virtual {
			if task.LocalAuthority || task.Branch != choreographyReservationInitMissingIdentity || task.ReservationOID != choreographyReservationInitMissingIdentity {
				return InitializedChoreography{}, fmt.Errorf(choreographyInitNoncommandBranchErrorFormat, task.Task)
			}
			continue
		}
		branch := FormatChoreographyTaskBranch(c.Run, task.Task)
		if task.Kind == choreographyReservationInitMissingIdentity || task.ReservationOID != choreographyReservationInitMissingIdentity ||
			task.Branch != choreographyReservationInitMissingIdentity && task.Branch != branch || batch.refs[branch] != choreographyReservationInitMissingIdentity {
			return InitializedChoreography{}, fmt.Errorf(choreographyInitInvalidTaskErrorFormat, task.Task)
		}
		task.Branch = branch
		reservation := c.newChoreographyReservation(ChoreographyReservationDraft{Task: task.Task,
			Kind: task.Kind, MaxAttempts: task.EffectiveMaxAttempts()}, opts.BootstrapOID)
		oid, isWrittenAhead := ahead.find(reservation)
		if isPushedAhead {
			if err := pushedAhead.match(task.Task, branch, oid); err != nil {
				return InitializedChoreography{}, err
			}
			task.ReservationOID = oid
			continue
		}
		if !isWrittenAhead {
			oid, err = mailbox.PrepareChoreographyReservation(ctx, reservation)
			if err != nil {
				return InitializedChoreography{}, err
			}
		}
		task.ReservationOID = oid
		batch.refs[branch] = oid
	}
	ahead.report()
	if isPushedAhead {
		if slots, err = pushedAhead.complete(c.JoinPolicy.Authorized); err != nil {
			return InitializedChoreography{}, err
		}
		if outputLog := executionLogger(c.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(choreographyRefsAheadUsedMessage,
				logger.Int(choreographyRefsAheadLogField, pushedAhead.matched))
		}
	}
	// Compiled pickup no longer needs an orchestrator-written offer slot.
	for _, authorized := range c.authorizedWithoutSlotRoot(isPushedAhead) {
		slot, err := PrepareChoreographySlotRoot(ctx, ChoreographySlotRootOptions{
			Mailbox: mailbox, Binding: binding, BootstrapOID: opts.BootstrapOID,
			Node: authorized.Name, Index: choreographyParticipationSlotIndex,
		})
		if err != nil {
			return InitializedChoreography{}, err
		}
		if batch.refs[slot.branch] != choreographyReservationInitMissingIdentity {
			return InitializedChoreography{}, fmt.Errorf(choreographyInitDuplicateIndexError)
		}
		batch.refs[slot.branch] = slot.oid
		slots.free[authorized.Name] = []*dispatchSlot{&slot}
	}
	// The signed roster is prepared once every task ref is known, so a run
	// whose refs pushed ahead differ from the fixed graph's is refused
	// before the journal records a ledger root.
	ledger, err := c.prepareInitialLedger(ctx, opts, binding, batch)
	if err != nil {
		return InitializedChoreography{}, err
	}
	result.Ledger = ledger
	// The graph root enumerates the task refs' exact reservation roots, so
	// it is written before they are created and lands with the final push
	// of them: no reader sees it ahead of a task ref it names. The
	// initialization-complete event still follows every settled push.
	root, err := c.prepareChoreographyGraphRoot(ctx, ChoreographyGraphRootPublication{
		Tasks: result.Tasks, Templates: result.Templates,
		PackagePolicies: result.PackagePolicies, SemanticGraphDigest: opts.SemanticGraphDigest})
	if err != nil {
		return InitializedChoreography{}, err
	}
	batch.last = map[string]string{FormatChoreographyGraphRootBranch(c.Run): root}
	// Mark this before the first network mutation of phase B so a failed or
	// ambiguous batch cannot be started a second time under a new root
	// identity. Phase A never marks it: a run refused before this point
	// has no ledger, and its close deletes the inert refs. Neither does a
	// create the mailbox refused, once an exact read finds both the ledger
	// and the graph root absent.
	c.choreographyInitialized = choreographyInitStarted
	c.choreographySlots = slots
	if err := c.createInitialRefs(ctx, c.CanonicalEndpoint, batch); err != nil {
		if errors.Is(err, gitx.ErrRemoteRefused) || errors.Is(err, gitx.ErrLeaseRejected) {
			c.refusedLedgerCreate = &refusedLedgerCreate{branches: []string{ledger.Branch,
				FormatChoreographyGraphRootBranch(c.Run)}}
		}
		return InitializedChoreography{}, err
	}
	c.GraphRootOID = root
	completeOID, err := c.CompleteChoreographyInitialization(ctx, ledger, root)
	if err != nil {
		return InitializedChoreography{}, err
	}
	result.InitializationCompleteOID = completeOID
	if err := c.ActivateChoreographyGraphNotices(ctx, root); err != nil {
		return InitializedChoreography{}, err
	}
	return result, nil
}

// authorizedWithoutSlotRoot names the nodes whose slot root graph
// initialization still writes: every authorized node, or none where phase A
// pushed them.
func (c *Coordinator) authorizedWithoutSlotRoot(isPushedAhead bool) []ChoreographyAuthorizedNode {
	if isPushedAhead {
		return nil
	}
	return c.JoinPolicy.Authorized
}

// prepareInitialLedger writes the ledger root with the signed roster of the
// nodes that passed preflight, has the journal record it before any remote
// create of phase B, and adds it to batch.
func (c *Coordinator) prepareInitialLedger(ctx context.Context, opts ChoreographyInitialization,
	binding ChoreographyRunBinding, batch *endpointBatch) (ChoreographyLedgerReservation, error) {
	ledger, err := PrepareChoreographyLedgerRoot(ctx, ChoreographyLedgerRootOptions{
		Mailbox: batch.mailbox, Binding: binding, BootstrapOID: opts.BootstrapOID,
		Roster: ChoreographyRuntimeRoster{
			Nodes: c.Pool.choreographyRosterNodes(), Budgets: opts.Budgets,
		},
	})
	if err != nil {
		return ChoreographyLedgerReservation{}, err
	}
	if opts.OnPreparedLedger != nil {
		if err := opts.OnPreparedLedger(ledger); err != nil {
			return ChoreographyLedgerReservation{}, err
		}
	}
	if batch.refs[ledger.Branch] != choreographyReservationInitMissingIdentity {
		return ChoreographyLedgerReservation{}, fmt.Errorf(choreographyInitLedgerCollisionErrorFormat, ledger.Branch)
	}
	batch.refs[ledger.Branch] = ledger.OID
	return ledger, nil
}

// isLedgerProvenAbsent answers, for the close of a run whose ledger create
// the mailbox refused, whether an exact read shows neither the ledger nor
// the graph root. A read that fails, or finds either, keeps every ref.
func (c *Coordinator) isLedgerProvenAbsent(ctx context.Context) bool {
	refused := c.refusedLedgerCreate
	if refused == nil {
		return false
	}
	heads, err := c.canonicalMailbox.remote.ListRemoteHeadsExact(ctx, c.CanonicalEndpoint, refused.branches)
	if err != nil {
		if outputLog := executionLogger(c.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
			outputLog.Warn(choreographyInitLedgerUnreadMessage,
				logger.Err(err),
				logger.Strs(choreographyInitBranchesLogField, refused.branches))
		}
		return false
	}
	for _, head := range heads {
		for _, branch := range refused.branches {
			if head.Name == branch {
				if outputLog := executionLogger(c.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
					outputLog.Debug(choreographyInitLedgerPresentMessage,
						logger.Str(choreographyInitBranchesLogField, head.Name))
				}
				return false
			}
		}
	}
	if outputLog := executionLogger(c.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(choreographyInitLedgerAbsentMessage,
			logger.Strs(choreographyInitBranchesLogField, refused.branches))
	}
	return true
}
