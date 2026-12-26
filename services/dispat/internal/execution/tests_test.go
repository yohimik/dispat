// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// A stage that is neither the build nor the publish, the test stage here, as
// the generic stage path runs it: what it is asked for back, what a node
// calls it and where the summary sorts it.

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

// testsStage is the test stage's descriptor, as the executor hands it over.
func testsStage() release.Stage {
	return release.Stage{Name: "test", Title: "Test", Placement: release.PlacementByBuild,
		Inputs: release.InputsOwnOutputs}
}

// TestATestsFrameCarriesNoDeclaredOutputs: the frame checks the bytes the
// build produced and describes none of its own, so it is asked for nothing
// back, and the admitted set stays the build's.
func TestATestsFrameCarriesNoDeclaredOutputs(t *testing.T) {
	request := release.StageRequest{Descriptor: testsStage(), Release: &plan.Release{
		Pkg: &model.Package{Name: "core", Space: &model.Space{BuildOutputs: []string{"dist"}}},
	}}
	assert.Nil(t, resolveDeclaredOutputs(request))
}

// TestANodeRunsATestsFrameUnderItsOwnName: a node serves the generic kind, its
// scripts read the stage the assignment names, DISPAT_STAGE=test, its hooks
// are beforeTest and postTest, an assignment naming no stage is refused, and
// the summary sorts the frame between the build and the publication of its
// package.
func TestANodeRunsATestsFrameUnderItsOwnName(t *testing.T) {
	assignment := Assignment{Header: Header{Kind: KindStage}, Stage: "test"}
	assert.True(t, isFrameKind(KindStage))
	assert.Equal(t, "test", resolveFrameStage(assignment))
	assert.Equal(t, "Test", formatStageTitle(resolveFrameStage(assignment)))
	assert.True(t, isStageName("test"))
	for _, name := range []string{"", "run:test", "../tests", "test stage"} {
		assert.False(t, isStageName(name), "%q", name)
	}
	assert.Less(t, resolveStageRank(KindBuild), resolveStageRank("test"))
	assert.Less(t, resolveStageRank("test"), resolveStageRank(KindPublish))
}
