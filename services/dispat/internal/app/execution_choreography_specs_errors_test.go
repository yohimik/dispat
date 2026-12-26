package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	choreographySpecsErrorsFirst         = "first"
	choreographySpecsErrorsPeer          = "peer"
	choreographySpecsErrorsPlatform      = "linux/amd64"
	choreographySpecsErrorsCapacity      = 2
	choreographySpecsErrorsUnknownBudget = release.StageBudget(99)
)

// choreographySpecsErrorsFixture compiles the release of one package core
// with build, publish and an observing announce stage. weights is the
// package's [build, publish] concurrency override, or empty for the default.
func choreographySpecsErrorsFixture(t *testing.T, weights string) (*App, *plan.Plan, *release.CompiledTaskGraph) {
	t.Helper()
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "packages", "core"), 0o755))
	packages := ""
	if weights != "" {
		packages = fmt.Sprintf(`,"packages":{"core":{"concurrency":%s}}`, weights)
	}
	require.NoError(t, os.WriteFile(filepath.Join(root, "dispat.json"), []byte(`{
  "scripts":{"build":"true","publish":"true","announce":"true"},
  "spaces":{"libs":{"path":["packages"],"runOnly":["choreographer","orchestrator"],
    "flow":{"build":["build"],"publish":["publish"],"announce":["announce"]}}}`+packages+`
}`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "packages", "core", "package.json"),
		[]byte(`{"name":"core","version":"0.0.0"}`), 0o644))
	fixtureGit(t, root, "init", "-q")
	fixtureGit(t, root, "config", "user.name", "Test")
	fixtureGit(t, root, "config", "user.email", "test@example.com")
	fixtureGit(t, root, "add", "-A")
	fixtureGit(t, root, "commit", "-qm", "fix(core): first")
	loaded, err := config.Load(filepath.Join(root, "dispat.json"), nil)
	require.NoError(t, err)
	a := newTestApp(root, loaded, zerolog.Nop())
	selected, err := a.selectedPlan(t.Context(), ReleaseOptions{})
	require.NoError(t, err)
	compiled, err := (&release.Executor{PublishGroup: publishByRepository}).CompileTaskGraph(selected)
	require.NoError(t, err)
	return a, selected, compiled
}

func choreographySpecsErrorsRoster(firstCapacity int) []execution.ChoreographyRuntimeNode {
	return []execution.ChoreographyRuntimeNode{
		{Name: choreographySpecsErrorsFirst, Platform: choreographySpecsErrorsPlatform, Capacity: firstCapacity, First: true},
		{Name: choreographySpecsErrorsPeer, Platform: choreographySpecsErrorsPlatform, Capacity: choreographySpecsErrorsCapacity},
	}
}

// choreographySpecsErrorsWithoutSpace is pl with core's release kept but its
// space policy removed, leaving pl itself untouched.
func choreographySpecsErrorsWithoutSpace(pl *plan.Plan) *plan.Plan {
	changed := *pl
	changed.Releases = make(map[string]*plan.Release, len(pl.Releases))
	for name, rel := range pl.Releases {
		copied := *rel
		pkg := *rel.Pkg
		pkg.Space = nil
		copied.Pkg = &pkg
		changed.Releases[name] = &copied
	}
	return &changed
}

