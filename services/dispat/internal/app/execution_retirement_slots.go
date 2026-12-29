// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	retirementSlotLocatorMismatch = "execution: retained slot %s for task %q is bound to another run, ledger, or node"
	retirementSlotClaimMismatch   = "execution: retained slot %s for task %q is bound to another accepted claim"
	retirementSlotWriteFailure    = "could not persist retirement capacity disposition"
	retirementSlotDispositionLog  = "retired exact old first-node capacity lease"
)

type retirementSlotProof struct {
	Authority    string                                    `json:"authority"`
	Dispositions []execution.NodeSlotRetirementDisposition `json:"dispositions,omitempty"`
	original     *execution.NodeSlotAuthority
	run          string
}

type retirementSlotQuery struct {
	journal  *firstRunJournal
	identity firstRunIdentity
	opened   *openedRetainedRelease
	stopped  retirementLedger
}

func (a *App) disposeRetirementSlots(ctx context.Context, q retirementSlotQuery) (retirementSlotProof, error) {
	var proof retirementSlotProof
	first, err := retainedRetirementFirstNode(q.opened.retained.Roster)
	if err != nil {
		return proof, err
	}
	if err := verifyRetirementJournal(q.journal, q.identity); err != nil {
		return proof, err
	}
	slots, err := openSharedNodeSlots(ctx, first.Name, first.Capacity)
	if err != nil {
		return proof, fmt.Errorf(retainedFirstCapacityOpenErrorFormat, err)
	}
	if slots.AuthorityID() != first.AuthorityID {
		return proof, errors.New(retainedFirstAuthorityMismatchError)
	}
	proof = retirementSlotProof{Authority: first.AuthorityID, original: slots, run: q.identity.Run}
	worker := &execution.Worker{
		Node: first.Name, Mailbox: q.opened.mailbox, ReturnSigner: q.opened.signer,
		NodeSlots: slots, Cache: a.git, Log: a.log,
		PrepareInterpretedRun: a.interpretedRunPlanner(first.Name, q.opened.signer),
		Report:                execution.NodeReport{Limits: q.opened.limits},
	}
	dispose := func(ctx context.Context, lease execution.NodeSlotLease, evidence string) error {
		if err := verifyRetirementJournal(q.journal, q.identity); err != nil {
			return err
		}
		if err := verifyRetirementHead(ctx, q.opened.persist, q.stopped.head); err != nil {
			return err
		}
		claimOID, err := retirementSlotClaim(q, first, lease, evidence)
		if err != nil {
			return err
		}
		if err := slots.DisposeRetirementLease(ctx, execution.NodeSlotRetirementDisposition{
			Lease: lease, Claim: claimOID, Evidence: evidence,
		}); err != nil {
			logbridge.FromZerolog(a.log).Error(retirementSlotWriteFailure,
				logger.Str(execution.ChoreographyTaskLogField, lease.Intent.Task),
				logger.Err(err),
			)
			return err
		}
		logbridge.FromZerolog(a.log).Info(retirementSlotDispositionLog,
			logger.Str(execution.ChoreographyRunLogField, q.identity.Run),
			logger.Str(execution.ChoreographyTaskLogField, lease.Intent.Task),
			logger.Str("lease", lease.ID),
		)
		return nil
	}
	if err := worker.RecoverHeldNodeSlotsForRetirement(ctx, q.identity.Run, dispose); err != nil {
		return proof, fmt.Errorf(retainedFirstCapacityAuthenticationErrorFormat, err)
	}
	proof.Dispositions, err = slots.RetirementDispositions(ctx, q.identity.Run)
	if err != nil {
		return proof, err
	}
	for _, disposition := range proof.Dispositions {
		claim, err := retirementSlotClaim(q, first, disposition.Lease, disposition.Evidence)
		if err != nil {
			return proof, err
		}
		if claim != disposition.Claim {
			return proof, fmt.Errorf(retirementSlotClaimMismatch, disposition.Lease.ID, disposition.Lease.Intent.Task)
		}
	}
	return proof, verifyRetirementSlots(ctx, proof)
}

