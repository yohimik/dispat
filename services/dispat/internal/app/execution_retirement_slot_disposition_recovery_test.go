//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

const (
	retirementDispositionNodeName               = "retirement-first"
	retirementDispositionGeneration             = "retirement-disposition-generation"
	retirementDispositionTaskName               = "core:record"
	retirementDispositionAuthorityCapacityCount = 2
	retirementDispositionRecoveryWeight         = 1
	retirementDispositionAttemptCount           = 1
	retirementDispositionDifferentRunDigit      = "8"
	retirementDispositionClaimDigit             = "9"
	retirementDispositionBlockedDigit           = "b"
	retirementDispositionDirectoryName          = "retired-leases"
	retirementDispositionRecordSuffix           = ".json"
	retirementDispositionDamagedDocument        = `{"lease":`
	retirementDispositionDamagedError           = "unexpected EOF"
	retirementDispositionAuthenticationError    = "retained first-node capacity cannot be authenticated"
	retirementDispositionClaimCases             = "changes to stored claim"
	retirementDispositionDurabilityCases        = "damaged disposition document"
	retirementDispositionLocatorCases           = "locator names another run"
)

func TestCheckoutRetirementReauthenticatesDurableNativeSlotDispositions(t *testing.T) {
	f := newRetirementStoreFixture(t)
	ctx := t.Context()
	home := t.TempDir()
	t.Setenv(retainedReleaseRecoveryHomeEnvName, home)
	t.Setenv(retainedReleaseRecoveryConfigEnvName, filepath.Join(home, retainedReleaseRecoveryCapacityConfigDirectory))
	slots, err := openSharedNodeSlots(ctx, retirementDispositionNodeName, retirementDispositionAuthorityCapacityCount)
	require.NoError(t, err)
	binding := execution.ChoreographyRunBinding{
		Run: f.identity.Run, Generation: retirementDispositionGeneration, PlanDigest: reconcileRecoveryPlan, GraphDigest: reconcileRecoveryGraph,
	}
	first := execution.ChoreographyRuntimeNode{
		Name: retirementDispositionNodeName, First: true,
		Capacity: retirementDispositionAuthorityCapacityCount, AuthorityID: slots.AuthorityID(),
	}
	opened := openedRetainedRelease{
		bootstrap: execution.RunBootstrap{ChoreographyRunBinding: binding, CoordinationEndpoint: f.remote},
		retained: execution.RetainedChoreographyIdentity{
			Roster: execution.ChoreographyRuntimeRoster{Nodes: []execution.ChoreographyRuntimeNode{first}},
		},
	}
	query := retirementSlotQuery{
		journal: f.journal, identity: f.identity, opened: &opened,
		stopped: retirementLedger{slotFinal: make(map[string]execution.ChoreographyEvent)},
	}
	intent := execution.NodeSlotIntent{
		Run: f.identity.Run, Task: retirementDispositionTaskName, Attempt: retirementDispositionAttemptCount,
		Weight: retirementDispositionRecoveryWeight,
		NativeRecovery: &execution.NodeSlotNativeRecoveryLocator{
			Binding: binding, BootstrapOID: f.identity.BootstrapOID, LedgerRootOID: f.identity.LedgerRootOID,
			CanonicalEndpoint: f.remote, Node: first.Name, Kind: retainedRunRecordStageName,
		},
	}
	lease, acquired, err := slots.TryReserve(ctx, intent)
	require.NoError(t, err)
	require.True(t, acquired)
	unrelated, acquired, err := slots.TryReserve(ctx, execution.NodeSlotIntent{
		Run: runJournalErrorsRun(retirementDispositionDifferentRunDigit), Task: reconcileRecoveryControlTask,
		Attempt: retirementDispositionAttemptCount, Weight: retirementDispositionRecoveryWeight,
	})
	require.NoError(t, err)
	require.True(t, acquired)

	signer, err := execution.NewSigner(t.Name())
	require.NoError(t, err)
	opened.mailbox = execution.NewGitMailbox(f.remote, f.app.git, signer, f.app.log)
	opened.signer = signer
	opened.limits = formatTransferLimits(nil)
	_, err = f.app.disposeRetirementSlots(ctx, query)
	require.ErrorContains(t, err, retirementDispositionAuthenticationError)
	held, err := slots.Held(ctx)
	require.NoError(t, err)
	require.ElementsMatch(t, []execution.NodeSlotLease{lease, unrelated}, held)
	prior, err := slots.RetirementDispositions(ctx, f.identity.Run)
	require.NoError(t, err)
	require.Empty(t, prior)

	evidence := runJournalErrorsOID(retirementDispositionBlockedDigit)
	block := execution.ChoreographyEvent{
		Kind: execution.ChoreographyBlocked, Task: intent.Task, Attempt: intent.Attempt, TaskOID: evidence,
	}
	query.stopped.slotFinal[evidence] = block
	disposition := execution.NodeSlotRetirementDisposition{Lease: lease, Evidence: evidence}
	require.NoError(t, slots.DisposeRetirementLease(ctx, disposition))
	observed, err := f.app.disposeRetirementSlots(ctx, query)
	require.NoError(t, err)
	require.Equal(t, []execution.NodeSlotRetirementDisposition{disposition}, observed.Dispositions)

	t.Run(retirementDispositionClaimCases, func(t *testing.T) {
		key := retirementPickupKey{task: intent.Task, node: first.Name, attempt: intent.Attempt}
		claim := runJournalErrorsOID(retirementDispositionClaimDigit)
		changed := query
		changed.stopped.claims = map[retirementPickupKey]execution.ChoreographyEvent{
			key: {TaskOID: claim, CapacityAuthorityID: slots.AuthorityID(), LeaseIntentID: lease.ID},
		}
		changed.stopped.final = map[retirementPickupKey]execution.ChoreographyEvent{key: block}
		_, err := f.app.disposeRetirementSlots(ctx, changed)
		require.EqualError(t, err, fmt.Sprintf(retirementSlotClaimMismatch, lease.ID, intent.Task))
	})
	t.Run(retirementDispositionDurabilityCases, func(t *testing.T) {
		root, err := sharedNodeSlotRoot()
		require.NoError(t, err)
		path := filepath.Join(root, retirementHash([]byte(first.Name)), retirementDispositionDirectoryName,
			retirementHash([]byte(f.identity.Run)), lease.ID+retirementDispositionRecordSuffix)
		original, err := os.ReadFile(path)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, os.WriteFile(path, original, firstRunJournalPrivateFileMode)) })
		require.NoError(t, os.WriteFile(path, []byte(retirementDispositionDamagedDocument), firstRunJournalPrivateFileMode))
		_, err = f.app.disposeRetirementSlots(ctx, query)
		require.ErrorContains(t, err, retirementDispositionDamagedError)
	})
	t.Run(retirementDispositionLocatorCases, func(t *testing.T) {
		changed := query
		changed.identity.BootstrapOID = runJournalErrorsOID(retirementDispositionClaimDigit)
		require.NoError(t, f.journal.write(changed.identity))
		t.Cleanup(func() { require.NoError(t, f.journal.write(f.identity)) })
		_, err := f.app.disposeRetirementSlots(ctx, changed)
		require.EqualError(t, err, fmt.Sprintf(retirementSlotLocatorMismatch, lease.ID, intent.Task))
	})

	observed, err = f.app.disposeRetirementSlots(ctx, query)
	require.NoError(t, err)
	require.Equal(t, []execution.NodeSlotRetirementDisposition{disposition}, observed.Dispositions)
	held, err = slots.Held(ctx)
	require.NoError(t, err)
	require.Equal(t, []execution.NodeSlotLease{unrelated}, held)
}
