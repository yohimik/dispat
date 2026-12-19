// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"fmt"
)

const (
	choreographyClaimReplayIdentityError         = "execution: accepted claim differs from signed node, lease or complete graph identity"
	choreographyClaimReplayRefusedProposalError  = "execution: accepted claim is of a proposal an earlier ledger refusal binds"
	choreographyClaimReplayReusedProposalIDError = "execution: accepted claim reuses a proposal ID an earlier claim or refusal of the task binds"
)

func (g *GitChoreographyPersist) verifyAcceptedClaimEvent(ctx context.Context,
	event ChoreographyEvent, priorLedgerOID string) error {
	m := g.opts.Mailbox
	tree, err := m.readTree(ctx, event.TaskOID)
	if err != nil {
		return err
	}
	if tree.kind != choreographyClaimKind {
		return fmt.Errorf(choreographyClaimReplayIdentityError)
	}
	document, err := m.Read(ctx, ChainTip{OID: event.TaskOID, Kind: tree.kind,
		document: tree.document, signature: tree.signature}, returnReplyLimit)
	if err != nil {
		return err
	}
	var claim ChoreographyClaimProposal
	if err := strictJSON(document, &claim); err != nil {
		return err
	}
	digest, err := ChoreographyProposalDigest(claim)
	if err != nil {
		return err
	}
	if _, refused := g.refused[digest]; refused {
		// A refusal is no dependency, so the binding test alone would accept
		// a claim of the very proposal an earlier event refused.
		return fmt.Errorf(choreographyClaimReplayRefusedProposalError)
	}
	// A proposal ID names one proposal: a claim under an ID that an earlier
	// claim or refusal of the task binds with another digest is no claim the
	// broker writes, which answers such a proposal without a signature.
	for _, index := range g.taskEvents[event.Task] {
		prior := g.events[index]
		if (prior.Kind == ChoreographyClaimAccepted || prior.Kind == ChoreographyClaimRefused) &&
			prior.ProposalID == claim.ProposalID && prior.ProposalDigest != digest {
			return fmt.Errorf(choreographyClaimReplayReusedProposalIDError)
		}
	}
	if claim.validate() != nil || claim.ChoreographyRunBinding != g.opts.Binding ||
		claim.GraphRootOID != g.opts.GraphRootOID || !g.isReplayedClaimBindingValidLocked(claim, event, priorLedgerOID) ||
		claim.Task != event.Task || claim.Attempt != event.Attempt || claim.Node != event.Node ||
		claim.Branch != g.tasks[event.Task].Branch || claim.ExpectedOID != event.PriorTaskOID ||
		claim.TemplateDigest != g.tasks[event.Task].TemplateDigest ||
		claim.ProposalID != event.ProposalID || digest != event.ProposalDigest ||
		!g.isReplayedClaimInputIdentityValidLocked(claim, event) ||
		claim.MembershipEpochOID != event.MembershipEpochOID ||
		claim.CapacityAuthorityID != event.CapacityAuthorityID ||
		claim.LeaseIntentID != event.LeaseIntentID || claim.LeaseWeight != event.LeaseWeight ||
		claim.LeaseWeight != g.tasks[event.Task].Weight ||
		claim.PickupID != event.PickupID ||
		claim.LeaseIntentID != nodeSlotLeaseID(NodeSlotIntent{Run: claim.Run, Task: claim.Task, Attempt: claim.Attempt, PickupID: claim.PickupID}) {
		return fmt.Errorf(choreographyClaimReplayIdentityError)
	}
	if err := validateChoreographySignedPickupID(g.opts.JoinPolicy, g.tasks[event.Task], claim.PickupID); err != nil {
		return err
	}
	if err := VerifyChoreographyClaimIdentity(g.opts.JoinPolicy, claim); err != nil {
		return err
	}
	return nil
}

// isReplayedClaimInputIdentityValidLocked: an ordinary claim binds the inputs
// digest its signed proposal names. A continuation claim, and only a claim
// that names its settlement transaction, binds the digest the reader derives
// itself from the terminals of the task's predecessors on the ledger before
// the claim (§28.3); its proposal leaves the digest unbound.
func (g *GitChoreographyPersist) isReplayedClaimInputIdentityValidLocked(claim ChoreographyClaimProposal,
	event ChoreographyEvent) bool {
	isNamed := event.SettlementLedgerOID != choreographyLedgerMissingIdentity
	if claim.Continuation != isNamed {
		return false
	}
	if !isNamed {
		return claim.InputsDigest == event.InputsDigest
	}
	derived, ok := g.deriveReadyInputsDigestLocked(event.Task, event.Sequence)
	return ok && derived == event.InputsDigest
}

// deriveReadyInputsDigestLocked is the ready inputs digest of a task from
// the last terminal of each predecessor before the ledger sequence.
func (g *GitChoreographyPersist) deriveReadyInputsDigestLocked(taskID string, before uint64) (string, bool) {
	spec := g.tasks[taskID]
	finality := make([]ChoreographyInputFinality, choreographyLedgerNoItems, len(spec.Predecessors))
	for _, name := range spec.Predecessors {
		if g.tasks[name].Virtual {
			return choreographyLedgerMissingIdentity, false
		}
		var terminal ChoreographyEvent
		for _, index := range g.taskEventPositionsLocked(name) {
			if event := g.events[index]; event.Kind == ChoreographyTerminal && event.Sequence < before {
				terminal = event
			}
		}
		if terminal.TaskOID == choreographyLedgerMissingIdentity {
			return choreographyLedgerMissingIdentity, false
		}
		finality = append(finality, ChoreographyInputFinality{Task: name, OID: terminal.TaskOID,
			Succeeded: terminal.Succeeded})
	}
	digest, err := ChoreographyReadyInputsDigest(g.opts.Binding, taskID, finality)
	return digest, err == nil
}