func verifyRetirementSlots(ctx context.Context, proof retirementSlotProof) error {
	if proof.original.AuthorityID() != proof.Authority {
		return errors.New(retainedFirstAuthorityMismatchError)
	}
	held, err := proof.original.Held(ctx)
	if err != nil {
		return fmt.Errorf(retainedFirstCapacityInspectionErrorFormat, err)
	}
	for _, lease := range held {
		if lease.Intent.Run == proof.run {
			return fmt.Errorf(retainedFirstCapacityWithoutEvidenceErrorFormat, proof.run, lease.Intent.Task)
		}
	}
	dispositions, err := proof.original.RetirementDispositions(ctx, proof.run)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(dispositions, proof.Dispositions) {
		return errors.New(retirementEvidenceChanged)
	}
	return nil
}

func retainedRetirementFirstNode(roster execution.ChoreographyRuntimeRoster) (execution.ChoreographyRuntimeNode, error) {
	for _, first := range roster.Nodes {
		if first.First && first.Name != retainedRunAbsentValueText &&
			first.Capacity > retainedRunNoEntriesCount && first.AuthorityID != retainedRunAbsentValueText {
			return first, nil
		}
	}
	return execution.ChoreographyRuntimeNode{}, errors.New(retainedFirstRosterMissingAuthorityError)
}

func retirementSlotClaim(q retirementSlotQuery, first execution.ChoreographyRuntimeNode,
	lease execution.NodeSlotLease, evidence string) (string, error) {
	bootstrap := q.opened.bootstrap
	intent := lease.Intent
	key := retirementPickupKey{task: intent.Task, attempt: intent.Attempt, pickup: intent.PickupID, node: first.Name}
	accepted := q.stopped.claims[key]
	terminal := q.stopped.final[key]
	if intent.Run != q.identity.Run {
		return retainedRunAbsentValueText, fmt.Errorf(retirementSlotLocatorMismatch, lease.ID, lease.Intent.Task)
	}
	if locator := intent.NativeRecovery; locator != nil {
		if locator.Binding != bootstrap.ChoreographyRunBinding || locator.BootstrapOID != q.identity.BootstrapOID ||
			locator.LedgerRootOID != q.identity.LedgerRootOID || locator.CanonicalEndpoint != bootstrap.CoordinationEndpoint ||
			locator.Node != first.Name {
			return retainedRunAbsentValueText, fmt.Errorf(retirementSlotLocatorMismatch, lease.ID, lease.Intent.Task)
		}
	} else if locator := intent.Recovery; locator == nil || locator.Binding != bootstrap.ChoreographyRunBinding ||
		locator.BootstrapOID != q.identity.BootstrapOID || locator.CanonicalEndpoint != bootstrap.CoordinationEndpoint ||
		locator.GraphRootOID != q.opened.retained.GraphRootOID || locator.Node != first.Name {
		return retainedRunAbsentValueText, fmt.Errorf(retirementSlotLocatorMismatch, lease.ID, lease.Intent.Task)
	}
	if accepted.TaskOID != retainedRunAbsentValueText &&
		(accepted.CapacityAuthorityID != first.AuthorityID || accepted.LeaseIntentID != lease.ID) {
		return retainedRunAbsentValueText, fmt.Errorf(retirementSlotClaimMismatch, lease.ID, lease.Intent.Task)
	}
	if intent.NativeRecovery != nil && accepted.TaskOID == retainedRunAbsentValueText {
		blocked := q.stopped.slotFinal[evidence]
		if blocked.Kind != execution.ChoreographyBlocked || blocked.Task != intent.Task || blocked.Attempt != intent.Attempt {
			return retainedRunAbsentValueText, fmt.Errorf(retirementSlotClaimMismatch, lease.ID, lease.Intent.Task)
		}
	} else if intent.Recovery != nil && (accepted.TaskOID == retainedRunAbsentValueText ||
		terminal.Kind == execution.ChoreographyPickupSettled) {
		if evidence != q.stopped.head.OID {
			return retainedRunAbsentValueText, fmt.Errorf(retirementSlotClaimMismatch, lease.ID, lease.Intent.Task)
		}
	} else if terminal.TaskOID != evidence || evidence == retainedRunAbsentValueText {
		return retainedRunAbsentValueText, fmt.Errorf(retirementSlotClaimMismatch, lease.ID, lease.Intent.Task)
	}
	return accepted.TaskOID, nil
}
