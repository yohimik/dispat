// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCompiledPackageOutcomePolicyPreservesBlockerPriorityAndOwnCause(t *testing.T) {
	policies := []ChoreographyPackagePolicy{
		{Package: "core"}, {Package: "api"}, {Package: "app",
			Providers: []string{"core", "api"}, Reached: []string{"core"},
			Direct: []string{"core", "api"}, Blocking: map[string]bool{"api": true}},
		{Package: "independent", Providers: []string{"core"},
			Direct: []string{"core"}, OwnCause: true},
	}
	e, err := NewChoreographyPackageOutcomeEvaluator(policies)
	require.NoError(t, err)
	require.NoError(t, e.ApplyOutcome("core", "failed"))
	skip, by, err := e.ShouldSkip("app")
	require.NoError(t, err)
	require.True(t, skip)
	require.Equal(t, "core", by)
	skip, _, err = e.ShouldSkip("independent")
	require.NoError(t, err)
	require.False(t, skip)
	require.NoError(t, e.ApplyOutcome("api", "record-blocked"))
	skip, by, err = e.ShouldSkip("app")
	require.NoError(t, err)
	require.True(t, skip)
	require.Equal(t, "api", by)
	require.Error(t, e.ApplyOutcome("api", "published"))
}

// TestCompiledPackageOutcomePolicyFollowsAContributionPastAnOptionalProvider:
// vector 79 on a peer. `docs` is owed `core`'s contribution through `ui`,
// which it consumes over an edge outside publish.blockingKinds. With `ui`
// failed and `core` published, the signed propagation lists carry the
// contribution to `docs`, which is not skipped; the same policies over a
// blocking edge, or signed without the lists, skip it with `ui` named.
func TestCompiledPackageOutcomePolicyFollowsAContributionPastAnOptionalProvider(t *testing.T) {
	for name, row := range map[string]struct {
		docsDirect  []string
		propagation bool
		skip        bool
	}{
		"optional edge":           {propagation: true},
		"blocking edge":           {docsDirect: []string{"ui"}, propagation: true, skip: true},
		"signed without the list": {skip: true},
	} {
		t.Run(name, func(t *testing.T) {
			policies := []ChoreographyPackagePolicy{
				{Package: "core", OwnCause: true},
				{Package: "ui", Providers: []string{"core"}, Direct: []string{"core"},
					DueTo: []string{"core"}, Updates: []string{"core"}},
				{Package: "docs", Providers: []string{"ui"}, Direct: row.docsDirect,
					DueTo: []string{"core"}, Updates: []string{"ui"}},
			}
			if row.propagation {
				policies[1].Propagation, policies[2].Propagation = []string{"core"}, []string{"ui"}
			}
			e, err := NewChoreographyPackageOutcomeEvaluator(policies)
			require.NoError(t, err)
			require.NoError(t, e.ApplyOutcome("core", "published"))
			require.NoError(t, e.ApplyOutcome("ui", "failed"))
			skip, by, err := e.ShouldSkip("docs")
			require.NoError(t, err)
			require.Equal(t, row.skip, skip)
			if row.skip {
				require.Equal(t, "ui", by)
			}
		})
	}
}
