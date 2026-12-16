// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"
)

// Commands of 1, 1 and 2 units and records of 1, under a publish budget of
// 2: the case in which a freed budget slot could start the next command
// while a revalidation waits. A unit is ownerLaneBudgetBenchUnit.
const (
	ownerLaneBudgetBenchUnit   = 20 * time.Millisecond
	ownerLaneBudgetBenchBudget = 2
)

// unequalCommandRunner runs each package's publish command for its own
// duration and counts the commands running at once.
type unequalCommandRunner struct {
	durations map[string]time.Duration
	mu        sync.Mutex
	running   int
	most      int
}

func (r *unequalCommandRunner) Run(_ context.Context, dir, command string, _ []string, _, _ io.Writer) error {
	if command != laneProbePublishCommand {
		return nil
	}
	r.mu.Lock()
	r.running++
	r.most = max(r.most, r.running)
	r.mu.Unlock()
	time.Sleep(r.durations[dir])
	r.mu.Lock()
	r.running--
	r.mu.Unlock()
	return nil
}

// BenchmarkOwnerLaneUnequalCommandsUnderABudget reports the makespan of three
// publications whose commands take 1, 1 and 2 units, with records of 1 unit
// and a publish budget of 2, and the most commands that ran at once.
func BenchmarkOwnerLaneUnequalCommandsUnderABudget(b *testing.B) {
	var makespan time.Duration
	most := 0
	for b.Loop() {
		probe := newLaneProbe()
		probe.recordDelay = ownerLaneBudgetBenchUnit
		runner := &unequalCommandRunner{durations: map[string]time.Duration{
			"a": ownerLaneBudgetBenchUnit, "b": ownerLaneBudgetBenchUnit, "c": 2 * ownerLaneBudgetBenchUnit}}
		p := lanePlan("a", "b", "c")
		e := laneExecutor(probe, ownerLaneBudgetBenchBudget, true)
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
	}
	b.ReportMetric(float64(makespan)/float64(b.N)/float64(ownerLaneBudgetBenchUnit), "makespanUnits/op")
	b.ReportMetric(float64(most), "maxConcurrentPublications")
}
