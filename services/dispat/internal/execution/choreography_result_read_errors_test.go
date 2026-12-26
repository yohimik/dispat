// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"encoding/json"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	resultReadErrorsTask       = "core:build"
	resultReadErrorsNode       = "peer"
	resultReadErrorsLimitBytes = 1 << 20
	resultReadErrorsForeignKey = "result-read-errors-foreign-key"
)

// resultReadErrorsBreak names the one layer of a signed Result chain a row
// corrupts; the zero value builds the intact chain.
type resultReadErrorsBreak struct {
	decisionKind, receiptKind, resultKind                MessageKind
	decisionParents, receiptParents                      func(chain resultReadErrorsChain) []string
	forgeDecision, forgeReceipt, forgeResult             bool
	decision                                             func(*ChoreographyDecision)
	proposal                                             func(*ChoreographyResultProposal)
	result                                               func(*Result)
	outputsOnResult, outputsOnReceipt, outputsOnDecision bool
}

type resultReadErrorsChain struct {
	claim, result, receipt, decision string
	binding                          ChoreographyRunBinding
}

func (c resultReadErrorsChain) terminal() ChoreographyEvent {
	return ChoreographyEvent{Kind: ChoreographyTerminal, Task: resultReadErrorsTask, Attempt: 1, Node: resultReadErrorsNode,
		TaskOID: c.decision, ResultReceiptOID: c.receipt, OutputOID: c.result}
}

func (c resultReadErrorsChain) accepted() ChoreographyEvent {
	return ChoreographyEvent{Kind: ChoreographyResultAccepted, Task: resultReadErrorsTask, Attempt: 1, Node: resultReadErrorsNode,
		TaskOID: c.receipt, OutputOID: c.result}
}

func resultReadErrorsBuild(t *testing.T, fixture *mailboxFixture, brk resultReadErrorsBreak) resultReadErrorsChain {
	t.Helper()
	signer, err := NewSigner(resultReadErrorsForeignKey)
	require.NoError(t, err)
	forged := NewGitMailbox(fixture.endpoint, fixture.git, signer, zerolog.Nop())
	plumbing := gitx.NewPlumbing(fixture.git)
	outputTree := plumbing.MakeTree(t.Context(), nil)
	require.NoError(t, plumbing.Err())
	outputs := []gitx.TreeEntry{{Mode: gitx.TreeModeDir, Type: "tree", OID: outputTree, Name: outputsDir}}
	commit := func(forge bool, kind, fallback MessageKind, document any, parents []string, carry bool) string {
		mailbox := fixture.mailbox
		if forge {
			mailbox = forged
		}
		if kind == "" {
			kind = fallback
		}
		data, err := json.Marshal(document)
		require.NoError(t, err)
		var carried []gitx.TreeEntry
		if carry {
			carried = outputs
		}
		oid, err := mailbox.commitMessage(t.Context(), kind, data, parents, carried)
		require.NoError(t, err)
		return oid
	}
	chain := resultReadErrorsChain{binding: ChoreographyRunBinding{Run: "run", Generation: "generation", PlanDigest: "plan", GraphDigest: "graph"}}
	branch := FormatChoreographyTaskBranch(chain.binding.Run, resultReadErrorsTask)
	chain.claim = commit(false, choreographyClaimKind, "", map[string]string{}, nil, false)
	result := Result{Header: Header{Run: chain.binding.Run, Generation: chain.binding.Generation, PlanDigest: chain.binding.PlanDigest,
		Task: resultReadErrorsTask, Attempt: 1, Node: resultReadErrorsNode, Branch: branch},
		Status: StatusSucceeded, Assignment: chain.claim, Outputs: &OutputManifest{OutputTree: outputTree}}
	if brk.result != nil {
		brk.result(&result)
	}
	chain.result = commit(brk.forgeResult, brk.resultKind, MessageResult, result, nil, brk.outputsOnResult)
	proposal := ChoreographyResultProposal{ChoreographyRunBinding: chain.binding, Task: resultReadErrorsTask, Attempt: 1,
		Node: resultReadErrorsNode, Branch: branch, ResultDigest: chain.result, ClaimOID: chain.claim}
	if brk.proposal != nil {
		brk.proposal(&proposal)
	}
	receiptParents := []string{chain.claim, chain.result}
	if brk.receiptParents != nil {
		receiptParents = brk.receiptParents(chain)
	}
	chain.receipt = commit(brk.forgeReceipt, brk.receiptKind, choreographyResultKind, proposal, receiptParents, brk.outputsOnReceipt)
	decision := ChoreographyDecision{ChoreographyRunBinding: chain.binding, Task: resultReadErrorsTask, Branch: branch,
		Attempt: 1, Node: resultReadErrorsNode, ResultOID: chain.receipt}
	if brk.decision != nil {
		brk.decision(&decision)
	}
	decisionParents := []string{chain.receipt}
	if brk.decisionParents != nil {
		decisionParents = brk.decisionParents(chain)
	}
	chain.decision = commit(brk.forgeDecision, brk.decisionKind, choreographyDecisionKind, decision, decisionParents, brk.outputsOnDecision)
	return chain
}

