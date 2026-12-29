// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	compiledNoticeIdentityError    = "execution: compiled participation notice differs from this node's pinned run"
	compiledNoticeMailboxError     = "execution: compiled participation requires a signed canonical Git mailbox"
	compiledDrainFeedErrorFormat   = "execution: worker drain cannot read its signed run state: %w"
	compiledDrainReplyErrorFormat  = "execution: worker drain has no exact signed receipt: %w"
	compiledJoinKeyError           = "execution: late choreography participation has no pinned node identity key"
	compiledJoinRefusedErrorFormat = "execution: choreography join for node %q was refused: %s"
	compiledEventPageSize          = 32
	compiledCapacityScopeBudget    = "budget"
	compiledCapacityScopeNode      = "node"
	compiledMissingIdentity        = ""
	compiledNoSignedEvents         = 0
	compiledFirstSelectionIndex    = 0
	compiledSingleHeadEvent        = 1
	compiledFirstRosterIndex       = 0
	compiledFirstParentIndex       = 0
	compiledExactClaimParentCount  = 1
	compiledNoJoinKeyBytes         = 0
	compiledNoPackagePolicies      = 0
	compiledNoLeaseWeight          = 0
	compiledNoSelectionProgress    = false
	compiledSelectionProgress      = true
	compiledJoinPending            = true
	compiledJoinSettled            = false
	compiledDrainAccepted          = true
)

type workerCompiledRun struct {
	// selectionWarnings rate-limits the warning of a selected task that
	// could not be proposed yet, per task and cause.
	selectionWarnings repeatedWarnings
	binding           ChoreographyRunBinding
	bootstrapOID      string
	rootOID           string
	bootstrap         RunBootstrap
	carrier           ChoreographyGraphCarrier
	channel           *workerReturnChannel
	member            ChoreographyRuntimeNode
	// rosterNodes is the signed roster the run started with; the frontier's
	// share reads the other nodes' capacity from it.
	rosterNodes     []ChoreographyRuntimeNode
	membershipEpoch string
	frontier        *ChoreographyFrontier
	templates       map[string]ChoreographyCompiledTemplate
	pending         map[string]*workerCompiledClaim
	parked          map[string]compiledParkedCapacity
	joinProposal    *ChoreographyJoinProposal
	joining         bool
	retainedFeed    *RetainedChoreographyFeed
	interpreted     *InterpretedRun
	claimRefresh    *compiledClaimRefresh
	// isQuarantined stops selection after this node's independent derivation
	// disagreed with the signed graph. Events still apply, so the run retires.
	isQuarantined   bool
	isFeedReachable bool
	// readyFrames keeps the ready frames this node derived for pinned tasks
	// whose derivation cannot change within the run (see readyFrameMemo).
	readyFrames readyFrameMemo
}

type workerCompiledClaim struct {
	proposal ChoreographyClaimProposal
	lease    NodeSlotLease
	frame    *InterpretedReadyFrame
	// continuation is set for a proposal sent with this node's Result.
	continuation *workerContinuationState
	// isHandedOver marks a continuation whose lease intent took over the
	// finished task's lease weight.
	isHandedOver bool
	// checkout is a continuation's checkout, started at its reservation, or
	// a claim held ahead's, started at its grant; its start takes it, and
	// every other settlement discards it aside.
	checkout *checkoutAhead
	// ahead is set for a claim held ahead of a running task
	// (worker_claim_ahead.go).
	ahead *workerClaimAhead
}

type compiledParkedCapacity struct {
	scope    string
	resource string
}

type workerJoinReturnx interface {
	SubmitJoin(context.Context, ChoreographyJoinProposal) (ChoreographyJoinReceipt, error)
	LookupJoin(context.Context, ChoreographyJoinReceiptQuery) (ChoreographyJoinReceipt, bool, error)
}

type workerDrainReturnx interface {
	SubmitDrain(context.Context, ChoreographyDrainProposal) (ChoreographyDrainReceipt, error)
	LookupDrain(context.Context, ChoreographyDrainReceiptQuery) (ChoreographyDrainReceipt, bool, error)
}

