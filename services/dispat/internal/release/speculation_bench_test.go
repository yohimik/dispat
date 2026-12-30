// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/yohimik/dispat/services/dispat/internal/graph"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

// The timing fixtures' median build and publication of one package, in
// milliseconds (tests/experiments, measured on one VM; see the D6 notes in
// DESIGN-HISTORY 2026-12-16). Every other task is charged nothing.
const (
	timingBuildMillis   = 590
	timingPublishMillis = 210
	timingWideChain     = 4
	timingWideLeaves    = 36
)

// mkTimingSixPlan is the timing experiment's six shape as its release plans
// it: core and its three direct consumers, each consumer in the plan only
// through core's propagation and reconciling manifests at its version stage.
func mkTimingSixPlan() (*plan.Plan, map[string]bool) {
	return mkSpeculationShape(map[string][]string{"cli": {"core"}, "ui": {"core"}, "api": {"core"}})
}

// mkTimingWidePlan is the wide shape: core, a chain of four after it and 36
// leaves on core, all in the plan through core's propagation.
func mkTimingWidePlan() (*plan.Plan, map[string]bool) {
	deps := map[string][]string{}
	previous := "core"
	for i := 1; i <= timingWideChain; i++ {
		name := fmt.Sprintf("chain%d", i)
		deps[name] = []string{previous}
		previous = name
	}
	for i := 1; i <= timingWideLeaves; i++ {
		deps[fmt.Sprintf("leaf%02d", i)] = []string{"core"}
	}
	return mkSpeculationShape(deps)
}

func mkSpeculationShape(deps map[string][]string) (*plan.Plan, map[string]bool) {
	names := []string{"core"}
	for name := range deps {
		names = append(names, name)
	}
	p := mkPlan(planSpec{Deps: deps, Names: names})
	space := *p.Releases["core"].Pkg.Space
	space.VersionScript = []string{"version"}
	changed := map[string]bool{}
	for _, name := range names {
		p.Releases[name].Pkg.Space = &space
		changed[name] = true
	}
	return p, changed
}

// addRecordWaits restores the rule before speculative frames: every version
// frame waits for the record of every changed provider it picks up.
func addRecordWaits(sched *graph.Scheduler[task], p *plan.Plan, changed map[string]bool,
	plans map[string]*stagePlan) int {
	added := 0
	for name := range changed {
		for _, update := range p.Releases[name].Updates {
			if changed[update.Name] && update.Name != name {
				sched.AddEdge(plans[update.Name].recording, task{name, taskVersion, ""})
				added++
			}
		}
	}
	return added
}

// countRecordWaits is how many edges run from a provider's record to a
// consumer's version frame.
func countRecordWaits(sched *graph.Scheduler[task], plans map[string]*stagePlan) int {
	count := 0
	for _, edge := range sched.Edges() {
		if edge.After.kind == taskVersion && edge.Before == plans[edge.Before.pkg].recording {
			count++
		}
	}
	return count
}

// criticalPathMillis is the longest path of the task graph with builds and
// publications charged the timing durations: the makespan with unlimited
// slots, which is the span term of the theorem in CCME MATH.md §8.
func criticalPathMillis(sched *graph.Scheduler[task]) int {
	nodes := append(sched.Nodes(), sched.PassThroughNodes()...)
	successors := map[task][]task{}
	indegree := map[task]int{}
	for _, edge := range sched.Edges() {
		successors[edge.Before] = append(successors[edge.Before], edge.After)
		indegree[edge.After]++
	}
	finish := map[task]int{}
	start := map[task]int{}
	var ready []task
	for _, t := range nodes {
		if indegree[t] == 0 {
			ready = append(ready, t)
		}
	}
	longest := 0
	for len(ready) > 0 {
		t := ready[0]
		ready = ready[1:]
		finish[t] = start[t] + taskMillis(t)
		longest = max(longest, finish[t])
		for _, next := range successors[t] {
			start[next] = max(start[next], finish[t])
			indegree[next]--
			if indegree[next] == 0 {
				ready = append(ready, next)
			}
		}
	}
	return longest
}

func taskMillis(t task) int {
	switch t.kind {
	case taskBuild:
		return timingBuildMillis
	case taskPublish:
		return timingPublishMillis
	default:
		return 0
	}
}

type speculationShape struct {
	name    string
	release func() (*plan.Plan, map[string]bool)
}

var speculationShapes = []speculationShape{
	{"six", mkTimingSixPlan},
	{"wide", mkTimingWidePlan},
}

// BenchmarkSpeculativeVersionFrames states the timing shapes' task graphs and
// reports the critical path and the record waits of version frames, under
// the rule before speculative frames ("waiting") and under the current one.
// The counters are the claim; ns/op is what compiling the graph costs.
func BenchmarkSpeculativeVersionFrames(b *testing.B) {
	for _, shape := range speculationShapes {
		b.Run(shape.name, func(b *testing.B) {
			p, changed := shape.release()
			e := &Executor{}
			var path, waitingPath, waits, waitingWaits int
			b.ReportAllocs()
			for b.Loop() {
				plans := newStagePlans(p, changed)
				sched, _ := e.buildTaskGraph(p, changed, plans)
				waits = countRecordWaits(sched, plans)
				path = criticalPathMillis(sched)
				addRecordWaits(sched, p, changed, plans)
				waitingWaits = countRecordWaits(sched, plans)
				waitingPath = criticalPathMillis(sched)
			}
			b.ReportMetric(float64(path), "criticalPathMillis/op")
			b.ReportMetric(float64(waitingPath), "waitingCriticalPathMillis/op")
			b.ReportMetric(float64(waits), "versionRecordWaits/op")
			b.ReportMetric(float64(waitingWaits), "waitingVersionRecordWaits/op")
		})
	}
}

// TestSpeculativeVersionFramesShortenTheTimingCriticalPaths pins the
// benchmark's counters to the closed forms of CCME FINDINGS.md for these shapes:
// six b + p + b + p against b + max(b, p) + p, wide's chain of five 5 (b + p)
// against 5 b + p.
func TestSpeculativeVersionFramesShortenTheTimingCriticalPaths(t *testing.T) {
	for _, row := range []struct {
		shape                speculationShape
		waiting, speculative int
		pickups              int
	}{
		{speculationShapes[0], 1600, 1390, 3},
		{speculationShapes[1], 4000, 3160, 40},
	} {
		t.Run(row.shape.name, func(t *testing.T) {
			p, changed := row.shape.release()
			plans := newStagePlans(p, changed)
			sched, _ := (&Executor{}).buildTaskGraph(p, changed, plans)
			assert.Zero(t, countRecordWaits(sched, plans), "every consumer is in the plan only through its provider")
			assert.Equal(t, row.speculative, criticalPathMillis(sched))
			assert.Equal(t, row.pickups, addRecordWaits(sched, p, changed, plans))
			assert.Equal(t, row.waiting, criticalPathMillis(sched))
		})
	}
}
