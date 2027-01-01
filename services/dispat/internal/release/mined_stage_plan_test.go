// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package release

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/script"
)

func TestMinedStageChecksKnownUnsettledHookBeforeDispatch(t *testing.T) {
	for _, tc := range []struct {
		name      string
		unsettled bool
	}{
		{name: "confirmed before hook"},
		{name: "unsettled state at the command boundary", unsettled: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := mkPlan(planSpec{Names: []string{"core"}})
			group := NewGroupExecution(1)
			runner := &fakeRunner{recorded: func(_, command string) {
				if tc.unsettled && command == "before" {
					group.unsettled.Store(true)
				}
			}}
			r := newRunFor(p, map[string]bool{"core": true}, runner)
			runs := 0
			r.PrepareMinedStage = func(request MinedStageRequest) *MinedStagePlan {
				require.Equal(t, []string{"before"}, request.Frame.Before)
				return &MinedStagePlan{Run: func(context.Context) error {
					runs++
					return nil
				}}
			}
			build := task{"core", taskBuild, ""}
			task := &taskCtx{run: r, rel: p.Releases["core"], t: build,
				stage: r.plans["core"].stage(build), groupExecution: group, log: r.runLog}
			_, err := task.stageFrame(t.Context(), stage{before: []string{"before"}, commands: []string{"build"}, after: []string{"after"}})
			if tc.unsettled {
				require.ErrorIs(t, err, script.ErrProcessGroupUnsettled)
				require.Zero(t, runs)
				require.Equal(t, []string{"before core"}, runner.events)
				return
			}
			require.NoError(t, err)
			require.Equal(t, 1, runs)
			require.Equal(t, []string{"before core", "after core"}, runner.events)
		})
	}
}