// drainCompiledRuns stops new selection through a signed membership event.
// Accepted physical leases remain held until each Result or Ack settles.
func (w *Worker) drainCompiledRuns(ctx context.Context) error {
	for _, run := range w.compiledRuns {
		if run.joining || run.frontier == nil || run.frontier.stopped || run.frontier.sealed ||
			run.membershipEpoch == compiledMissingIdentity {
			continue
		}
		client, ok := run.channel.client.(workerDrainReturnx)
		if !ok {
			return fmt.Errorf(compiledNoticeIdentityError)
		}
		for {
			page, err := run.channel.client.PollEvents(ctx, ChoreographyEventRequest{
				ChoreographyRunBinding: run.binding, Node: w.Node, MaxEvents: compiledSingleHeadEvent})
			if err != nil {
				retired, retireErr := w.retireSealedCompiledRun(ctx, run)
				if retired || retireErr == nil && (run.frontier.stopped || run.frontier.sealed) {
					break
				}
				return fmt.Errorf(compiledDrainFeedErrorFormat, errors.Join(err, retireErr))
			}
			if page.Head.OID == compiledMissingIdentity {
				return fmt.Errorf(compiledNoticeIdentityError)
			}
			proposal := ChoreographyDrainProposal{ChoreographyRunBinding: run.binding,
				BootstrapOID: run.bootstrapOID, GraphRootOID: run.rootOID, Node: w.Node,
				CapacityAuthorityID: w.Report.AuthorityID,
				MembershipEpochOID:  run.membershipEpoch, ExpectedLedgerOID: page.Head.OID,
				RequestID: returnProposalID(returnProposalIdentity{Kind: choreographyDrainKind,
					Run: run.binding.Run, Task: w.Node, Attempt: minimumCompiledAttempt,
					OID: run.membershipEpoch + page.Head.OID})}
			if len(w.JoinIdentityKey) != compiledNoJoinKeyBytes {
				if err := SignChoreographyDrainProposal(&proposal, w.JoinIdentityKey); err != nil {
					return err
				}
			}
			query, err := FormatChoreographyDrainReceiptQuery(proposal)
			if err != nil {
				return err
			}
			receipt, err := client.SubmitDrain(ctx, proposal)
			if err != nil {
				settled, found, lookupErr := client.LookupDrain(ctx, query)
				if lookupErr != nil || !found {
					retired, retireErr := w.retireSealedCompiledRun(ctx, run)
					if retired || retireErr == nil && (run.frontier.stopped || run.frontier.sealed) {
						break
					}
					return fmt.Errorf(compiledDrainReplyErrorFormat, errors.Join(err, lookupErr, retireErr))
				}
				receipt = settled
			}
			if receipt.RequestDigest != query.RequestDigest ||
				receipt.GraphRootOID != run.rootOID || receipt.Node != w.Node ||
				receipt.ChoreographyRunBinding != run.binding ||
				(!receipt.Accepted && !receipt.Refused) {
				return fmt.Errorf(compiledNoticeIdentityError)
			}
			if receipt.Refused && receipt.Reason == choreographyDrainRefusalStale &&
				receipt.Cursor.OID != compiledMissingIdentity && receipt.Cursor.OID != proposal.ExpectedLedgerOID {
				continue
			}
			if !receipt.Accepted {
				if receipt.Refused && receipt.Reason == choreographyDrainRefusalStopping {
					run.frontier.draining = compiledDrainAccepted
					break
				}
				return fmt.Errorf(compiledNoticeIdentityError)
			}
			run.frontier.draining = compiledDrainAccepted
			break
		}
	}
	return nil
}

