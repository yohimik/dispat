// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func distributionPolicyTestSpecs() []ChoreographyTaskSpec {
	return []ChoreographyTaskSpec{
		{Task: "a:run", Package: "a", Kind: KindRun, NeedsPreparedInput: true, Weight: 1},
		{Task: "b:run", Package: "b", Kind: KindRun, Virtual: true, Predecessors: []string{"a:run"}},
		{Task: "c:run", Package: "c", Kind: KindRun, NeedsPreparedInput: true, Weight: 1,
			Predecessors: []string{"b:run"}},
	}
}

// TestDistributionPolicyIsDerivedFromSignedBootstrap: the policy is what the
// signed bootstrap says, not what the binary would sign today. A protocol 3
// interpretation run (an older binary's run) keeps prepared inputs, protocol
// 4 is refused outside interpretation, and a new run signs 4 only for
// interpretation.
func TestDistributionPolicyIsDerivedFromSignedBootstrap(t *testing.T) {
	specs := distributionPolicyTestSpecs()
	older, err := NewDistributionPolicy(RunBootstrap{Protocol: ChoreographyProtocolVersion,
		Mode: string(DistributionInterpretation)})
	require.NoError(t, err)
	require.True(t, older.IsInterpreted())
	require.False(t, older.IsInputIdentityPinned(specs))

	pinned, err := NewDistributionPolicy(RunBootstrap{Protocol: ChoreographyInterpretationProtocolVersion,
		Mode: string(DistributionInterpretation)})
	require.NoError(t, err)
	require.True(t, pinned.IsInputIdentityPinned(specs))

	for _, mode := range []DistributionMode{DistributionCompilation, DistributionHybrid} {
		_, err := NewDistributionPolicy(RunBootstrap{Protocol: ChoreographyInterpretationProtocolVersion, Mode: string(mode)})
		require.ErrorContains(t, err, "is not signed for distribution mode "+string(mode))
		current, err := NewDistributionPolicy(RunBootstrap{Protocol: ChoreographyProtocolVersion, Mode: string(mode)})
		require.NoError(t, err)
		require.False(t, current.IsInterpreted())
		require.False(t, current.IsInputIdentityPinned(specs))
		require.False(t, current.IsClaimAdmissionDependencyScoped())
		scoped, err := NewDistributionPolicy(RunBootstrap{Protocol: ChoreographyDependencyScopedProtocolVersion, Mode: string(mode)})
		require.NoError(t, err)
		require.True(t, scoped.IsClaimAdmissionDependencyScoped())
		require.False(t, scoped.IsInputIdentityPinned(specs))
		require.Equal(t, ChoreographyDependencyScopedProtocolVersion, NewRunDistributionPolicy(mode).Protocol())
	}
	require.False(t, pinned.IsClaimAdmissionDependencyScoped())
	scopedInterpretation := NewRunDistributionPolicy(DistributionInterpretation)
	require.Equal(t, ChoreographyDependencyScopedProtocolVersion, scopedInterpretation.Protocol())
	require.True(t, scopedInterpretation.IsInputIdentityPinned(specs))
	require.True(t, scopedInterpretation.IsClaimAdmissionDependencyScoped())
	_, err = NewDistributionPolicy(RunBootstrap{Protocol: ChoreographyDependencyScopedProtocolVersion + 1,
		Mode: string(DistributionInterpretation)})
	require.Error(t, err)
	_, err = NewDistributionPolicy(RunBootstrap{Protocol: ChoreographyProtocolVersion, Mode: "speculation"})
	var rejection *Rejection
	require.ErrorAs(t, err, &rejection)
	require.Equal(t, ReasonDistributionMode, rejection.Reason)
}

// TestPinnedPolicyMarksOnlyExecutableTasks: in a pinned graph every
// executable task takes the pinned identity and needs no preparation event;
// a virtual gate is left alone.
func TestPinnedPolicyMarksOnlyExecutableTasks(t *testing.T) {
	specs := distributionPolicyTestSpecs()
	NewRunDistributionPolicy(DistributionInterpretation).BindInputIdentity(specs)
	require.True(t, specs[0].IsInputIdentityPinned())
	require.False(t, specs[0].NeedsPreparedInput)
	require.False(t, specs[1].IsInputIdentityPinned())
	require.True(t, specs[2].IsInputIdentityPinned())
	require.False(t, specs[2].NeedsPreparedInput)
}

// TestNativeWriterGraphKeepsPreparedInputs: a first-only or local-authority
// task writes the first node's checkout during the run, so a graph that has
// one keeps the signed preparation event for every task.
func TestNativeWriterGraphKeepsPreparedInputs(t *testing.T) {
	specs := append(distributionPolicyTestSpecs(), ChoreographyTaskSpec{Task: "a:version", Package: "a",
		Kind: "version", ExecutorOwned: true, Weight: 1})
	policy := NewRunDistributionPolicy(DistributionInterpretation)
	require.False(t, policy.IsInputIdentityPinned(specs))
	writer, found := FindChoreographyNativeWriter(specs)
	require.True(t, found)
	require.Equal(t, "a:version", writer)
	before := append([]ChoreographyTaskSpec(nil), specs...)
	policy.BindInputIdentity(specs)
	require.Equal(t, before, specs)
}

// TestCompilationAndHybridPoliciesLeaveSpecsUnchanged: the bound specs of
// compilation and hybrid are identical to the unbound ones.
func TestCompilationAndHybridPoliciesLeaveSpecsUnchanged(t *testing.T) {
	for _, mode := range []DistributionMode{DistributionCompilation, DistributionHybrid} {
		specs := distributionPolicyTestSpecs()
		NewRunDistributionPolicy(mode).BindInputIdentity(specs)
		require.Equal(t, distributionPolicyTestSpecs(), specs)
	}
}
