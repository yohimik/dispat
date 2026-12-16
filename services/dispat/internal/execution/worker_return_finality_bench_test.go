// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// benchFinalitySignedAfter is when the fake first node signs each task's
// terminal after the node began to wait for it: the measured admission tail.
const benchFinalitySignedAfter = 40 * time.Millisecond

// heldFinalityReturn is a first node that serves held event requests.
type heldFinalityReturn struct {
	*fakeWorkerReturn
	waits atomic.Int64
	wait  func(context.Context, ChoreographyEventWaitRequest) (ChoreographyEventPage, error)
}

func (f *heldFinalityReturn) WaitEvents(ctx context.Context,
	request ChoreographyEventWaitRequest) (ChoreographyEventPage, error) {
	f.waits.Add(1)
	return f.wait(ctx, request)
}

// BenchmarkNodeSlotFinality measures how long a node with no free slot takes
// to notice its own task's signed terminal, and how many feed reads that
// costs, against a first node that polls ("polled": no held requests) and one
// that holds event requests ("held").
func BenchmarkNodeSlotFinality(b *testing.B) {
	for _, shape := range []string{"polled", "held"} {
		b.Run(shape, func(b *testing.B) {
			fixture := newCompiledRefreshFixtureForRun(b, "run-1")
			var reads atomic.Int64
			var signed atomic.Int64
			answer := func(request ChoreographyEventRequest, page ChoreographyEventPage) ChoreographyEventPage {
				reads.Add(1)
				if time.Now().UnixNano() < signed.Load() {
					return ChoreographyEventPage{Cursor: request.Cursor, Head: request.Cursor}
				}
				return page
			}
			var page ChoreographyEventPage
			fixture.client.poll = func(request ChoreographyEventRequest) (ChoreographyEventPage, error) {
				return answer(request, page), nil
			}
			if shape == "held" {
				fixture.run.channel.client = &heldFinalityReturn{fakeWorkerReturn: fixture.client,
					wait: func(ctx context.Context, request ChoreographyEventWaitRequest) (ChoreographyEventPage, error) {
						select {
						case <-time.After(time.Until(time.Unix(0, signed.Load()))):
						case <-ctx.Done():
							return ChoreographyEventPage{}, ctx.Err()
						}
						return answer(request.ChoreographyEventRequest, page), nil
					}}
			}
			var noticed time.Duration
			b.ResetTimer()
			for range b.N {
				b.StopTimer()
				task, event := newFinalityWakeTask(b, fixture, "api:build")
				page = fixture.page(event)
				receipt := ChoreographyReceipt{Accepted: true, OID: event.ResultReceiptOID, Cursor: fixture.run.frontier.Cursor()}
				b.StartTimer()
				signedAt := time.Now().Add(benchFinalitySignedAfter)
				signed.Store(signedAt.UnixNano())
				require.NoError(b, fixture.worker.awaitNodeSlotDecisionUntil(b.Context(), workerFinalityWaitRequest{
					Task: task, Channel: fixture.run.channel, Receipt: receipt}))
				noticed += time.Since(signedAt)
			}
			b.ReportMetric(float64(noticed.Microseconds())/float64(b.N)/1000, "notice-ms/op")
			b.ReportMetric(float64(reads.Load())/float64(b.N), "feed-reads/op")
		})
	}
}