func (w *Worker) handleCompiledNotice(ctx context.Context,
	head gitx.RemoteHead, notice SlotNotice) (progress bool, err error) {
	if notice.Protocol != ChoreographyProtocolVersion || notice.Node != w.Node ||
		notice.Branch != head.Name || notice.Kind != KindSlot ||
		notice.Sequence != choreographyActivatedSlotSequence ||
		notice.BootstrapOID == compiledMissingIdentity || notice.GraphRootOID == compiledMissingIdentity || notice.TaskBranch != compiledMissingIdentity ||
		notice.AssignmentOID != compiledMissingIdentity || notice.Run == compiledMissingIdentity {
		return compiledNoSelectionProgress, fmt.Errorf(compiledNoticeIdentityError)
	}
	if handled, err := w.skipMismatchedRun(notice); handled {
		if err == nil {
			w.leaveRunAdmittedAsAnotherNode(ctx, notice.Run)
		}
		return compiledNoSelectionProgress, err
	}
	if prior := w.compiledRuns[notice.Run]; prior != nil {
		if prior.bootstrapOID != notice.BootstrapOID || prior.rootOID != notice.GraphRootOID ||
			prior.binding.Generation != notice.Generation || prior.binding.PlanDigest != notice.PlanDigest {
			return compiledNoSelectionProgress, fmt.Errorf(compiledNoticeIdentityError)
		}
		return compiledNoSelectionProgress, nil
	}
	mailbox, ok := w.Mailbox.(*GitMailbox)
	if !ok {
		return compiledNoSelectionProgress, fmt.Errorf(compiledNoticeMailboxError)
	}
	bootstrap, err := mailbox.ReadChoreographyBootstrap(ctx, notice.BootstrapOID,
		w.Report.Limits.MaxManifestBytes, w.Report.Limits.MaxPackBytes)
	if w.refuseUnsupportedMode(err) {
		return compiledNoSelectionProgress, nil
	}
	if err != nil {
		return compiledNoSelectionProgress, err
	}
	binding := bootstrap.ChoreographyRunBinding
	policy, err := NewDistributionPolicy(bootstrap)
	if err != nil {
		return compiledNoSelectionProgress, err
	}
	if binding.Run != notice.Run || binding.Generation != notice.Generation ||
		binding.PlanDigest != notice.PlanDigest || bootstrap.CoordinationEndpoint != w.Endpoint ||
		bootstrap.AlgorithmVersion != ChoreographyGraphAlgorithmVersion {
		return compiledNoSelectionProgress, fmt.Errorf(compiledNoticeIdentityError)
	}
	if unavailable := w.compiledUnavailable[notice.Run]; unavailable != nil {
		if unavailable.bootstrapOID != notice.BootstrapOID || unavailable.rootOID != notice.GraphRootOID {
			return compiledNoSelectionProgress, fmt.Errorf(compiledGraphDrainIdentityError)
		}
		if unavailable.drained {
			return compiledNoSelectionProgress, nil
		}
		if unavailable.proposal != nil {
			return w.settleCompiledUnavailableDrain(ctx, unavailable)
		}
	}
	// The join's reads of the graph and ledger branches are listed and
	// fetched once (joinReadStep); nothing under this step writes.
	joinCtx := withJoinReadStep(ctx)
	carrier, rootOID, err := mailbox.ReadChoreographyGraphCarrier(joinCtx, binding,
		notice.BootstrapOID, w.Report.Limits.MaxManifestBytes)
	if err != nil {
		branches := []string{FormatChoreographyGraphRootBranch(binding.Run), FormatChoreographyLedgerBranch(binding.Run)}
		return w.recordCompiledRunReadFailure(ctx, compiledRunReadFailure{Notice: notice, Bootstrap: bootstrap,
			Branches: branches, ReadErr: err})
	}
	if rootOID != notice.GraphRootOID || carrier.AlgorithmVersion != bootstrap.AlgorithmVersion ||
		carrier.LogicalDescriptorDigest != binding.GraphDigest {
		return compiledNoSelectionProgress, fmt.Errorf(compiledNoticeIdentityError)
	}
	if err := validateChoreographyHybridPolicy(bootstrap.Mode, &bootstrap.PinnedInputs, carrier); err != nil {
		return compiledNoSelectionProgress, err
	}
	if err := validateChoreographyInputIdentity(policy, carrier.Tasks); err != nil {
		return compiledNoSelectionProgress, err
	}
	if err := validateChoreographyRetryPolicy(bootstrap.JoinPolicy, carrier.Tasks); err != nil {
		return compiledNoSelectionProgress, err
	}
	_, roster, err := ReadChoreographyLedgerRoot(joinCtx, mailbox, binding, notice.BootstrapOID)
	if err != nil {
		return w.recordCompiledRunReadFailure(ctx, compiledRunReadFailure{Notice: notice, Bootstrap: bootstrap,
			Branches: []string{FormatChoreographyLedgerBranch(binding.Run)}, ReadErr: err})
	}
	w.forgetCompiledRunReadFailures(notice.Run)
	var interpreted *InterpretedRun
	isInstalled := false
	defer func() {
		if !isInstalled && interpreted != nil && interpreted.Close != nil {
			err = errors.Join(err, interpreted.Close())
		}
	}()
	if policy.IsInterpreted() {
		if w.PrepareInterpretedRun == nil {
			return compiledNoSelectionProgress, fmt.Errorf(interpretedRunMissingCallbackError)
		}
		checkoutDir, err := w.resolveInterpretationCheckoutDir()
		if err != nil {
			return compiledNoSelectionProgress, err
		}
		interpreted, err = w.PrepareInterpretedRun(ctx, InterpretedRunOptions{
			Bootstrap: bootstrap, BootstrapOID: notice.BootstrapOID,
			GraphRootOID: rootOID, Roster: roster,
			ObjectStoreDir: mailbox.ObjectStoreDir(), Carrier: carrier, CheckoutDir: checkoutDir})
		if err == nil {
			err = verifyInterpretedRun(bootstrap, carrier, interpreted)
		}
		if err != nil {
			return compiledNoSelectionProgress, w.quarantineMismatchedRun(compiledRunOpening{
				Notice: notice, Head: head.Name, Carrier: carrier, Interpreted: interpreted}, err)
		}
	}
	allowed, authorized := bootstrap.JoinPolicy.AuthorizedNode(w.Node)
	if !authorized || allowed.CoordinationEndpoint != w.Endpoint ||
		w.NodeSlots == nil || w.Report.AuthorityID == compiledMissingIdentity ||
		w.Report.AuthorityID != w.NodeSlots.AuthorityID() {
		return compiledNoSelectionProgress, fmt.Errorf(compiledNoticeIdentityError)
	}
	memberIndex := slices.IndexFunc(roster.Nodes, func(node ChoreographyRuntimeNode) bool {
		return node.Name == w.Node
	})
	if memberIndex < compiledFirstRosterIndex && (!allowed.LateJoin || len(w.JoinIdentityKey) == compiledNoJoinKeyBytes) {
		return compiledNoSelectionProgress, fmt.Errorf(compiledJoinKeyError)
	}
	channel, err := w.prepareReturnChannel(binding,
		bootstrap.ReturnEndpoint, bootstrap.ReturnCertSHA256)
	if err != nil {
		return compiledNoSelectionProgress, err
	}
	defer func() {
		if !isInstalled {
			w.closeUnrememberedReturnChannel(channel)
		}
	}()
	run := &workerCompiledRun{binding: binding, bootstrapOID: notice.BootstrapOID,
		rootOID: rootOID, bootstrap: bootstrap, carrier: carrier, channel: channel,
		interpreted: interpreted, rosterNodes: slices.Clone(roster.Nodes),
		templates: make(map[string]ChoreographyCompiledTemplate, len(carrier.Templates)),
		pending:   make(map[string]*workerCompiledClaim), parked: make(map[string]compiledParkedCapacity)}
	for _, template := range carrier.Templates {
		run.templates[template.Task] = template
	}
	if memberIndex >= compiledFirstRosterIndex {
		run.member = roster.Nodes[memberIndex]
		if run.member.AuthorityID != w.Report.AuthorityID ||
			run.member.Capacity != w.Report.Capacity ||
			run.member.Platform != w.Report.OS+nodePlatformSeparator+w.Report.Arch {
			return compiledNoSelectionProgress, w.skipRunAdmittedAsAnotherNode(ctx, compiledOtherMemberRun{
				Notice: notice, Head: head.Name, Bootstrap: bootstrap, Admitted: run.member})
		}
		if err := run.openFrontier(w.Node); err != nil {
			return compiledNoSelectionProgress, err
		}
	} else {
		run.joining = compiledJoinPending
	}
	if w.compiledRuns == nil {
		w.compiledRuns = make(map[string]*workerCompiledRun)
	}
	channel.bootstrapOID, channel.bootstrap = notice.BootstrapOID, &bootstrap
	w.rememberReturnChannel(channel)
	w.compiledRuns[notice.Run] = run
	delete(w.probedRuns, notice.Run)
	isInstalled = true
	if !run.joining {
		w.logRunJoined(run, compiledJoinSettled)
	}
	return compiledSelectionProgress, nil
}

