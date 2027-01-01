// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

func TestPeerSweepMatchesOnlyLegalSettlementLayouts(t *testing.T) {
	tasks := []execution.ReservationTask{
		{Task: "core:run:00000000", Kind: execution.KindRun, Platforms: []string{"linux"}},
		{Task: "core:run", Kind: execution.KindRun},
		{Task: "api:run:00000000", Kind: execution.KindRun},
		{Task: "api:run", Kind: execution.KindRun},
	}
	digest := func(layout []execution.ReservationTask) string {
		value, err := execution.DigestSweepTasks("plan", "checks", layout)
		require.NoError(t, err)
		return value
	}
	base := digest(tasks)
	require.Equal(t, "core:run:00000000", execution.SettledSweepMemberID("core", 0, "all"))
	var previous string
	for _, mode := range []string{"any", "race"} {
		candidate := slices.Clone(tasks)
		candidate[0].Task = execution.SettledSweepMemberID("core", 0, mode)
		candidate[2].Task = execution.SettledSweepMemberID("api", 0, mode)
		signed := digest(candidate)
		require.NotEqual(t, base, signed)
		require.NotEqual(t, previous, signed)
		previous = signed
		p := &peerSweepPlan{name: "checks", tasks: tasks}
		require.NoError(t, p.checkSweepLayout("plan", base, signed))
		require.Equal(t, candidate, p.tasks)
		require.NoError(t, p.checkSweepLayout("plan", signed, base))
		require.Equal(t, tasks, p.tasks)
		require.Error(t, p.checkSweepLayout("stale", base, signed))
		candidate[2].Task = tasks[2].Task
		require.Error(t, p.checkSweepLayout("plan", base, digest(candidate)))
		candidate[2].Task = execution.SettledSweepMemberID("api", 0, mode)
		candidate[0].Platforms = []string{"darwin"}
		require.Error(t, p.checkSweepLayout("plan", base, digest(candidate)))
		candidate[0] = tasks[0]
		candidate[0].Task = execution.SettledSweepMemberID("core", 1, mode)
		require.Error(t, p.checkSweepLayout("plan", base, digest(candidate)))
		require.Equal(t, tasks, p.tasks)
	}
}
