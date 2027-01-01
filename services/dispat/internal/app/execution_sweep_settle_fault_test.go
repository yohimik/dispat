// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func TestSignedSweepUnresolvedPrefixPreventsOnlyItsOwnFold(t *testing.T) {
	missing := errors.New("unavailable verified result")
	unsettled := errors.New("task package settlement failed")
	command := errors.New("command exited 7")
	members := []model.ScriptMember{{Name: "first"}, {Name: "second"}}
	success := release.StageOutcome{Exports: []plan.Output{{Name: "VALUE", Value: "winner"}}}
	work := &scriptWork{app: &App{}, onError: OnErrorContinue, signedGroupState: &signedGroupState{}}
	observe := func(pkg, mode string, first, second signedMemberResult) (*plan.Release, error) {
		rel := &plan.Release{Pkg: &model.Package{Name: pkg}}
		completed := make(chan signedMemberResult, 2)
		completed <- first
		completed <- second
		order := execution.NewSweepGroupOrder(pkg, len(members), mode)
		err := work.observeSignedGroup(rel, mode, members, completed, order)
		require.Equal(t, work.signedGroupUnresolved[pkg] != nil, order.IsUnresolved())
		return rel, err
	}
	for _, mode := range []string{"any", "race", "all"} {
		t.Run(mode, func(t *testing.T) {
			id := "missing-" + mode
			rel, err := observe(id, mode,
				newSignedMemberResult(0, release.StageOutcome{UnresolvedOffer: true}, missing, nil),
				newSignedMemberResult(1, success, nil, nil))
			require.ErrorIs(t, err, missing)
			require.Empty(t, rel.Outputs)
			require.ErrorIs(t, work.settleSweepTask(t.Context(), id, release.OutcomeFailed), missing)

			id = "unsettled-" + mode
			rel, err = observe(id, mode,
				newSignedMemberResult(0, success, nil, unsettled),
				newSignedMemberResult(1, success, nil, nil))
			require.ErrorIs(t, err, unsettled)
			require.Empty(t, rel.Outputs)
			require.ErrorIs(t, work.settleSweepTask(t.Context(), id, release.OutcomeFailed), unsettled)
		})
	}
	// The same dispatcher handles every package. A late infrastructure
	// fault remains visible in its drain, but cannot undo a prior decision.
	work.signedGroupErr = unsettled
	for _, mode := range []string{"any", "race"} {
		id := "late-" + mode
		rel, err := observe(id, mode, newSignedMemberResult(0, success, nil, nil),
			newSignedMemberResult(1, success, nil, unsettled))
		require.NoError(t, err)
		require.Equal(t, success.Exports, rel.Outputs)
		require.NoError(t, work.signedGroupUnresolved[id])
	}
	rel, err := observe("ordinary", "any", newSignedMemberResult(0, release.StageOutcome{}, command, nil),
		newSignedMemberResult(1, success, nil, nil))
	require.NoError(t, err)
	require.Equal(t, success.Exports, rel.Outputs)
	require.NoError(t, work.signedGroupUnresolved["ordinary"])
	rel, err = observe("partial", "race", newSignedMemberResult(0, success, command, nil),
		newSignedMemberResult(1, success, nil, unsettled))
	require.ErrorIs(t, err, command)
	require.Equal(t, success.Exports, rel.Outputs)
	require.NoError(t, work.signedGroupUnresolved["partial"])
}