func (r *workerCompiledRun) openFrontier(node string) error {
	specs := r.carrier.Tasks
	if r.interpreted != nil {
		specs = slices.Clone(r.interpreted.Tasks)
		signedByTask := make(map[string]ChoreographyTaskSpec, len(r.carrier.Tasks))
		for _, signed := range r.carrier.Tasks {
			signedByTask[signed.Task] = signed
		}
		for index := range specs {
			signed := signedByTask[specs[index].Task]
			specs[index].Branch = signed.Branch
			specs[index].ReservationOID = signed.ReservationOID
			specs[index].TemplateDigest = signed.TemplateDigest
			specs[index].EligibleNodes = signed.EligibleNodes
		}
	}
	frontier, err := NewCompiledChoreographyFrontier(CompiledChoreographyFrontierOptions{
		Binding:      r.binding,
		GraphRootOID: r.rootOID,
		Node:         r.member,
		Members:      r.rosterNodes,
		Tasks:        specs,
	})
	if err != nil {
		return err
	}
	if r.interpreted != nil && r.interpreted.OutcomePolicy != nil {
		if err := frontier.AttachOutcomePolicy(r.interpreted.OutcomePolicy); err != nil {
			return err
		}
	} else if len(r.carrier.PackagePolicies) != compiledNoPackagePolicies {
		policy, policyErr := NewChoreographyPackageOutcomeEvaluator(r.carrier.PackagePolicies)
		if policyErr != nil {
			return policyErr
		}
		if err := frontier.AttachOutcomePolicy(policy); err != nil {
			return err
		}
	}
	r.frontier = frontier
	return nil
}

func (w *Worker) pollCompiledRuns(ctx context.Context) (bool, error) {
	progress := compiledNoSelectionProgress
	for _, run := range w.compiledRuns {
		if run.joining {
			joined, err := w.joinCompiledRun(ctx, run)
			if err != nil {
				return progress, err
			}
			progress = progress || joined
			if run.joining {
				continue
			}
		}
		changed, err := w.pollCompiledEvents(ctx, run)
		if err != nil {
			return progress, err
		}
		progress = progress || changed
		if w.compiledRuns[run.binding.Run] != run {
			continue
		}
		if run.frontier != nil && run.frontier.sealed {
			retired, retireErr := w.retireSealedCompiledRun(ctx, run)
			if retireErr != nil {
				return progress, retireErr
			}
			progress = progress || retired
			if retired {
				continue
			}
		}
		if run.frontier != nil && run.membershipEpoch != compiledMissingIdentity {
			claimed, claimErr := w.pickCompiledTasksWithRefresh(ctx, run)
			if claimErr != nil {
				return progress, claimErr
			}
			progress = progress || claimed
		}
	}
	return progress, nil
}

