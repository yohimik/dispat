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
		claim.InputsDigest != event.InputsDigest ||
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
