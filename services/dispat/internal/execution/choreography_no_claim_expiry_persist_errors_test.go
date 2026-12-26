// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	choreographyNoClaimErrorsTask          = "build"
	choreographyNoClaimErrorsPackage       = "core"
	choreographyNoClaimErrorsOther         = "other"
	choreographyNoClaimErrorsLocalTask     = "local-build"
	choreographyNoClaimErrorsVirtualTask   = "virtual-build"
	choreographyNoClaimErrorsSecondAttempt = 2
	choreographyNoClaimErrorsOtherDeadline = "2000-01-01T00:00:00Z"
	choreographyNoClaimErrorsOtherDigest   = "another-policy-digest"
)

func choreographyNoClaimErrorsOutcome(t *testing.T, persist *GitChoreographyPersist,
	spec ChoreographyTaskSpec) ChoreographyNoClaimOutcome {
	t.Helper()
	digest, err := digestChoreographyAdmissionPolicy(persist.opts.JoinPolicy)
	require.NoError(t, err)
	return ChoreographyNoClaimOutcome{ChoreographyRunBinding: persist.opts.Binding,
		GraphRootOID: persist.opts.GraphRootOID, Task: spec.Task, Attempt: choreographyNoClaimFirstAttempt,
		Branch: spec.Branch, ExpectedOID: spec.ReservationOID, Package: spec.Package,
		MissingPlacement: string(spec.Placement), AdmissionDeadlineUTC: persist.admissionDeadlineUTC,
		AdmissionPolicyDigest: digest}
}

func TestChoreographyNoClaimErrorsRefuseEveryIdentityMismatch(t *testing.T) {
	fixture, persist, _, spec := newChoreographyLedgerFixture(t,
		ChoreographyTaskSpec{Task: choreographyNoClaimErrorsTask, Package: choreographyNoClaimErrorsPackage})
	head, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)
	// Two signed tasks the fixture cannot reserve: one that only the first
	// node may run, and one that is placed nowhere.
	local := spec
	local.Task, local.LocalAuthority = choreographyNoClaimErrorsLocalTask, true
	persist.tasks[local.Task] = local
	virtual := spec
	virtual.Task, virtual.Placement = choreographyNoClaimErrorsVirtualTask, Placement(choreographyNoClaimErrorsOther)
	persist.tasks[virtual.Task] = virtual
	valid := choreographyNoClaimErrorsOutcome(t, persist, spec)
	mutate := func(change func(*ChoreographyNoClaimOutcome)) ChoreographyNoClaimOutcome {
		outcome := valid
		change(&outcome)
		return outcome
	}
	tests := []struct {
		name    string
		outcome ChoreographyNoClaimOutcome
		want    string
	}{
		{name: "absent task", outcome: mutate(func(o *ChoreographyNoClaimOutcome) {
			o.Task = choreographyNoClaimErrorsOther
		}), want: choreographyNoClaimMissingTaskReason},
		{name: "placement that cannot expire", outcome: mutate(func(o *ChoreographyNoClaimOutcome) {
			o.Task = virtual.Task
		}), want: choreographyNoClaimPlacementReason},
		{name: "local authority", outcome: mutate(func(o *ChoreographyNoClaimOutcome) {
			o.Task = local.Task
		}), want: choreographyNoClaimAuthorityReason},
		{name: "run binding", outcome: mutate(func(o *ChoreographyNoClaimOutcome) {
			o.Generation = choreographyNoClaimErrorsOther
		}), want: choreographyNoClaimBindingReason},
		{name: "graph root", outcome: mutate(func(o *ChoreographyNoClaimOutcome) {
			o.GraphRootOID = choreographyNoClaimErrorsOther
		}), want: choreographyNoClaimRootReason},
		{name: "branch", outcome: mutate(func(o *ChoreographyNoClaimOutcome) {
			o.Branch = choreographyNoClaimErrorsOther
		}), want: choreographyNoClaimBranchReason},
		{name: "expected tip", outcome: mutate(func(o *ChoreographyNoClaimOutcome) {
			o.ExpectedOID = choreographyNoClaimErrorsOther
		}), want: choreographyNoClaimExpectedReason},
		{name: "attempt", outcome: mutate(func(o *ChoreographyNoClaimOutcome) {
			o.Attempt = choreographyNoClaimErrorsSecondAttempt
		}), want: choreographyNoClaimAttemptIdentityReason},
		{name: "package", outcome: mutate(func(o *ChoreographyNoClaimOutcome) {
			o.Package = choreographyNoClaimErrorsOther
		}), want: choreographyNoClaimPackageReason},
		{name: "missing placement", outcome: mutate(func(o *ChoreographyNoClaimOutcome) {
			o.MissingPlacement = choreographyNoClaimErrorsOther
		}), want: choreographyNoClaimMissingPlacementReason},
		{name: "admission deadline", outcome: mutate(func(o *ChoreographyNoClaimOutcome) {
			o.AdmissionDeadlineUTC = choreographyNoClaimErrorsOtherDeadline
		}), want: choreographyNoClaimDeadlineIdentityReason},
		{name: "admission policy", outcome: mutate(func(o *ChoreographyNoClaimOutcome) {
			o.AdmissionPolicyDigest = choreographyNoClaimErrorsOtherDigest
		}), want: choreographyNoClaimPolicyError},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			oid, err := persist.PersistNoClaim(t.Context(), test.outcome)
			require.ErrorContains(t, err, test.want)
			require.Empty(t, oid)
			require.Equal(t, spec.ReservationOID, remoteChoreographyOID(t, fixture, spec.Branch))
			require.Equal(t, head.OID, remoteChoreographyOID(t, fixture, persist.opts.Ledger.Branch))
		})
	}
}