func (w *Worker) joinCompiledRun(ctx context.Context, run *workerCompiledRun) (bool, error) {
	client, ok := run.channel.client.(workerJoinReturnx)
	if !ok {
		return compiledNoSelectionProgress, fmt.Errorf(compiledNoticeIdentityError)
	}
	if run.joinProposal == nil {
		page, err := run.channel.client.PollEvents(ctx, ChoreographyEventRequest{
			ChoreographyRunBinding: run.binding, Node: w.Node, MaxEvents: compiledSingleHeadEvent})
		if err != nil {
			return compiledNoSelectionProgress, err
		}
		if page.Head.OID == compiledMissingIdentity {
			return compiledNoSelectionProgress, fmt.Errorf(compiledNoticeIdentityError)
		}
		report := w.Report
		report.Protocol = ChoreographyProtocolVersion
		proposal := ChoreographyJoinProposal{ChoreographyRunBinding: run.binding,
			BootstrapOID: run.bootstrapOID, GraphRootOID: run.rootOID,
			AlgorithmVersion: run.bootstrap.AlgorithmVersion, Node: w.Node,
			Endpoint: w.Endpoint, Report: report, ExpectedLedgerOID: page.Head.OID,
			RequestID: returnProposalID(returnProposalIdentity{Kind: choreographyJoinKind,
				Run: run.binding.Run, Task: w.Node, Attempt: minimumCompiledAttempt,
				OID: run.rootOID + page.Head.OID})}
		if err := SignChoreographyJoinProposal(&proposal, w.JoinIdentityKey); err != nil {
			return compiledNoSelectionProgress, err
		}
		run.joinProposal = &proposal
	}
	query, err := FormatChoreographyJoinReceiptQuery(*run.joinProposal)
	if err != nil {
		return compiledNoSelectionProgress, err
	}
	receipt, err := client.SubmitJoin(ctx, *run.joinProposal)
	if err != nil {
		settled, found, lookupErr := client.LookupJoin(ctx, query)
		if lookupErr != nil {
			return compiledNoSelectionProgress, lookupErr
		}
		if !found {
			return compiledNoSelectionProgress, nil
		}
		receipt = settled
	}
	if receipt.RequestDigest != query.RequestDigest || receipt.GraphRootOID != run.rootOID ||
		receipt.ChoreographyRunBinding != run.binding || receipt.Node != w.Node {
		return compiledNoSelectionProgress, fmt.Errorf(compiledNoticeIdentityError)
	}
	if receipt.Refused {
		if receipt.Reason == choreographyJoinRefusalStale && receipt.Cursor.OID != compiledMissingIdentity &&
			receipt.Cursor.OID != run.joinProposal.ExpectedLedgerOID {
			// The old exact request is definitively fenced. Re-read a fresh
			// signed head on the next bounded poll before signing a new one.
			run.joinProposal = nil
			return compiledSelectionProgress, nil
		}
		return compiledNoSelectionProgress, fmt.Errorf(compiledJoinRefusedErrorFormat, w.Node, receipt.Reason)
	}
	if !receipt.Accepted || receipt.Member.AuthorityID != w.Report.AuthorityID ||
		receipt.Cursor.OID == compiledMissingIdentity {
		return compiledNoSelectionProgress, fmt.Errorf(compiledNoticeIdentityError)
	}
	run.member, run.membershipEpoch = receipt.Member, receipt.Cursor.OID
	if err := run.openFrontier(w.Node); err != nil {
		return compiledNoSelectionProgress, err
	}
	run.joining, run.joinProposal = compiledJoinSettled, nil
	w.logRunJoined(run, compiledJoinPending)
	return compiledSelectionProgress, nil
}

func (w *Worker) pollCompiledEvents(ctx context.Context, run *workerCompiledRun) (bool, error) {
	progress := compiledNoSelectionProgress
	for {
		page, err := run.channel.client.PollEvents(ctx, ChoreographyEventRequest{
			ChoreographyRunBinding: run.binding, Node: w.Node,
			Cursor: run.frontier.Cursor(), MaxEvents: compiledEventPageSize})
		run.isFeedReachable = err == nil
		if err != nil {
			retired, retireErr := w.retireSealedCompiledRun(ctx, run)
			if retired {
				return compiledSelectionProgress, nil
			}
			return progress, errors.Join(err, retireErr)
		}
		changed, err := w.applyCompiledEventPage(run, page)
		if err != nil {
			return progress, err
		}
		progress = progress || changed
		if !page.More {
			run.completeClaimRefresh()
			return progress, nil
		}
	}
}

func (w *Worker) applyCompiledEventPage(run *workerCompiledRun, page ChoreographyEventPage) (bool, error) {
	if err := run.verifyClaimRefreshPage(page); err != nil {
		return compiledNoSelectionProgress, err
	}
	var repeats map[int]bool
	if err := run.frontier.applyEventPage(page, func(index int) {
		if repeats == nil {
			repeats = make(map[int]bool)
		}
		repeats[index] = true
	}); err != nil {
		return compiledNoSelectionProgress, err
	}
	events := page.Events
	if len(repeats) != compiledNoSignedEvents {
		events = make([]ChoreographyEvent, compiledNoSignedEvents, len(page.Events)-len(repeats))
		for index, event := range page.Events {
			if !repeats[index] {
				events = append(events, event)
			}
		}
	}
	for _, event := range events {
		if event.Kind == ChoreographyInitializationComplete && run.membershipEpoch == compiledMissingIdentity {
			run.membershipEpoch = event.LedgerOID
		}
		if event.Node == w.Node &&
			(event.Kind == ChoreographyMemberJoined || event.Kind == ChoreographyMemberCapacityChanged) {
			run.membershipEpoch = event.LedgerOID
		}
		if event.Node == w.Node && event.Kind == ChoreographyAssignmentOffered {
			w.requestListing()
		}
		if (event.Kind == ChoreographyTerminal || event.Kind == ChoreographyRetryReady ||
			event.Kind == ChoreographyPickupSettled) && event.Weight > compiledNoLeaseWeight && event.Budget != compiledMissingIdentity {
			for taskID, parked := range run.parked {
				if parked.scope == compiledCapacityScopeBudget && parked.resource == event.Budget ||
					parked.scope == compiledCapacityScopeNode && parked.resource == event.Node {
					if task := run.frontier.tasks[taskID]; task != nil && task.state == frontierPending {
						if err := run.frontier.RequeueFenced(taskID); err != nil {
							return compiledNoSelectionProgress, err
						}
					}
					delete(run.parked, taskID)
				}
			}
		}
	}
	w.notifyClaimedFinality(run.binding, events)
	return len(page.Events) != compiledNoSignedEvents, nil
}

