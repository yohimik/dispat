// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// aheadContinuationReturn is a first node that takes continuations; the
// tests below answer every request with no offer or never send the one
// they offer.
type aheadContinuationReturn struct {
	*fakeWorkerReturn
	t *testing.T
}

func (f *aheadContinuationReturn) SubmitResultWithContinuation(context.Context, ChoreographyResultProposal,
	io.ReadSeeker, ChoreographyClaimProposal) (ChoreographyReceipt, ChoreographyContinuationReply, error) {
	f.t.Error("no continuation was offered to be sent")
	return ChoreographyReceipt{}, ChoreographyContinuationReply{}, nil
}

// takeContinuationRequests makes the fixture's run take continuations and
// returns the channel its task goroutine asks on.
func takeContinuationRequests(t *testing.T, fixture *resultPackTestFixture) chan *workerContinuationRequest {
	t.Helper()
	channel := fixture.worker.returnChannels[fixture.task.assignment.Run]
	channel.client = &aheadContinuationReturn{fakeWorkerReturn: channel.client.(*fakeWorkerReturn), t: t}
	requests := make(chan *workerContinuationRequest)
	fixture.worker.continuationRequests = requests
	return requests
}

// holdResultPack makes the Result's pack-objects wait for the file it
// answers; creating the file lets it go.
func holdResultPack(t *testing.T) string {
	t.Helper()
	marker := filepath.Join(t.TempDir(), "requested")
	t.Setenv("DISPAT_TEST_PACK_WAIT_FOR", marker)
	return marker
}

// release lets a held pack-objects go.
func releaseResultPack(t *testing.T, marker string) {
	t.Helper()
	require.NoError(t, os.WriteFile(marker, nil, resultPackTestFileMode))
}

// A finished task's continuation is asked for as soon as its Result commit
// is signed, while the Result's pack is still to be published: the
// reservation's durable write overlaps the pack's export and publication,
// and the finished task may hand its slot over from then on. The pack's
// export waits until the request was seen, so the order is the code's and
// not the scheduler's.
func TestContinuationIsRequestedWhileTheResultPackIsPublished(t *testing.T) {
	fixture := newResultPackTestFixture(t, 32)
	mailbox := resolveResultPackMailbox(t, fixture)
	log := recordResultPackGit(t, "", mailbox)
	marker := holdResultPack(t)
	fixture.worker.Cache.CloseLocalRemotes()
	requests := takeContinuationRequests(t, fixture)
	fixture.task.markProcessGroupEnded()
	seen := make(chan string, 1)
	// The request is asked for before the pack-objects even starts; one that
	// has not come within the bound waits for the pack, which is let go so
	// that the test fails in seconds rather than the pack's ten.
	requested := make(chan struct{})
	go func() {
		select {
		case <-requested:
		case <-time.After(checkoutAheadAnswerBound):
			_ = os.WriteFile(marker, nil, resultPackTestFileMode)
		}
	}()
	go func() {
		request := <-requests
		close(requested)
		raw, err := os.ReadFile(log)
		if errors.Is(err, fs.ErrNotExist) {
			raw, err = nil, nil
		}
		switch {
		case err != nil:
			seen <- err.Error()
		case indexResultPackPublication(string(raw), mailbox) >= 0 || strings.Contains(string(raw), " pack-objects "):
			seen <- "the request came after the Result's pack"
		case !request.task.handOverSlot():
			seen <- "the finished task could not hand its slot over"
		default:
			request.task.takeBackSlot()
			seen <- ""
		}
		request.reply <- nil
		releaseResultPack(t, marker)
	}()
	_, err := fixture.worker.returnTaskResult(t.Context(), fixture.task, fixture.report, carriedOutputs(fixture.report.Outputs))
	require.NoError(t, err)
	require.Empty(t, <-seen)
	require.Equal(t, 1, fixture.submissions, "the Result went alone")
}

// A continuation reserved for a Result that is then never sent, whether
// its pack is over the limit, its local indexing or its publication fails,
// or the report's time runs out while the pack is written, never left the
// node: it is settled as not sent, with the ledger head its proposal was
// built against as the evidence its release records.
func TestAContinuationWhoseResultIsNeverSentIsSettledAsNotSent(t *testing.T) {
	const builtAgainst = "6666666666666666666666666666666666666666"
	for _, failure := range []string{"oversized", "index", "push", "report time"} {
		t.Run(failure, func(t *testing.T) {
			size := 32
			if failure == "index" {
				size = resultPackTestLargeBytes
			}
			fixture := newResultPackTestFixture(t, size)
			mailbox := resolveResultPackMailbox(t, fixture)
			injection := ""
			if failure == "index" || failure == "push" {
				injection = failure
			}
			recordResultPackGit(t, injection, mailbox)
			marker := holdResultPack(t)
			fixture.worker.Cache.CloseLocalRemotes()
			if failure == "oversized" {
				fixture.worker.Report.Limits.MaxPackBytes = 1
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			requests := takeContinuationRequests(t, fixture)
			outcome := make(chan workerContinuationOutcome, 1)
			go func() {
				request := <-requests
				request.reply <- &workerContinuationOffer{outcome: outcome,
					proposal: ChoreographyClaimProposal{Task: "next:build", ExpectedLedgerOID: builtAgainst}}
				if failure == "report time" {
					cancel()
				}
				releaseResultPack(t, marker)
			}()
			_, err := fixture.worker.returnTaskResult(ctx, fixture.task, fixture.report, carriedOutputs(fixture.report.Outputs))
			require.Error(t, err)
			require.Zero(t, fixture.submissions)
			select {
			case settled := <-outcome:
				require.Equal(t, workerContinuationOutcome{isUnsent: true, evidenceOID: builtAgainst}, settled)
			default:
				t.Fatal("the unsent continuation was left without an outcome")
			}
		})
	}
}
