//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	nodeSlotColdTask                = "pkg:build"
	nodeSlotColdNode                = "node-a"
	nodeSlotColdUnsubmittedProposal = "interrupted-preclaim"
	nodeSlotColdHeadRefPrefix       = "refs/heads/"
	nodeSlotColdTaskRefError        = "task ref temporarily unavailable"
	nodeSlotColdGraphRootCase       = "different graph root"
	nodeSlotColdTemplateCase        = "different task template"
	nodeSlotColdEpochCase           = "epoch outside the run ledger"
)

func TestColdNodeSlotKeepsCapacityUntilTaskRefCanBeRead(t *testing.T) {
	fixture := newNodeSlotColdRecoveryFixture(t)
	lease := fixture.reserve(fixture.intent)
	fixture.stopClaimsAndReopen()
	mailbox := fixture.worker.Mailbox.(*GitMailbox)
	real := mailbox.remote
	readError := errors.New(nodeSlotColdTaskRefError)
	mailbox.remote = &nodeSlotTaskRefFault{transportx: real,
		pattern: nodeSlotColdHeadRefPrefix + fixture.intent.Recovery.TaskBranch, err: readError}

	err := fixture.worker.RecoverHeldNodeSlots(t.Context())
	require.ErrorIs(t, err, readError)
	require.ErrorContains(t, err, fixture.intent.Recovery.TaskBranch)
	fixture.requireFull(lease)

	mailbox.remote = real
	require.NoError(t, fixture.worker.RecoverHeldNodeSlots(t.Context()))
	held, err := fixture.worker.NodeSlots.Held(t.Context())
	require.NoError(t, err)
	require.Equal(t, []NodeSlotLease{fixture.control}, held)
	_, acquired, err := fixture.worker.NodeSlots.TryReserve(t.Context(), nodeSlotsErrorsIntent(nodeSlotsErrorsOtherTask))
	require.NoError(t, err)
	require.True(t, acquired)
}

func TestColdNodeSlotRefusesLocatorOutsideTheSignedRun(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*NodeSlotRecoveryLocator)
		want   func(original, altered NodeSlotRecoveryLocator) string
	}{
		{name: nodeSlotColdGraphRootCase,
			mutate: func(locator *NodeSlotRecoveryLocator) { locator.GraphRootOID = locator.BootstrapOID },
			want: func(original, altered NodeSlotRecoveryLocator) string {
				return fmt.Sprintf(nodeSlotGraphRootMismatchErrorFormat, original.GraphRootOID, altered.GraphRootOID)
			}},
		{name: nodeSlotColdTemplateCase,
			mutate: func(locator *NodeSlotRecoveryLocator) { locator.TemplateDigest = locator.ProposalDigest },
			want: func(_, _ NodeSlotRecoveryLocator) string {
				return nodeSlotTemplateGraphMismatchErrorText
			}},
		{name: nodeSlotColdEpochCase,
			mutate: func(locator *NodeSlotRecoveryLocator) { locator.ExpectedLedgerOID = locator.GraphRootOID },
			want: func(_, _ NodeSlotRecoveryLocator) string {
				return nodeSlotEpochOutsideRunErrorText
			}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newNodeSlotColdRecoveryFixture(t)
			intent := fixture.intent
			altered := *intent.Recovery
			test.mutate(&altered)
			intent.Recovery = &altered
			lease := fixture.reserve(intent)
			fixture.stopClaimsAndReopen()

			err := fixture.worker.RecoverHeldNodeSlots(t.Context())

			require.EqualError(t, err, test.want(*fixture.intent.Recovery, altered))
			fixture.requireFull(lease)
		})
	}
}

type nodeSlotTaskRefFault struct {
	transportx
	pattern string
	err     error
}

func (f *nodeSlotTaskRefFault) ListRemoteHeads(ctx context.Context, endpoint, pattern string) ([]gitx.RemoteHead, error) {
	if pattern == f.pattern {
		return nil, f.err
	}
	return f.transportx.ListRemoteHeads(ctx, endpoint, pattern)
}