func (w *Worker) pickCompiledTasks(ctx context.Context, run *workerCompiledRun) (bool, error) {
	progress := compiledNoSelectionProgress
	for _, pending := range run.pending {
		settle := w.settleCompiledClaim
		if pending.continuation != nil {
			settle = w.settleContinuationClaim
		}
		settled, err := settle(ctx, run, pending)
		if err != nil {
			return progress, err
		}
		progress = progress || settled != compiledClaimUnsettled
	}
	if run.claimRefresh != nil || run.isQuarantined || !w.isStateOwned() ||
		run.frontier.stopped || run.frontier.sealed || run.frontier.head == len(run.frontier.ready) {
		return progress, nil
	}
	if err := w.Seen.Persist(); err != nil {
		return progress, err
	}
	if len(w.slots) == cap(w.slots) {
		proposed, err := w.pickClaimAhead(ctx, run)
		return progress || proposed, err
	}
	limit := len(run.frontier.ready) - run.frontier.head
	heldCapacityWarned := compiledClaimHeldCapacityNotWarned
	for tried := compiledFirstSelectionIndex; tried < limit && len(w.slots) < cap(w.slots); tried++ {
		selected, found, err := run.frontier.SelectReady()
		if err != nil {
			return progress, err
		}
		if !found {
			break
		}
		if run.pending[selected.Spec.Task] != nil || run.parked[selected.Spec.Task].scope != compiledMissingIdentity {
			continue
		}
		pending, err := w.prepareCompiledProposal(ctx, run, selected)
		if err != nil {
			return progress, w.restoreUnproposedSelection(run, selected.Spec.Task, err)
		}
		reservation, err := w.reserveCompiledProposal(ctx, run, selected, pending)
		if err != nil {
			return progress, w.restoreUnproposedSelection(run, selected.Spec.Task, err)
		}
		if reservation != compiledReservationHeld {
			if reservation == compiledReservationUnavailable {
				heldCapacityWarned = w.warnHeldNodeCapacity(ctx, heldCapacityWarned)
			}
			if err := run.frontier.ReturnUnproposed(selected.Spec.Task); err != nil {
				return progress, err
			}
			if reservation == compiledReservationSlotsFull {
				return progress, nil
			}
			continue
		}
		run.pending[selected.Spec.Task] = pending
		if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(choreographyClaimProposedMessage,
				logger.Str(ChoreographyRunLogField, run.binding.Run),
				logger.Str(ChoreographyTaskLogField, selected.Spec.Task),
				logger.Int(ChoreographyAttemptLogField, selected.Attempt),
				logger.Str(ChoreographyPickupLogField, pending.proposal.PickupID))
		}
		settled, err := w.settleCompiledClaim(ctx, run, pending)
		if err != nil {
			return progress, err
		}
		progress = progress || settled != compiledClaimUnsettled
		if settled == compiledClaimNeedsRefresh || run.isQuarantined {
			return progress, nil
		}
	}
	return progress, nil
}

