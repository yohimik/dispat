// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"testing"
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	// turnBenchQuietPeriod without a new git process, while another decision
	// holds the turn, means that a waiting Result has nothing more to do.
	turnBenchQuietPeriod = 500 * time.Millisecond
	turnBenchPoll        = 10 * time.Millisecond
)

// BenchmarkResultTurn measures the git processes the first node starts for a
// Result inside its turn, when the Result arrived while another decision held
// the turn.
func BenchmarkResultTurn(b *testing.B) {
	var processes int64
	for range b.N {
		b.StopTimer()
		f := newOutputResultFixture(b)
		f.broker.mu.Lock()
		answered := make(chan error, 1)
		go func() {
			_, err := f.broker.AcceptResult(context.Background(), f.proposal, f.pack)
			answered <- err
		}()
		started, quietSince := gitx.GitInvocations(), time.Now()
		for time.Since(quietSince) < turnBenchQuietPeriod {
			time.Sleep(turnBenchPoll)
			if now := gitx.GitInvocations(); now != started {
				started, quietSince = now, time.Now()
			}
		}
		b.StartTimer()
		f.broker.mu.Unlock()
		if err := <-answered; err != nil {
			b.Fatal(err)
		}
		processes += int64(gitx.GitInvocations() - started)
	}
	b.ReportMetric(float64(processes)/float64(b.N), "turn-git-processes/result")
}
