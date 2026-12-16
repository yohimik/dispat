// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	// taskDocumentLimitTestWorkspacePackages is a workspace whose per-task
	// environment alone passes the 64 KiB reply ceiling, as 512 packages do.
	taskDocumentLimitTestWorkspacePackages = 600
	taskDocumentLimitTestManifestBytes     = 8 << 20
)

// workspaceEnvironment is the DISPAT_WORKSPACE_* part of a task's
// environment: four entries for every package of the workspace.
func workspaceEnvironment(packages int) []string {
	env := make([]string, 0, 4*packages)
	for i := range packages {
		key := fmt.Sprintf("DISPAT_WORKSPACE_P%d", i)
		env = append(env, key+fmt.Sprintf("_NAME=p%d", i), key+"_VERSION=0.0.0",
			key+"_CHANNEL=stable", key+"_RELEASING=false")
	}
	return env
}

// TestChoreographyLargeWorkspaceTaskDocumentsAreReadUnderTheSignedBound
// claims a task whose prepared carrier and assignment carry the environment
// of a 600-package workspace: larger than the reply ceiling and smaller than
// the run's signed maxManifestBytes. The first node signs the preparation,
// accepts the claim, and a restarted first node replays the ledger.
func TestChoreographyLargeWorkspaceTaskDocumentsAreReadUnderTheSignedBound(t *testing.T) {
	f := newGraphCarrierFixtureForTemplate(t, true, func(spec *ChoreographyTaskSpec) {
		spec.NeedsPreparedInput = true
	}, func(template *ChoreographyCompiledTemplate) {
		template.Limits = TransferLimits{MaxManifestBytes: taskDocumentLimitTestManifestBytes}
	})
	policy := ChoreographyJoinPolicy{AdmissionDurationSeconds: choreographyTestAdmissionSeconds,
		Authorized: []ChoreographyAuthorizedNode{{Name: "peer", CoordinationEndpoint: f.endpoint.endpoint}}}
	persist, err := NewGitChoreographyPersist(GitChoreographyOptions{Binding: f.binding,
		Mailbox: f.endpoint.mailbox, Ledger: ChoreographyLedgerReservation{Branch: FormatChoreographyLedgerBranch(f.binding.Run), OID: f.ledgerRoot},
		BootstrapOID: f.bootstrap, GraphRootOID: f.root, InitializationCompleteOID: f.complete,
		Tasks: f.carrier.Tasks, Templates: f.carrier.Templates, JoinPolicy: policy,
		AlgorithmVersion: ChoreographyGraphAlgorithmVersion, MaxPackBytes: 1 << 20,
		VerifyFirst:  func(context.Context) error { return nil },
		VerifyResult: func(context.Context, ChoreographyResultProposal, Result, *gitx.LocalGitx) error { return nil }})
	require.NoError(t, err)
	full := ChoreographyTaskBindings{Repositories: []AssignmentRepository{{Name: "repo", Path: ".", Snapshot: f.bootstrap}},
		Env: workspaceEnvironment(taskDocumentLimitTestWorkspacePackages)}
	carrier := ChoreographyPreparedCarrier{ChoreographyRunBinding: f.binding, GraphRootOID: f.root,
		Task: f.spec.Task, TemplateDigest: f.spec.TemplateDigest,
		PredecessorResultOIDs: []string{}, Bindings: full}
	carrierOID, err := f.endpoint.mailbox.PrepareChoreographyPreparedCarrier(t.Context(), carrier,
		taskDocumentLimitTestManifestBytes)
	require.NoError(t, err)
	_, err = f.endpoint.mailbox.ReadChoreographyPreparedCarrier(t.Context(), carrierOID, returnReplyLimit)
	require.Error(t, err, "the carrier must be larger than the reply ceiling for this test to mean anything")
	full.PreparedInputOID = carrierOID
	opts := FirstNodeBrokerOptions{Binding: f.binding, GraphRootOID: f.root, InitialMembershipEpochOID: f.complete,
		FirstNode: "first", Tasks: f.carrier.Tasks, Templates: f.carrier.Templates,
		Members: []ChoreographyRuntimeNode{{Name: "first", First: true, Platform: "linux/amd64", Capacity: 1, AuthorityID: "0123456789abcdef0123456789abcdef"},
			{Name: "peer", Platform: "linux/amd64", Capacity: 1, AuthorityID: "11111111111111111111111111111111"}},
		NodeCapacity: map[string]int{"first": 1, "peer": 1}, Budgets: map[string]int{ChoreographyBudgetBuild: 1},
		JoinPolicy: policy, ResolveBindings: func(context.Context, string, string) (ChoreographyTaskBindings, error) { return full, nil },
		Persist: persist}
	broker, err := NewFirstNodeBroker(opts)
	require.NoError(t, err)
	start, err := broker.StartExecution(t.Context())
	require.NoError(t, err)
	inputsDigest, err := ChoreographyReadyInputsDigest(f.binding, f.spec.Task, nil)
	require.NoError(t, err)
	identity := ChoreographyTaskBindings{}
	identityDigest, err := DigestChoreographyTaskBindings(identity)
	require.NoError(t, err)
	pickupID := NewChoreographyPickupID()
	proposal := ChoreographyClaimProposal{ChoreographyRunBinding: f.binding,
		Task: f.spec.Task, Attempt: 1, Node: "peer", Branch: f.spec.Branch, ExpectedOID: f.taskRoot,
		ExpectedLedgerOID: start.OID, GraphRootOID: f.root, MembershipEpochOID: f.complete,
		CapacityAuthorityID: "11111111111111111111111111111111", PickupID: pickupID,
		LeaseIntentID: nodeSlotLeaseID(NodeSlotIntent{Run: f.binding.Run, Task: f.spec.Task, Attempt: 1, PickupID: pickupID}),
		LeaseWeight:   1, InputsDigest: inputsDigest, TemplateDigest: f.spec.TemplateDigest,
		Bindings: identity, BindingsDigest: identityDigest, ProposalID: "large-workspace-first"}
	// The first proposal makes the first node sign the task's preparation,
	// which reads the large carrier back.
	first, err := broker.AcceptClaim(t.Context(), proposal)
	require.NoError(t, err)
	require.True(t, first.Refused)
	require.Equal(t, ChoreographyRefusalStale, first.RefusalReason)
	proposal.ExpectedLedgerOID = first.FenceOID
	proposal.Bindings = ChoreographyTaskBindings{PreparedInputOID: carrierOID}
	proposal.BindingsDigest, err = DigestChoreographyTaskBindings(proposal.Bindings)
	require.NoError(t, err)
	proposal.ProposalID = "large-workspace-retry"
	accepted, err := broker.AcceptClaim(t.Context(), proposal)
	require.NoError(t, err)
	require.True(t, accepted.Accepted, "refusal: %s", accepted.RefusalReason)
	view, err := f.endpoint.mailbox.OpenCarriedAssignment(t.Context(), accepted.AssignmentOID,
		taskDocumentLimitTestManifestBytes)
	require.NoError(t, err)
	require.Len(t, view.Assignment.Env, len(full.Env))

	restarted, err := NewGitChoreographyPersist(persist.opts)
	require.NoError(t, err)
	opts.Persist = restarted
	recovered, err := RecoverFirstNodeBroker(t.Context(), opts)
	require.NoError(t, err)
	require.Equal(t, accepted.OID, recovered.tasks[f.spec.Task].claim)
}