func (w *Worker) settleCompiledClaim(ctx context.Context, run *workerCompiledRun,
	pending *workerCompiledClaim) (compiledClaimSettlement, error) {
	if pending.ahead != nil && pending.ahead.assignment != nil {
		return w.startGrantedAhead(ctx, run, pending)
	}
	proposal := pending.proposal
	receipt, settled, err := w.submitReturnClaim(ctx, run.channel, proposal)
	if !settled {
		// An unknown outcome retains the exact proposal and physical lease.
		return compiledClaimUnsettled, err
	}
	if receipt.GraphRootOID != run.rootOID || receipt.Task != proposal.Task ||
		receipt.Node != w.Node || receipt.Branch != proposal.Branch {
		return compiledClaimUnsettled, fmt.Errorf(compiledNoticeIdentityError)
	}
	if receipt.Refused {
		w.logCompiledClaimRefusal(run, receipt)
		refresh, err := run.prepareClaimRefresh(proposal, receipt)
		if err != nil {
			return compiledClaimUnsettled, err
		}
		if err := w.releaseNodeSlot(ctx, pending.lease, receipt.FenceOID); err != nil {
			return compiledClaimUnsettled, err
		}
		w.releaseProposalSlot(pending)
		delete(run.pending, proposal.Task)
		if receipt.RefusalReason == ChoreographyRefusalStale {
			if err := run.requeueStaleClaim(proposal.Task); err != nil {
				return compiledClaimUnsettled, err
			}
			run.claimRefresh = refresh
			if outputLog := executionLogger(w.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
				outputLog.Warn(choreographyStaleRefreshMessage,
					logger.Str(ChoreographyRunLogField, run.binding.Run),
					logger.Str(ChoreographyTaskLogField, proposal.Task))
			}
			return compiledClaimNeedsRefresh, nil
		} else if receipt.RefusalReason == ChoreographyRefusalNotReady {
			run.claimRefresh = refresh
			return compiledClaimNeedsRefresh, nil
		} else if receipt.RefusalReason == ChoreographyRefusalBindingsMismatch {
			w.quarantineMismatchedBindings(run, proposal)
		} else if receipt.RefusalReason == ChoreographyRefusalCapacity {
			resource := receipt.Budget
			if receipt.CapacityScope == compiledCapacityScopeNode {
				resource = w.Node
			}
			run.parked[proposal.Task] = compiledParkedCapacity{
				scope: receipt.CapacityScope, resource: resource}
		}
		return compiledClaimSettled, nil
	}
	if !receipt.Accepted || receipt.AssignmentOID == compiledMissingIdentity {
		return compiledClaimUnsettled, fmt.Errorf(compiledNoticeIdentityError)
	}
	if run.interpreted != nil && pending.frame == nil {
		return compiledClaimUnsettled, fmt.Errorf(interpretedReadyFrameMissingError)
	}
	if ahead := pending.ahead; ahead != nil && ahead.grantedAt.IsZero() {
		ahead.grantedAt = time.Now()
	}
	assignment, head, err := w.fetchGrantedAssignment(ctx, run, proposal, receipt)
	if err != nil {
		return compiledClaimUnsettled, err
	}
	if err := checkGrantedAssignmentBindings(*assignment, grantedClaimIdentity{
		inputsDigest: proposal.InputsDigest, identity: proposal.Bindings, frame: pending.frame}); err != nil {
		return compiledClaimUnsettled, err
	}
	if pending.ahead != nil {
		return w.holdGrantedAhead(ctx, run, pending, assignment, receipt)
	}
	assignmentTip := ChainTip{OID: receipt.AssignmentOID, Branch: proposal.Branch,
		Kind: MessageAssignment}
	started, done, err := w.startReturnedClaim(returnedClaimStart{
		LookupContext: ctx, TaskContext: ctx, Tip: assignmentTip,
		Assignment: *assignment, ClaimOID: receipt.OID, Held: []NodeSlotLease{pending.lease},
		VerifiedHead: head, ClaimsAhead: run.bootstrap.ClaimsAhead,
	})
	if done {
		delete(run.pending, proposal.Task)
	}
	if started {
		return compiledClaimSettled, err
	}
	return compiledClaimUnsettled, err
}

// fetchGrantedAssignment fetches an accepted claim's task ref and verifies
// its assignment against the run and the proposal, all but its input
// identity, which checkGrantedAssignmentBindings checks.
func (w *Worker) fetchGrantedAssignment(ctx context.Context, run *workerCompiledRun,
	proposal ChoreographyClaimProposal, receipt ChoreographyReceipt) (*Assignment, gitx.RemoteHead, error) {
	mailbox, ok := w.Mailbox.(*GitMailbox)
	if !ok {
		return nil, gitx.RemoteHead{}, fmt.Errorf(compiledNoticeMailboxError)
	}
	head, err := verifyFetchedCompiledClaim(ctx, mailbox, proposal, receipt)
	if err != nil {
		return nil, gitx.RemoteHead{}, err
	}
	assignment, err := mailbox.VerifyAssignmentCarriers(ctx, receipt.AssignmentOID,
		w.Report.Limits.MaxManifestBytes)
	if err != nil {
		return nil, gitx.RemoteHead{}, err
	}
	if assignment == nil || assignment.GraphRootOID != run.rootOID ||
		assignment.BootstrapOID != run.bootstrapOID ||
		assignment.GraphDigest != run.binding.GraphDigest ||
		assignment.Node != w.Node || assignment.Task != proposal.Task ||
		assignment.Attempt != proposal.Attempt || assignment.Branch != proposal.Branch {
		return nil, gitx.RemoteHead{}, fmt.Errorf(compiledNoticeIdentityError)
	}
	if err := VerifyChoreographyAssignmentTemplate(run.templates[proposal.Task], *assignment); err != nil {
		return nil, gitx.RemoteHead{}, err
	}
	return assignment, head, nil
}

// grantedClaimIdentity is the input identity a granted claim must bind: the
// proposal's own for an ordinary claim, the one the node derives from the
// signed feed for a continuation.
type grantedClaimIdentity struct {
	inputsDigest string
	identity     ChoreographyTaskBindings
	frame        *InterpretedReadyFrame
}