func TestChoreographySpecsErrorsRefuseAnIncompleteGraphOrRoster(t *testing.T) {
	_, selected, compiled := choreographySpecsErrorsFixture(t, "")
	specs, err := releaseChoreographySpecs(selected, compiled, choreographySpecsErrorsRoster(choreographySpecsErrorsCapacity))
	require.NoError(t, err)
	require.NotEmpty(t, specs)

	twoFirst := choreographySpecsErrorsRoster(choreographySpecsErrorsCapacity)
	twoFirst[1].First = true
	noFirst := choreographySpecsErrorsRoster(choreographySpecsErrorsCapacity)
	noFirst[0].First = false
	empty := &plan.Plan{Releases: map[string]*plan.Release{}}
	tests := []struct {
		name   string
		pl     *plan.Plan
		graph  *release.CompiledTaskGraph
		roster []execution.ChoreographyRuntimeNode
		want   string
	}{
		{"no plan", nil, compiled, choreographySpecsErrorsRoster(1), choreographyIncompleteGraphRosterErrorText},
		{"no graph", selected, nil, choreographySpecsErrorsRoster(1), choreographyIncompleteGraphRosterErrorText},
		{"no roster", selected, compiled, nil, choreographyIncompleteGraphRosterErrorText},
		{"two first nodes", selected, compiled, twoFirst, choreographyMultipleFirstNodesErrorText},
		{"no first node", selected, compiled, noFirst, choreographyMissingFirstCapacityErrorText},
		{"first node without capacity", selected, compiled, choreographySpecsErrorsRoster(0), choreographyMissingFirstCapacityErrorText},
		{"release absent from the plan", empty, compiled, choreographySpecsErrorsRoster(1), "has no release policy"},
		{"release without its space policy", choreographySpecsErrorsWithoutSpace(selected), compiled,
			choreographySpecsErrorsRoster(1), "has no release policy"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			specs, err := releaseChoreographySpecs(test.pl, test.graph, test.roster)
			require.ErrorContains(t, err, test.want)
			require.Nil(t, specs)
		})
	}
}

func TestChoreographySpecsErrorsRefusePublicationHeavierThanTheFirstNode(t *testing.T) {
	_, selected, compiled := choreographySpecsErrorsFixture(t, "[1,3]")
	specs, err := releaseChoreographySpecs(selected, compiled, choreographySpecsErrorsRoster(choreographySpecsErrorsCapacity))
	require.ErrorContains(t, err, "local authority task")
	require.ErrorContains(t, err, "exceeds first-node capacity")
	require.Nil(t, specs)
}

func TestChoreographySpecsErrorsBudgetsRefuseAnUnknownOrEmptyBudget(t *testing.T) {
	_, err := choreographyBudgetName(choreographySpecsErrorsUnknownBudget)
	require.ErrorContains(t, err, "unknown compiled stage budget 99")
	_, err = releaseChoreographyBudgets(nil, 1, 1)
	require.ErrorContains(t, err, choreographyMissingBudgetGraphErrorText)

	a, selected, compiled := choreographySpecsErrorsFixture(t, "")
	budgets, err := releaseChoreographyBudgets(compiled, 0, 1)
	require.ErrorContains(t, err, "build run budget has no capacity")
	require.Nil(t, budgets)

	var absent *peerReleasePlan
	_, err = absent.interpretedReleaseSpecs(execution.ChoreographyRuntimeRoster{})
	require.ErrorContains(t, err, choreographyIncompletePeerReleasePlanErrorText)
	_, err = (&peerReleasePlan{app: a, plan: selected}).interpretedReleaseSpecs(execution.ChoreographyRuntimeRoster{})
	require.ErrorContains(t, err, choreographyIncompletePeerReleasePlanErrorText, "a plan without its compiled graph")

	a.cfg.BuildConcurrency = 0
	peer := &peerReleasePlan{app: a, plan: selected, compiled: compiled}
	_, err = peer.interpretedReleaseSpecs(execution.ChoreographyRuntimeRoster{})
	require.ErrorContains(t, err, "build run budget has no capacity")
	a.cfg.BuildConcurrency, a.cfg.PublishConcurrency = 1, 1
	expected, err := releaseChoreographyBudgets(compiled, 1, 1)
	require.NoError(t, err)
	retained := execution.ChoreographyRuntimeRoster{Nodes: choreographySpecsErrorsRoster(choreographySpecsErrorsCapacity),
		Budgets: append([]execution.ChoreographyRuntimeBudget(nil), expected...)}
	retained.Budgets[0].Capacity++
	_, err = peer.interpretedReleaseSpecs(retained)
	require.ErrorContains(t, err, choreographyRetainedReleaseBudgetMismatchErrorText)
	retained.Budgets = expected
	specs, err := peer.interpretedReleaseSpecs(retained)
	require.NoError(t, err)
	require.NotEmpty(t, specs)
}