func resultReadErrorsRequireRefusal(t *testing.T, err error, reason RejectReason) {
	t.Helper()
	if reason == "" {
		require.Error(t, err)
		return
	}
	var rejection *Rejection
	require.ErrorAs(t, err, &rejection)
	require.Equal(t, reason, rejection.Reason)
}

// TestResultReadErrorsCompletedResultRefusesEveryBrokenLayer reads a
// terminal's Result through one chain per row whose one layer is wrong.
func TestResultReadErrorsCompletedResultRefusesEveryBrokenLayer(t *testing.T) {
	fixture := newMailboxFixture(t)
	noParents := func(resultReadErrorsChain) []string { return nil }
	rows := []struct {
		name   string
		brk    resultReadErrorsBreak
		event  func(resultReadErrorsChain) ChoreographyEvent
		reason RejectReason
		want   string
	}{
		{name: "decision object missing", reason: "", event: func(c resultReadErrorsChain) ChoreographyEvent {
			event := c.terminal()
			event.TaskOID = blockedVerifyErrorsMissingOID
			return event
		}},
		{name: "decision of another receipt", reason: ReasonChain, brk: resultReadErrorsBreak{decisionParents: noParents}},
		{name: "decision of another kind", reason: ReasonChain, brk: resultReadErrorsBreak{decisionKind: choreographyClaimKind}},
		{name: "decision signed by another key", brk: resultReadErrorsBreak{forgeDecision: true}},
		{name: "decision of another node", reason: ReasonChain, brk: resultReadErrorsBreak{
			decision: func(d *ChoreographyDecision) { d.Node = "other" }}},
		{name: "receipt with one parent", reason: ReasonChain, brk: resultReadErrorsBreak{
			receiptParents: func(c resultReadErrorsChain) []string { return []string{c.claim} }}},
		{name: "receipt of another kind", reason: ReasonChain, brk: resultReadErrorsBreak{receiptKind: choreographyClaimKind}},
		{name: "receipt signed by another key", brk: resultReadErrorsBreak{forgeReceipt: true}},
		{name: "receipt of another attempt", reason: ReasonChain, brk: resultReadErrorsBreak{
			proposal: func(p *ChoreographyResultProposal) { p.Attempt = 2 }}},
		{name: "result of another kind", reason: ReasonChain, brk: resultReadErrorsBreak{resultKind: choreographyClaimKind}},
		{name: "result signed by another key", brk: resultReadErrorsBreak{forgeResult: true}},
		{name: "failed result behind a success", reason: ReasonChain, brk: resultReadErrorsBreak{
			result:   func(r *Result) { r.Status = StatusFailed },
			decision: func(d *ChoreographyDecision) { d.Succeeded = true }}, event: func(c resultReadErrorsChain) ChoreographyEvent {
			event := c.terminal()
			event.Succeeded = true
			return event
		}},
		{name: "result without its outputs", want: choreographyTaskBranchOutputMismatchError},
		{name: "receipt without the outputs", want: choreographyTaskBranchOutputMismatchError,
			brk: resultReadErrorsBreak{outputsOnResult: true}},
		{name: "decision without the outputs", want: choreographyTaskBranchOutputMismatchError,
			brk: resultReadErrorsBreak{outputsOnResult: true, outputsOnReceipt: true}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			chain := resultReadErrorsBuild(t, fixture, row.brk)
			event := chain.terminal()
			if row.event != nil {
				event = row.event(chain)
			}
			result, err := fixture.mailbox.ReadChoreographyCompletedResult(t.Context(), ChoreographyCompletedResultQuery{
				Binding: chain.binding, Task: resultReadErrorsTask, Event: event}, resultReadErrorsLimitBytes)
			if row.want != "" {
				require.EqualError(t, err, row.want)
			} else {
				resultReadErrorsRequireRefusal(t, err, row.reason)
			}
			require.Equal(t, Result{}, result)
		})
	}
	chain := resultReadErrorsBuild(t, fixture, resultReadErrorsBreak{outputsOnResult: true, outputsOnReceipt: true, outputsOnDecision: true})
	result, err := fixture.mailbox.ReadChoreographyCompletedResult(t.Context(), ChoreographyCompletedResultQuery{
		Binding: chain.binding, Task: resultReadErrorsTask, Event: chain.terminal()}, resultReadErrorsLimitBytes)
	require.NoError(t, err, "the intact chain is read")
	require.Equal(t, chain.claim, result.Assignment)
	_, err = fixture.mailbox.ReadChoreographyCompletedResult(t.Context(), ChoreographyCompletedResultQuery{
		Binding: chain.binding, Task: resultReadErrorsTask}, resultReadErrorsLimitBytes)
	require.EqualError(t, err, choreographyResultReadIncompleteCompletedError)
}

