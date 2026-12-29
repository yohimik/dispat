// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

func TestSignedPreEffectCancellationBalancesPhysicalLease(t *testing.T) {
	for _, placement := range []struct {
		name string
		kind taskKind
	}{
		{name: "first-only", kind: taskBuild},
		{name: "local-authority", kind: taskPublish},
	} {
		t.Run(placement.name, func(t *testing.T) {
			for _, reserve := range []struct {
				name  string
				local bool
			}{
				{name: "without local lease"},
				{name: "with local lease", local: true},
			} {
				t.Run(reserve.name, func(t *testing.T) {
					p := mkPlan(planSpec{Names: []string{"a"}})
					r := newRunFor(p, map[string]bool{"a": true}, &fakeRunner{})
					r.activePhysical = map[string]int{"a": 1} // A sibling owns this count.
					cancellations, reservations, finishes, terminals := 0, 0, 0, 0
					r.BeginFirstOnlyTask = func(context.Context, string) (func(context.Context, bool, PackageOutcome) error, error) {
						cancellations++
						return nil, ErrSignedPreEffectCancellation
					}
					r.BlockFirstOnlyTask = authorityBoundaryBlock
					r.BeginLocalAuthorityTask = func(context.Context, string) error {
						cancellations++
						return ErrSignedPreEffectCancellation
					}
					r.BlockLocalAuthorityTask = authorityBoundaryBlock
					r.LocalAuthoritySettled = func(context.Context, string, *plan.Release, bool, PackageOutcome) error {
						t.Error("cancelled native task must use its signed terminal")
						return nil
					}
					r.TaskOutcomeSettled = func(_ context.Context, id string, outcome PackageOutcome) error {
						terminals++
						require.Equal(t, taskGraphID(task{"a", placement.kind, ""}), id)
						require.Equal(t, OutcomeCancelled, outcome)
						return nil
					}
					if reserve.local {
						r.LocalTaskLifecycle = func(context.Context, string) (func(context.Context, string) error, error) {
							reservations++
							return func(context.Context, string) error {
								finishes++
								return nil
							}, nil
						}
					}

					r.execute(t.Context(), task{"a", placement.kind, ""})

					require.Equal(t, 1, cancellations)
					require.Equal(t, 1, terminals)
					require.Equal(t, StatusCancelled, r.results["a"].Status)
					require.ErrorIs(t, r.results["a"].Err, ErrSignedPreEffectCancellation)
					require.NoError(t, r.outcomeErr)
					require.Equal(t, 1, r.activePhysical["a"], "preserve the sibling's reservation")
					require.Zero(t, finishes, "the signed cancellation already settled physical capacity")
					if reserve.local {
						require.Equal(t, 1, reservations)
					} else {
						require.Zero(t, reservations)
					}
				})
			}
		})
	}
}
