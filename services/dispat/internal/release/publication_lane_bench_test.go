// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"testing"
	"time"
)

// The design's owner of three publications: a 20 ms command and a 5 ms record
// each, a publish budget that admits all three.
const (
	ownerLaneBenchPackages       = 3
	ownerLaneBenchCommandDelay   = 20 * time.Millisecond
	ownerLaneBenchRecordDelay    = 5 * time.Millisecond
	ownerLaneBenchMillisecondsIn = float64(time.Millisecond)
)

// BenchmarkOwnerLaneOverlap runs one owner's three independent publications
// with the publication chain (the setting off) and with the lane (on). It
// reports the most publication commands running at once, how many records
// were written and how many ran at once (one, always), and the run's
// makespan.
func BenchmarkOwnerLaneOverlap(b *testing.B) {
	for _, variant := range []struct {
		name          string
		isOverlapping bool
	}{{"chain", false}, {"lane", true}} {
		b.Run(variant.name, func(b *testing.B) {
			var maxCommands, records, maxRecords int
			var makespan time.Duration
			for b.Loop() {
				probe := newLaneProbe()
				probe.commandDelay, probe.recordDelay = ownerLaneBenchCommandDelay, ownerLaneBenchRecordDelay
				p := lanePlan("a", "b", "c")
				started := time.Now()
				results := laneExecutor(probe, ownerLaneBenchPackages, variant.isOverlapping).Run(b.Context(), p)
				makespan += time.Since(started)
				for name, result := range results {
					if result.Status != StatusPublished {
						b.Fatalf("%s: %v", name, result.Err)
					}
				}
				if len(probe.violations) > 0 {
					b.Fatalf("lane violations: %v", probe.violations)
				}
				maxCommands = max(maxCommands, probe.maxCommand)
				maxRecords = max(maxRecords, probe.maxRecords)
				records += len(probe.recorded)
			}
			b.ReportMetric(float64(maxCommands), "maxConcurrentPublications")
			b.ReportMetric(float64(records)/float64(b.N), "serializedRecords/op")
			b.ReportMetric(float64(maxRecords), "maxConcurrentRecords")
			b.ReportMetric(float64(makespan)/float64(b.N)/ownerLaneBenchMillisecondsIn, "makespanMillis/op")
		})
	}
}
