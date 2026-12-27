//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	nativeResumeTask            = "core:beforeAll"
	nativeResumePackage         = "core"
	nativeResumeUnrelatedTask   = "elsewhere:build"
	nativeResumeOtherNode       = "different-node"
	nativeResumeCapacity        = 2
	nativeResumeRelativeMailbox = "relative-mailbox"
	nativeResumeNodeMismatch    = "physical node"
	nativeResumeLedgerMismatch  = "ledger root"
	nativeResumeTaskMismatch    = "reservation root"
	nativeResumeEndpointError   = "relative endpoint"
	nativeResumeStoreError      = "could not reopen the signed object store"
	nativeResumeFailureHex      = "a"
)

type nativeResumeFixture struct {
	worker  *Worker
	persist *GitChoreographyPersist
	root    string
	intent  NodeSlotIntent
	control NodeSlotLease
}

func newNativeResumeFixture(t *testing.T) nativeResumeFixture {
	t.Helper()
	ctx := t.Context()
	root := nodeSlotsErrorsRoot(t)
	authority, err := OpenNodeSlotAuthority(ctx, root, workerPickupTestNode, nativeResumeCapacity)
	require.NoError(t, err)
	source, persist, binding, spec := newChoreographyLedgerFixtureWithAuthority(t, authority.AuthorityID(),
		ChoreographyTaskSpec{Task: nativeResumeTask, Package: nativeResumePackage, Kind: KindBuild,
			Placement: PlacementOrchestrator, ExecutorOwned: true, EligibleNodes: []string{workerPickupTestNode}})
	worker := &Worker{Node: workerPickupTestNode, Mailbox: source.second(t).mailbox, NodeSlots: authority, Log: zerolog.Nop(),
		Report: NodeReport{Limits: TransferLimits{
			MaxManifestBytes: workerPickupTestDocumentLimit, MaxPackBytes: workerPickupTestDocumentLimit}}}
	intent := NodeSlotIntent{Run: binding.Run, Task: spec.Task, Attempt: nodeSlotMinimumAttemptCount, Weight: spec.Weight,
		NativeRecovery: &NodeSlotNativeRecoveryLocator{Binding: binding, CanonicalEndpoint: source.endpoint,
			BootstrapOID: persist.opts.BootstrapOID, LedgerRootOID: persist.opts.Ledger.OID,
			TaskBranch: spec.Branch, ReservationOID: spec.ReservationOID, Kind: spec.Kind, Node: worker.Node}}
	control, acquired, err := authority.TryReserve(ctx, nodeSlotsErrorsIntent(nativeResumeUnrelatedTask))
	require.NoError(t, err)
	require.True(t, acquired)
	return nativeResumeFixture{worker: worker, persist: persist, root: root, intent: intent, control: control}
}