// TestResultReadErrorsAcceptedResultRefusesEveryBrokenLayer reads an
// accepted Result before any decision through one broken chain per row.
func TestResultReadErrorsAcceptedResultRefusesEveryBrokenLayer(t *testing.T) {
	fixture := newMailboxFixture(t)
	rows := []struct {
		name   string
		brk    resultReadErrorsBreak
		reason RejectReason
		want   string
	}{
		{name: "receipt with one parent", reason: ReasonChain, brk: resultReadErrorsBreak{
			receiptParents: func(c resultReadErrorsChain) []string { return []string{c.claim} }}},
		{name: "receipt of another kind", reason: ReasonChain, brk: resultReadErrorsBreak{receiptKind: choreographyClaimKind}},
		{name: "receipt signed by another key", brk: resultReadErrorsBreak{forgeReceipt: true}},
		{name: "receipt of another node", reason: ReasonChain, brk: resultReadErrorsBreak{
			proposal: func(p *ChoreographyResultProposal) { p.Node = "other" }}},
		{name: "result signed by another key", brk: resultReadErrorsBreak{forgeResult: true}},
		{name: "result of another attempt", reason: ReasonChain, brk: resultReadErrorsBreak{
			result: func(r *Result) { r.Attempt = 2 }}},
		{name: "result without its outputs", want: choreographyTaskBranchOutputMismatchError},
		{name: "receipt without the outputs", want: choreographyTaskBranchOutputMismatchError,
			brk: resultReadErrorsBreak{outputsOnResult: true}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			chain := resultReadErrorsBuild(t, fixture, row.brk)
			result, err := fixture.mailbox.ReadChoreographyAcceptedResult(t.Context(), chain.binding, chain.accepted(), resultReadErrorsLimitBytes)
			if row.want != "" {
				require.EqualError(t, err, row.want)
			} else {
				resultReadErrorsRequireRefusal(t, err, row.reason)
			}
			require.Equal(t, Result{}, result)
		})
	}
	_, err := fixture.mailbox.ReadChoreographyAcceptedResult(t.Context(), ChoreographyRunBinding{}, ChoreographyEvent{}, resultReadErrorsLimitBytes)
	require.EqualError(t, err, choreographyResultReadIncompleteAcceptedError)
}
