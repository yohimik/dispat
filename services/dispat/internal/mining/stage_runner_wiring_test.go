//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package mining

import (
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

func TestGroupedMinedPickupRequiresBoundStageRunner(t *testing.T) {
	miner, box, work := pickupFixture(t)
	work.Task, work.Command, work.Directory = "fixture:build", "", "missing"
	work.Listings = []string{"DISPAT_STAGE=build"}
	work.CommandSpans = fixtureStageGroup(model.SettleAll, []string{"first"}, []string{"second"})
	ref := work.offerRef()
	oid, err := box.publish(t.Context(), box.source, ref, work.offerBody())
	require.NoError(t, err)
	p := pickup{repo: miner.cfg.Repositories.Include[0], ref: ref, id: oid}

	require.ErrorIs(t, miner.pick(t.Context(), p), errGroupedStageRunnerUnavailable)
	miner.groupedRunner = release.RunMinedStage
	require.ErrorContains(t, miner.pick(t.Context(), p), invalidMinerDirectory)
	refs, err := box.list(t.Context(), box.source, "*/pending/*", "*/outcome/*")
	require.NoError(t, err)
	require.Empty(t, refs)
}

func TestGroupedMinedDirectRunRefusesAnUnboundStageRunner(t *testing.T) {
	work := fixtureGroupedMineWork(model.SettleAll)
	root := filepath.Join(t.TempDir(), "missing")
	p, err := prepareRun(t.Context(), root, work, script.MinerLimits{}, zerolog.Nop())
	require.ErrorIs(t, err, errGroupedStageRunnerUnavailable, "check before preparing checkout or runtime")
	require.Empty(t, p.stage)

	runner := &groupedV2IndexRunner{}
	p = testPreparedGroupedMine(t, root, work, runner)
	p.groupedRunner = nil
	result, err := p.run(t.Context(), "unconfigured-stage", func() error { return nil })
	require.ErrorIs(t, err, errGroupedStageRunnerUnavailable)
	require.Empty(t, runner.commands)
	require.Empty(t, result.Artifacts)
}