func TestColdNativeSlotKeepsWeightWhenItsRetainedLocatorDisagrees(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*NodeSlotNativeRecoveryLocator)
		want   func(original, altered NodeSlotNativeRecoveryLocator) string
	}{
		{nativeResumeNodeMismatch, func(n *NodeSlotNativeRecoveryLocator) { n.Node = nativeResumeOtherNode },
			func(_, _ NodeSlotNativeRecoveryLocator) string { return nodeSlotNativeRunEndpointMismatchErrorText }},
		{nativeResumeLedgerMismatch, func(n *NodeSlotNativeRecoveryLocator) { n.LedgerRootOID = n.BootstrapOID },
			func(_, _ NodeSlotNativeRecoveryLocator) string { return nodeSlotNativeLedgerTaskMismatchErrorText }},
		{nativeResumeTaskMismatch, func(n *NodeSlotNativeRecoveryLocator) { n.ReservationOID = n.BootstrapOID },
			func(original, altered NodeSlotNativeRecoveryLocator) string {
				return fmt.Sprintf(nodeSlotNativeTaskRootMismatchErrorFormat, original.ReservationOID, altered.ReservationOID)
			}},
		{nativeResumeEndpointError, func(n *NodeSlotNativeRecoveryLocator) { n.CanonicalEndpoint = nativeResumeRelativeMailbox },
			func(_, _ NodeSlotNativeRecoveryLocator) string {
				message, _, _ := strings.Cut(nodeSlotInvalidRetainedEndpointErrorFormat, "%")
				return message
			}},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()
			fixture := newNativeResumeFixture(t)
			intent := fixture.intent
			altered := *intent.NativeRecovery
			test.mutate(&altered)
			intent.NativeRecovery = &altered
			lease, acquired, err := fixture.worker.NodeSlots.TryReserve(ctx, intent)
			require.NoError(t, err)
			require.True(t, acquired)
			authority, err := OpenNodeSlotAuthority(ctx, fixture.root, fixture.worker.Node, nativeResumeCapacity)
			require.NoError(t, err)
			fixture.worker.NodeSlots = authority

			err = fixture.worker.RecoverHeldNodeSlotsForRun(ctx, intent.Run)

			require.ErrorContains(t, err, test.want(*fixture.intent.NativeRecovery, altered))
			held, err := authority.Held(ctx)
			require.NoError(t, err)
			require.ElementsMatch(t, []NodeSlotLease{lease, fixture.control}, held)
			_, acquired, err = authority.TryReserve(ctx, nodeSlotsErrorsIntent(nodeSlotsErrorsOtherTask))
			require.NoError(t, err)
			require.False(t, acquired)
		})
	}
}

func TestColdNativeSlotReplaysSignedBlockAfterInterruptedLocalSettlement(t *testing.T) {
	ctx := t.Context()
	fixture := newNativeResumeFixture(t)
	worker := fixture.worker
	authority := worker.NodeSlots
	lease, acquired, err := authority.TryReserve(ctx, fixture.intent)
	require.NoError(t, err)
	require.True(t, acquired)
	opts := choreographyFixtureBrokerOptions(fixture.persist)
	opts.OutcomePolicy = preparedBrokerPolicy{}
	broker, err := RecoverFirstNodeBroker(ctx, opts)
	require.NoError(t, err)
	require.NoError(t, broker.AcceptBlocked(ctx, ChoreographyBlockedOutcome{
		ChoreographyRunBinding: fixture.intent.NativeRecovery.Binding, Task: fixture.intent.Task,
		Package: nativeResumePackage, BlockedBy: nativeResumePackage, PackageOutcome: string(release.OutcomeFailed),
		LocalFailure: &ChoreographyLocalFailureEvidence{Part: release.PartInputs,
			ErrorSHA256: strings.Repeat(nativeResumeFailureHex, choreographyFailureDigestHexSize)}}))
	storeErr := errors.New(nativeResumeStoreError)
	worker.PrepareStore = func(context.Context) error { return storeErr }
	require.ErrorIs(t, worker.RecoverHeldNodeSlotsForRun(ctx, fixture.intent.Run), storeErr)
	held, err := authority.Held(ctx)
	require.NoError(t, err)
	require.ElementsMatch(t, []NodeSlotLease{lease, fixture.control}, held)

	worker.PrepareStore = func(context.Context) error {
		return os.Chmod(authority.leaseDir(), nodeSlotsErrorsReadOnlyMode)
	}
	t.Cleanup(func() { require.NoError(t, os.Chmod(authority.leaseDir(), nodeSlotPrivateDirectoryMode)) })
	require.ErrorIs(t, worker.RecoverHeldNodeSlotsForRun(ctx, fixture.intent.Run), os.ErrPermission)
	require.FileExists(t, authority.leasePath(lease.ID))
	require.FileExists(t, filepath.Join(authority.dir, nodeSlotPendingTransactionFileName))
	require.NoError(t, os.Chmod(authority.leaseDir(), nodeSlotPrivateDirectoryMode))
	reopened, err := OpenNodeSlotAuthority(ctx, fixture.root, worker.Node, nativeResumeCapacity)
	require.NoError(t, err)
	held, err = reopened.Held(ctx)
	require.NoError(t, err)
	require.Equal(t, []NodeSlotLease{fixture.control}, held)
	require.NoFileExists(t, filepath.Join(reopened.dir, nodeSlotPendingTransactionFileName))
}