func TestChoreographyNoClaimErrorsLostPushLeavesTheReservation(t *testing.T) {
	fixture, persist, _, spec := newChoreographyLedgerFixture(t,
		ChoreographyTaskSpec{Task: choreographyNoClaimErrorsTask, Package: choreographyNoClaimErrorsPackage})
	head, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)
	choreographyGitErrorsInstall(t, persist, choreographyGitErrorsAtomicPush, choreographyGitErrorsNoEarlyCalls)
	oid, err := persist.PersistNoClaim(t.Context(), choreographyNoClaimErrorsOutcome(t, persist, spec))
	require.ErrorIs(t, err, choreographyGitErrorsRemoteCause)
	require.Empty(t, oid)
	require.Equal(t, spec.ReservationOID, remoteChoreographyOID(t, fixture, spec.Branch))
	require.Equal(t, head.OID, remoteChoreographyOID(t, fixture, persist.opts.Ledger.Branch))
}

func TestChoreographyNoClaimErrorsPackageSettlementNeedsItsExpiry(t *testing.T) {
	fixture, persist, _, spec := newChoreographyLedgerFixture(t,
		ChoreographyTaskSpec{Task: choreographyNoClaimErrorsTask, Package: choreographyNoClaimErrorsPackage},
		ChoreographyTaskSpec{Task: choreographyNoClaimErrorsOther})
	expired, err := persist.PersistNoClaim(t.Context(), choreographyNoClaimErrorsOutcome(t, persist, spec))
	require.NoError(t, err)
	head, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)
	tests := []struct {
		name    string
		task    string
		oid     string
		outcome string
		want    string
	}{
		{name: "task without a package", task: choreographyNoClaimErrorsOther, oid: expired,
			want: choreographyNoClaimStateError},
		{name: "no expiry named", task: spec.Task, want: choreographyNoClaimStateError},
		{name: "another expiry", task: spec.Task, oid: spec.ReservationOID, outcome: choreographyNoClaimPackageFailed,
			want: choreographyNoClaimStateError},
		{name: "noncausal settlement without a failed package", task: spec.Task, oid: expired,
			want: choreographyNoClaimStateError},
		{name: "outcome other than failed", task: spec.Task, oid: expired, outcome: choreographyNoClaimErrorsOther,
			want: choreographyNoClaimStateError},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := persist.PersistNoClaimPackageSettlement(t.Context(), test.task, test.oid, test.outcome)
			require.ErrorContains(t, err, test.want)
			require.Equal(t, head.OID, remoteChoreographyOID(t, fixture, persist.opts.Ledger.Branch))
		})
	}
	require.NoError(t, persist.PersistNoClaimPackageSettlement(t.Context(), spec.Task, expired,
		choreographyNoClaimPackageFailed))
	settled := remoteChoreographyOID(t, fixture, persist.opts.Ledger.Branch)
	require.NoError(t, persist.PersistNoClaimPackageSettlement(t.Context(), spec.Task, expired,
		choreographyNoClaimPackageFailed), "an exact retry is answered from the ledger")
	err = persist.PersistNoClaimPackageSettlement(t.Context(), spec.Task, expired, "")
	require.ErrorContains(t, err, choreographyNoClaimSettlementOutcomeMismatchError)
	require.Equal(t, settled, remoteChoreographyOID(t, fixture, persist.opts.Ledger.Branch))
}
