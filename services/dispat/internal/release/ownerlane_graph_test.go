// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

// ownerLaneGoldenDigest and ownerLaneGoldenEdges are the compiled graph of
// ownerLaneGoldenPlan with the single-history publication group, taken on the
// integration branch before overlapping publications existed. With the
// setting off the signed graph must stay exactly this.
const ownerLaneGoldenDigest = "7fdd24a01793ed3ca54c3ca8760e9e58833d2f96b94e97ece36ac29c6a304c29"

var ownerLaneGoldenEdges = []graphDigestEdge{
	{From: "api:0:", To: "api:1:"},
	{From: "api:0:", To: "api:2:"},
	{From: "api:1:", To: "api:2:"},
	{From: "api:2:", To: "cli:2:"},
	{From: "core:1:", To: "api:1:"},
	{From: "core:1:", To: "cli:1:"},
	{From: "core:1:", To: "core:2:"},
	{From: "core:1:", To: "web:1:"},
	{From: "core:2:", To: "api:2:"},
	{From: "core:2:", To: "cli:2:"},
	{From: "core:2:", To: "web:2:"},
	{From: "core:2:", To: "api:2:"},
	{From: "cli:0:", To: "cli:1:"},
	{From: "cli:0:", To: "cli:2:"},
	{From: "cli:1:", To: "cli:2:"},
	{From: "cli:2:", To: "web:2:"},
	{From: "docs:1:", To: "docs:2:"},
	{From: "web:0:", To: "web:1:"},
	{From: "web:0:", To: "web:2:"},
	{From: "web:1:", To: "web:2:"},
	{From: "web:2:", To: "docs:2:"},
}

// ownerLaneGoldenPlan is the distributed timing shape: core, three direct
// consumers and one package with no provider, one repository.
func ownerLaneGoldenPlan() *plan.Plan {
	return mkPlan(planSpec{
		Deps:  map[string][]string{"api": {"core"}, "cli": {"core"}, "web": {"core"}},
		Names: []string{"core", "api", "cli", "web", "docs"},
	})
}

func ownerLaneSingleHistoryGroup(rel *plan.Release) string {
	if rel == nil || rel.Pkg == nil {
		return ""
	}
	return "."
}

func compileGoldenEdges(t *testing.T, e *Executor) (string, []graphDigestEdge) {
	t.Helper()
	compiled, err := e.CompileTaskGraph(ownerLaneGoldenPlan())
	require.NoError(t, err)
	var edges []graphDigestEdge
	for _, edge := range compiled.scheduler.Edges() {
		edges = append(edges, graphDigestEdge{From: taskGraphID(edge.Before), To: taskGraphID(edge.After)})
	}
	return compiled.Digest(), edges
}

func TestOwnerLaneGoldenGraphWithoutOverlap(t *testing.T) {
	digest, edges := compileGoldenEdges(t, &Executor{PublishGroup: ownerLaneSingleHistoryGroup})
	require.Equal(t, ownerLaneGoldenDigest, digest)
	require.ElementsMatch(t, ownerLaneGoldenEdges, edges)
}

func TestOwnerLaneGraphDropsOnlyThePublicationChain(t *testing.T) {
	digest, edges := compileGoldenEdges(t, &Executor{PublishGroup: ownerLaneSingleHistoryGroup,
		PublishLanes: NewOwnerLanes()})
	want := slices.Clone(ownerLaneGoldenEdges)
	for _, chained := range []graphDigestEdge{
		{From: "core:2:", To: "api:2:"}, {From: "api:2:", To: "cli:2:"},
		{From: "cli:2:", To: "web:2:"}, {From: "web:2:", To: "docs:2:"},
	} {
		index := slices.Index(want, chained)
		require.NotEqual(t, -1, index, "the golden graph chains %v", chained)
		want = slices.Delete(want, index, index+1)
	}
	require.ElementsMatch(t, want, edges)
	require.NotEqual(t, ownerLaneGoldenDigest, digest, "the signed graph says which order a run drains")

	off, err := (&Executor{PublishGroup: ownerLaneSingleHistoryGroup}).CompileTaskGraph(ownerLaneGoldenPlan())
	require.NoError(t, err)
	on, err := (&Executor{PublishGroup: ownerLaneSingleHistoryGroup, PublishLanes: NewOwnerLanes()}).
		CompileTaskGraph(ownerLaneGoldenPlan())
	require.NoError(t, err)
	stripped := func(shapes []TaskShape) []TaskShape {
		for i := range shapes {
			shapes[i].Predecessors = nil
		}
		return shapes
	}
	require.Equal(t, stripped(off.TaskShapes()), stripped(on.TaskShapes()), "the same tasks, only fewer edges")
	for range 10 {
		again, err := (&Executor{PublishGroup: ownerLaneSingleHistoryGroup, PublishLanes: NewOwnerLanes()}).
			CompileTaskGraph(ownerLaneGoldenPlan())
		require.NoError(t, err)
		require.Equal(t, on.Digest(), again.Digest(), "every node that compiles with the setting signs one graph")
	}
}
