// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

func TestSweepOutputCoverageRefusesMissingOrDuplicatePackagesBeforePreparing(t *testing.T) {
	original := []plan.Output{{Name: "VERSION", Value: "planned", Source: "plan"}}
	pl := &plan.Plan{Releases: map[string]*plan.Release{"core": {Outputs: original}}}
	for _, test := range []struct {
		name    string
		plan    *plan.Plan
		covered []string
		want    string
	}{
		{name: "lost pinned plan", want: choreographyMissingSweepOutputPlanErrorText},
		{name: "coverage names an unknown package", plan: pl, covered: []string{"core", "outside"}, want: choreographyInvalidSweepOutputPackageErrorText},
		{name: "coverage repeats a package", plan: pl, covered: []string{"core", "core"}, want: choreographyInvalidSweepOutputPackageErrorText},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := newSweepOutputAccumulator(test.plan, test.covered)
			require.EqualError(t, err, test.want)
			require.Nil(t, got)
			require.Equal(t, original, pl.Releases["core"].Outputs)
		})
	}
	got, err := newSweepOutputAccumulator(pl, []string{"core"})
	require.NoError(t, err)
	outputs, err := got.Prepare("outside")
	require.EqualError(t, err, choreographyUncoveredSweepOutputPreparationErrorText)
	require.Nil(t, outputs)
	outputs, err = got.Prepare("core")
	require.NoError(t, err)
	require.Equal(t, original, outputs)
	outputs[0].Value = "different consumer value"
	require.Equal(t, "planned", pl.Releases["core"].Outputs[0].Value)
}
