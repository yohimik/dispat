// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// A probe whose reply the first node cannot take, as one left by a run that
// is over, sorts first in the mailbox; the probe of a live run after it is
// still answered in the same poll, and the failure is still reported.
func TestWorkerAnswersTheProbeAfterAnUnanswerableOne(t *testing.T) {
	for name, refuse := range map[string]func() (ChoreographyReceipt, error){
		"its return fails": func() (ChoreographyReceipt, error) {
			return ChoreographyReceipt{}, errors.New("connection refused")
		},
		"its receipt refuses it": func() (ChoreographyReceipt, error) { return ChoreographyReceipt{}, nil },
	} {
		t.Run(name, func(t *testing.T) {
			dead, live := "dispat-worker-build-a-20260920-probe-aaa", "dispat-worker-build-a-20260921-probe-bbb"
			deadProbe, liveProbe := validProbe(dead), validProbe(live)
			deadProbe.Run = "run-0"
			for _, probe := range []*Assignment{&deadProbe, &liveProbe} {
				probe.ReturnEndpoint, probe.ReturnCertSHA256 = "https://first.example:8443", "pinned-certificate"
				probe.GraphDigest = "graph-digest"
			}
			worker, mailbox := newWorkerFixture(t, dead,
				ChainTip{Branch: dead, OID: "dead-oid", Kind: MessageAssignment}, deadProbe)
			document, err := json.Marshal(liveProbe)
			require.NoError(t, err)
			mailbox.heads = append(mailbox.heads, gitx.RemoteHead{Name: live, OID: "live-oid"})
			mailbox.tips[live] = ChainTip{Branch: live, OID: "live-oid", Kind: MessageAssignment}
			mailbox.documents[live] = document
			signer, err := NewSigner("hunter2")
			require.NoError(t, err)
			worker.ReturnSigner = signer
			answered := false
			worker.returnChannels = map[string]*workerReturnChannel{
				deadProbe.Run: {binding: ChoreographyRunBinding{Run: deadProbe.Run, Generation: deadProbe.Generation,
					PlanDigest: deadProbe.PlanDigest, GraphDigest: deadProbe.GraphDigest},
					endpoint: deadProbe.ReturnEndpoint, certSHA256: deadProbe.ReturnCertSHA256, client: &fakeWorkerReturn{
						probe: func(ChoreographyProbeReply) (ChoreographyReceipt, error) { return refuse() }}},
				liveProbe.Run: {binding: ChoreographyRunBinding{Run: liveProbe.Run, Generation: liveProbe.Generation,
					PlanDigest: liveProbe.PlanDigest, GraphDigest: liveProbe.GraphDigest},
					endpoint: liveProbe.ReturnEndpoint, certSHA256: liveProbe.ReturnCertSHA256, client: &fakeWorkerReturn{
						probe: func(reply ChoreographyProbeReply) (ChoreographyReceipt, error) {
							answered = true
							return ChoreographyReceipt{Kind: MessageResult, Task: PreflightTask, Node: worker.Node,
								Branch: live, ProposalID: reply.AssignmentOID, OID: "first-probe-oid", Accepted: true}, nil
						}}},
			}

			isProgress, err := worker.inspectMailbox(t.Context())

			require.Error(t, err, "the probe that could not be answered is reported")
			assert.True(t, isUnansweredProbe(err))
			assert.True(t, answered, "the live run's probe is answered in the same poll")
			assert.True(t, isProgress)
			assert.True(t, worker.Seen.IsSeen(liveProbe.Run, PreflightTask, 1))
		})
	}
}
