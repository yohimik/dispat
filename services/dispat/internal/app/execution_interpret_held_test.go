package app

import (
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

// The first node's picker reuses the plan it already holds, but the held plan
// still passes the same signed-graph comparison as a peer's recomputed plan:
// a held plan whose graph differs from the bootstrap is refused and closed.
func TestHeldInterpretedPlanIsComparedWithTheSignedGraph(t *testing.T) {
	a := newTestApp(t.TempDir(), &config.File{}, zerolog.Nop())
	closed := 0
	held := func(execution.InterpretedRunOptions) (*interpretedPlan, error) {
		return &interpretedPlan{App: a, SemanticGraphDigest: "held-semantic-digest",
			Tasks: []execution.ChoreographyTaskSpec{{Task: "core:build", Kind: execution.KindBuild, Weight: 1}},
			Close: func() error { closed++; return nil }}, nil
	}
	options := execution.InterpretedRunOptions{}
	options.Bootstrap.Mode = interpretedModeName
	options.Bootstrap.AlgorithmVersion = execution.ChoreographyGraphAlgorithmVersion
	options.Bootstrap.ChoreographyRunBinding = execution.ChoreographyRunBinding{Run: "run-1",
		Generation: "generation", PlanDigest: "plan", GraphDigest: "signed-graph-digest"}
	run, err := a.heldInterpretedRunPlanner("first", nil, held)(t.Context(), options)
	require.Nil(t, run)
	require.ErrorContains(t, err, interpretedGraphMismatchError)
	require.Equal(t, 1, closed, "a refused held plan is closed like a recomputed one")
}