type nodeSlotColdRecoveryFixture struct {
	t       *testing.T
	root    string
	persist *GitChoreographyPersist
	worker  *Worker
	intent  NodeSlotIntent
	control NodeSlotLease
}

func newNodeSlotColdRecoveryFixture(t *testing.T) nodeSlotColdRecoveryFixture {
	t.Helper()
	ctx := t.Context()
	root := nodeSlotsErrorsRoot(t)
	authority, err := OpenNodeSlotAuthority(ctx, root, nodeSlotColdNode, nodeSlotDurableFullWeight)
	require.NoError(t, err)
	canonical, persist, binding, spec := newChoreographyLedgerFixtureWithAuthority(t, authority.AuthorityID(),
		ChoreographyTaskSpec{Task: nodeSlotColdTask, Kind: KindBuild, EligibleNodes: []string{nodeSlotColdNode}})
	proposal := ChoreographyClaimProposal{ChoreographyRunBinding: binding, Task: spec.Task,
		Attempt: nodeSlotMinimumAttemptCount, Node: nodeSlotColdNode, Branch: spec.Branch,
		ExpectedOID: spec.ReservationOID, InputsDigest: spec.InputsDigest,
		PickupID: NewChoreographyPickupID(), ProposalID: nodeSlotColdUnsubmittedProposal}
	completeChoreographyFixtureClaim(t, persist, &proposal)
	query, err := FormatClaimReceiptQuery(proposal)
	require.NoError(t, err)
	intent := NodeSlotIntent{Run: binding.Run, Task: spec.Task, Attempt: proposal.Attempt,
		PickupID: proposal.PickupID, Weight: spec.Weight, Recovery: &NodeSlotRecoveryLocator{
			Binding: binding, CanonicalEndpoint: canonical.endpoint, BootstrapOID: persist.opts.BootstrapOID,
			TaskBranch: spec.Branch, Kind: spec.Kind, ExpectedTaskOID: spec.ReservationOID,
			GraphRootOID: persist.opts.GraphRootOID, TemplateDigest: spec.TemplateDigest,
			ExpectedLedgerOID: proposal.ExpectedLedgerOID, ProposalDigest: query.ProposalDigest, Node: proposal.Node}}
	peer := canonical.second(t)
	fixture := nodeSlotColdRecoveryFixture{t: t, root: root, persist: persist, intent: intent, worker: &Worker{
		Node: proposal.Node, Endpoint: canonical.endpoint, Mailbox: peer.mailbox,
		NodeSlots: authority, Log: zerolog.Nop(), Report: NodeReport{Limits: TransferLimits{
			MaxManifestBytes: choreographyFixtureDefaultPackBytes, MaxPackBytes: choreographyFixtureDefaultPackBytes}},
	}}
	fixture.control = fixture.reserve(nodeSlotsErrorsIntent(nodeSlotDurableControlTask))
	return fixture
}

func (f nodeSlotColdRecoveryFixture) stopClaimsAndReopen() {
	f.t.Helper()
	ctx := f.t.Context()
	_, err := f.persist.StopClaims(ctx)
	require.NoError(f.t, err)
	authority, err := OpenNodeSlotAuthority(ctx, f.root, f.worker.Node, nodeSlotDurableFullWeight)
	require.NoError(f.t, err)
	f.worker.NodeSlots = authority
}

func (f nodeSlotColdRecoveryFixture) reserve(intent NodeSlotIntent) NodeSlotLease {
	f.t.Helper()
	lease, acquired, err := f.worker.NodeSlots.TryReserve(f.t.Context(), intent)
	require.NoError(f.t, err)
	require.True(f.t, acquired)
	return lease
}

func (f nodeSlotColdRecoveryFixture) requireFull(lease NodeSlotLease) {
	f.t.Helper()
	authority := f.worker.NodeSlots
	held, err := authority.Held(f.t.Context())
	require.NoError(f.t, err)
	require.ElementsMatch(f.t, []NodeSlotLease{f.control, lease}, held)
	_, acquired, err := authority.TryReserve(f.t.Context(), nodeSlotsErrorsIntent(nodeSlotsErrorsOtherTask))
	require.NoError(f.t, err)
	require.False(f.t, acquired)
}
