// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"context"
	"fmt"
	"io"
	"sync"
	"testing"
	"time"
)

// Commands of 1, 1 and 2 units and records of 1, under a publish budget of
// 2: the case in which a freed budget slot could start the next command
// while a revalidation waits. A unit is ownerLaneBudgetBenchUnit.
const (
	ownerLaneBudgetBenchUnit = 20 * time.Millisecond
	// ownerLaneBudgetBenchTogether is the number of commands running at once
	// from which the commands count as overlapping.
	ownerLaneBudgetBenchTogether = 2
)

// ownerLaneBudgetBenchBudgets are the publish budgets the instance runs
// under: 1 and 3 are the controls (no overlap possible, and every command at
// once), 2 the budget below the publication count.
var ownerLaneBudgetBenchBudgets = []int{1, 2, 3}

// unequalCommandRunner runs each package's publish command for its own
// duration and counts the commands running at once.
type unequalCommandRunner struct {
	durations map[string]time.Duration
	mu        sync.Mutex
	running   int
	most      int
	// together is how long two or more commands ran at once; since marks
	// when the current such stretch began.
	together time.Duration
	since    time.Time
}

func (r *unequalCommandRunner) Run(_ context.Context, dir, command string, _ []string, _, _ io.Writer) error {
	if command != laneProbePublishCommand {
		return nil
	}
	r.mu.Lock()
	r.running++
	r.most = max(r.most, r.running)
	if r.running == ownerLaneBudgetBenchTogether {
		r.since = time.Now()
	}
	r.mu.Unlock()
	time.Sleep(r.durations[dir])
	r.mu.Lock()
	if r.running == ownerLaneBudgetBenchTogether {
		r.together += time.Since(r.since)
	}
	r.running--
	r.mu.Unlock()
	return nil
}

// BenchmarkOwnerLaneUnequalCommandsUnderABudget reports, under publish
// budgets of 1, 2 and 3, the makespan of three publications whose commands
// take 1, 1 and 2 units, with records of 1 unit, the most commands that ran
// at once, and how long two or more commands ran together, in units.
func BenchmarkOwnerLaneUnequalCommandsUnderABudget(b *testing.B) {
	for _, budget := range ownerLaneBudgetBenchBudgets {
		b.Run(fmt.Sprintf("budget-%d", budget), func(b *testing.B) {
			var makespan, together time.Duration
			most := 0
			for b.Loop() {
				probe := newLaneProbe()
				probe.recordDelay = ownerLaneBudgetBenchUnit
				runner := &unequalCommandRunner{durations: map[string]time.Duration{
					"a": ownerLaneBudgetBenchUnit, "b": ownerLaneBudgetBenchUnit, "c": 2 * ownerLaneBudgetBenchUnit}}
				p := lanePlan("a", "b", "c")
				e := laneExecutor(probe, budget, true)
				e.Runner = runner
				started := time.Now()
				results := e.Run(b.Context(), p)
				makespan += time.Since(started)
				for name, result := range results {
					if result.Status != StatusPublished {
						b.Fatalf("%s: %v", name, result.Err)
					}
				}
				most = max(most, runner.most)
				together += runner.together
			}
			b.ReportMetric(float64(makespan)/float64(b.N)/float64(ownerLaneBudgetBenchUnit), "makespanUnits/op")
			b.ReportMetric(float64(most), "maxConcurrentPublications")
			b.ReportMetric(float64(together)/float64(b.N)/float64(ownerLaneBudgetBenchUnit), "overlapUnits/op")
		})
	}
}