// checkGrantedAssignmentBindings checks the assignment's inputs digest and
// complete bindings against the identity the node expects.
func checkGrantedAssignmentBindings(assignment Assignment, expected grantedClaimIdentity) error {
	if assignment.InputsDigest != expected.inputsDigest {
		return fmt.Errorf(compiledNoticeIdentityError)
	}
	fullBindings := ChoreographyTaskBindings{Repositories: assignment.Repositories,
		Inputs: assignment.Inputs, Exports: assignment.Exports, Env: assignment.Env,
		PredecessorResultOIDs: expected.identity.PredecessorResultOIDs,
		PreparedInputOID:      expected.identity.PreparedInputOID}
	digest, err := DigestChoreographyTaskBindings(fullBindings)
	if err != nil {
		return err
	}
	if digest != assignment.BindingsDigest {
		return fmt.Errorf(compiledNoticeIdentityError)
	}
	if expected.frame == nil {
		return nil
	}
	interpretedDigest, err := DigestChoreographyTaskBindings(expected.frame.Bindings)
	if err != nil {
		return err
	}
	if interpretedDigest != assignment.BindingsDigest {
		return fmt.Errorf(interpretedReadyFrameMismatchError)
	}
	return nil
}

// verifyFetchedCompiledClaim imports only the advertised canonical task ref.
// The accepted HTTP receipt names an object that a different Git store does
// not yet have; its signed exact claim must also be on that ref's first-parent
// history before the assignment can be used. It answers the task ref as the
// fetch found it, so the start that follows does not read it again.
func verifyFetchedCompiledClaim(ctx context.Context, mailbox *GitMailbox,
	proposal ChoreographyClaimProposal, receipt ChoreographyReceipt) (gitx.RemoteHead, error) {
	isPresent, err := mailbox.fetchPresentBranch(ctx, proposal.Branch)
	if err != nil {
		return gitx.RemoteHead{}, err
	}
	if !isPresent {
		return gitx.RemoteHead{}, &Rejection{Reason: ReasonChain}
	}
	tip, err := mailbox.remote.ResolveFetchedCommitTip(ctx,
		gitx.TransportRefPrefix+proposal.Branch, receipt.OID, mailbox.maxDepth)
	if err != nil {
		return gitx.RemoteHead{}, &Rejection{Reason: ReasonChain}
	}
	// Remembered at what was just fetched, as Reread remembers its read.
	mailbox.rememberObserved(proposal.Branch, tip)
	head := gitx.RemoteHead{Name: proposal.Branch, OID: tip}
	if err := verifyFetchedCompiledClaimDocument(ctx, mailbox, proposal, receipt); err != nil {
		return gitx.RemoteHead{}, err
	}
	return head, nil
}

// verifyFetchedCompiledClaimDocument checks the fetched claim's parent and
// signed document against the proposal and the receipt.
func verifyFetchedCompiledClaimDocument(ctx context.Context, mailbox *GitMailbox,
	proposal ChoreographyClaimProposal, receipt ChoreographyReceipt) error {
	parents, err := mailbox.plumbing.CommitParents(ctx, receipt.OID)
	if err != nil || len(parents) != compiledExactClaimParentCount || parents[compiledFirstParentIndex] != receipt.AssignmentOID {
		return &Rejection{Reason: ReasonChain}
	}
	data, err := readChoreographyFinalityDocument(ctx, choreographyFinalityDocumentQuery{
		Mailbox: mailbox, OID: receipt.OID, Kind: choreographyClaimKind,
		MaxBytes: returnReplyLimit})
	if err != nil {
		return err
	}
	var signed ChoreographyClaimProposal
	if strictJSON(data, &signed) != nil {
		return &Rejection{Reason: ReasonChain}
	}
	digest, err := ChoreographyProposalDigest(signed)
	if err != nil || digest != receipt.ProposalDigest ||
		signed.ChoreographyRunBinding != proposal.ChoreographyRunBinding ||
		signed.GraphRootOID != proposal.GraphRootOID || signed.Task != proposal.Task ||
		signed.Attempt != proposal.Attempt || signed.Node != proposal.Node ||
		signed.Branch != proposal.Branch || signed.ProposalID != proposal.ProposalID ||
		signed.ExpectedOID != proposal.ExpectedOID {
		return &Rejection{Reason: ReasonChain}
	}
	return nil
}

// logRunJoined is the choreographer's started line for one run: the node
// line at process start cannot name a mode, because a node serves runs of
// every mode the orchestrators choose.
func (w *Worker) logRunJoined(run *workerCompiledRun, isLate bool) {
	if outputLog := executionLogger(w.Log, logger.LevelInfo); outputLog.IsEnabled(logger.LevelInfo) {
		outputLog.Info(choreographyRunJoinedMessage,
			logger.Str(ChoreographyRunLogField, run.binding.Run),
			logger.Str(ChoreographyModeLogField, run.bootstrap.Mode),
			logger.Bool(choreographyJoinLateLogField, isLate))
	}
}
