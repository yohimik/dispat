// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"
	"time"
)

// The start a benchmark node walks through: the first node writes the probe
// some time after the node started, the node answers it at its next poll,
// and the run's notice follows the answer after the graph is initialized.
const (
	benchNoticeProbeStepMilliseconds = 7
	benchNoticeProbeSpanMilliseconds = 250
	benchNoticeRunDelayMilliseconds  = 120
	benchNoticeWalkWindow            = 2 * time.Second
)

// BenchmarkWorkerRunNoticeWait reports how long a node started beside its
// run leaves the probe and then the run's notice unread, and how many polls
// it makes in the first two seconds, under the poll rhythm. The clock is
// simulated, so the figures are the rhythm's, not the machine's.
func BenchmarkWorkerRunNoticeWait(b *testing.B) {
	started := time.Unix(1_700_000_000, 0)
	var waited time.Duration
	polls := 0
	for i := range b.N {
		probeAt := started.Add(time.Duration(i*benchNoticeProbeStepMilliseconds%benchNoticeProbeSpanMilliseconds) * time.Millisecond)
		rhythm := newWorkerPollRhythm(started)
		observation := workerPollObservation{now: started, current: minimumPollInterval}
		var noticeAt, answeredAt time.Time
		for observation.now.Before(started.Add(benchNoticeWalkWindow)) {
			polls++
			observation.isProgress = false
			if answeredAt.IsZero() && !observation.now.Before(probeAt) {
				answeredAt = observation.now
				waited += answeredAt.Sub(probeAt)
				noticeAt = answeredAt.Add(benchNoticeRunDelayMilliseconds * time.Millisecond)
				observation.isProgress, observation.probedAt = true, answeredAt
			} else if !noticeAt.IsZero() && !observation.now.Before(noticeAt) {
				waited += observation.now.Sub(noticeAt)
				noticeAt = time.Time{}
				observation.isProgress, observation.hasRuns, observation.probedAt = true, true, time.Time{}
			}
			observation.current = rhythm.resolveInterval(observation)
			observation.now = observation.now.Add(observation.current)
		}
	}
	b.ReportMetric(float64(waited.Milliseconds())/float64(b.N), "notice-wait-ms/op")
	b.ReportMetric(float64(polls)/float64(b.N), "polls/op")
}
