// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

func TestIgnoreOrderIsPinnedOnlyForIndependentSweeps(t *testing.T) {
	a := runApp(t.TempDir())
	covered := []string{"api", "core"}
	ordered, policy, err := a.pinnedSweepDocuments("lint", RunOptions{}, covered)
	require.NoError(t, err)
	require.NotContains(t, string(ordered), "ignoreOrder")
	independent, samePolicy, err := a.pinnedSweepDocuments("lint", RunOptions{IgnoreOrder: true}, covered)
	require.NoError(t, err)
	require.Equal(t, policy, samePolicy)
	require.Equal(t, []byte(ordered), bytes.Replace(independent, []byte(`"ignoreOrder":true,`), nil, 1))
	decoded, err := decodePinnedSweepSelection(execution.PinnedRunInputs{Selection: independent})
	require.NoError(t, err)
	require.True(t, decoded.IgnoreOrder)
	_, err = decodePinnedReleaseSelection([]byte(`{"command":"release","ignoreOrder":true}`))
	require.Error(t, err)
}

func TestIgnoreOrderDropsOnlyScriptDependencies(t *testing.T) {
	covered := []string{"core", "api"}
	original := runPlan(t.TempDir(), covered, map[string][]string{"api": {"core"}})
	require.Same(t, original, scriptSweepPlan(original, false))
	sweep := scriptSweepPlan(original, true)
	require.Empty(t, sweep.Providers)
	require.Equal(t, []string{"core"}, original.Providers["api"])
	require.Equal(t, covered, sweep.Order)
	require.Same(t, original.Releases["api"], sweep.Releases["api"])
	policies := sweepChoreographyPackagePolicies(sweep, covered, OnErrorSkip)
	require.Len(t, policies, len(covered))
	for _, policy := range policies {
		require.Empty(t, policy.Direct)
	}
	outcomes, err := newSweepOutcomeEvaluator(sweep, covered, OnErrorSkip)
	require.NoError(t, err)
	require.NoError(t, outcomes.ApplyOutcome("core", "failed"))
	blocked, _, err := outcomes.ShouldSkip("api")
	require.NoError(t, err)
	require.False(t, blocked)
}

func TestIgnoreOrderPreservesMiningClosureBeforeConcurrentExports(t *testing.T) {
	pl := runPlan(t.TempDir(), []string{"lib", "core", "api"}, map[string][]string{
		"api": {"core"}, "core": {"lib"},
	})
	for _, rel := range pl.Releases {
		rel.Pkg.Repository, rel.Pkg.RepoRoot = "source", "/repo"
	}
	api, lib := pl.Releases["api"], pl.Releases["lib"]
	require.Same(t, pl, scriptMiningPlan(pl, false, true))
	require.Same(t, pl, scriptMiningPlan(pl, true, false))
	lib.Pkg.Repository = "other"
	require.Error(t, checkMiningClosure(scriptMiningPlan(pl, true, true), api))
	lib.Pkg.Repository = "source"
	snapshot := scriptMiningPlan(pl, true, true)
	lib.Outputs = []plan.Output{{Name: "STAMP", Value: "after"}}
	require.NoError(t, checkMiningClosure(snapshot, api))
	require.Error(t, checkMiningClosure(scriptMiningPlan(pl, true, true), api))
}
