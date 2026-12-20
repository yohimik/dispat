// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// continuationWireBroker is a first node that answers any Result; with
// decidingContinuationWireBroker it also decides continuations, granting
// each one.
type continuationWireBroker struct {
	ChoreographyReturnBrokerx
}

func (b *continuationWireBroker) AcceptResult(_ context.Context, p ChoreographyResultProposal,
	_ *os.File) (ChoreographyReceipt, error) {
	query, err := FormatResultReceiptQuery(p)
	if err != nil {
		return ChoreographyReceipt{}, err
	}
	return ChoreographyReceipt{ChoreographyRunBinding: p.ChoreographyRunBinding, Kind: choreographyResultKind,
		Task: p.Task, Attempt: p.Attempt, Node: p.Node, Branch: p.Branch, ProposalID: p.ProposalID,
		ProposalDigest: query.ProposalDigest, OID: "result-oid", Accepted: true}, nil
}

type decidingContinuationWireBroker struct {
	continuationWireBroker
}

func (b *decidingContinuationWireBroker) AcceptResultWithContinuation(ctx context.Context,
	p ChoreographyResultProposal, payload *os.File,
	c ChoreographyClaimProposal) (ChoreographyReceipt, ChoreographyContinuationAnswer, error) {
	receipt, err := b.AcceptResult(ctx, p, payload)
	query, queryErr := FormatClaimReceiptQuery(c)
	if queryErr != nil {
		return ChoreographyReceipt{}, ChoreographyContinuationAnswer{}, queryErr
	}
	return receipt, ChoreographyContinuationAnswer{Receipt: ChoreographyReceipt{
		ChoreographyRunBinding: c.ChoreographyRunBinding, Kind: choreographyClaimKind, Task: c.Task,
		Attempt: c.Attempt, Node: c.Node, Branch: c.Branch, ProposalID: c.ProposalID,
		ProposalDigest: query.ProposalDigest, OID: "claim-oid", Accepted: true}}, err
}

func newContinuationWireClient(t *testing.T, broker ChoreographyReturnBrokerx) *ChoreographyReturnClient {
	t.Helper()
	signer, err := NewSigner(choreographyReturnHTTPTestWrongSecret)
	require.NoError(t, err)
	handler, err := NewChoreographyReturnHandler(ReturnHandlerOptions{Broker: broker, Signer: signer,
		Binding: testReturnBinding(), MaxClaimBytes: choreographyReturnHTTPTestMaximumDocumentBytes,
		MaxResultBytes: choreographyReturnHTTPTestMaximumDocumentBytes, TempDir: t.TempDir()})
	require.NoError(t, err)
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	pinned := sha256.Sum256(server.Certificate().Raw)
	client, err := NewChoreographyReturnClient(ReturnClientOptions{BaseURL: server.URL,
		PinnedCertSHA256: hex.EncodeToString(pinned[:]), Signer: signer, Binding: testReturnBinding(),
		MaxResultBytes: choreographyReturnHTTPTestMaximumDocumentBytes})
	require.NoError(t, err)
	t.Cleanup(func() { client.Close() })
	return client
}

func continuationWireProposals(t *testing.T) (ChoreographyResultProposal, *bytes.Reader, ChoreographyClaimProposal) {
	t.Helper()
	payload := bytes.NewReader([]byte("pack"))
	result, err := PrepareChoreographyResult(t.Context(), ChoreographyResultProposal{
		ChoreographyRunBinding: testReturnBinding(), Task: "build", Attempt: 1, Node: "node-b",
		Branch: "task-build", ClaimOID: "claim", InputsDigest: "inputs", ProposalID: "result",
		ResultDigest: "result-commit"}, payload, choreographyReturnHTTPTestMaximumDocumentBytes)
	require.NoError(t, err)
	continuation := ChoreographyClaimProposal{ChoreographyRunBinding: testReturnBinding(), Task: "test",
		Attempt: 1, Node: "node-b", Branch: "task-test", ExpectedOID: "test-tip", ExpectedLedgerOID: "ledger",
		GraphRootOID: "root", MembershipEpochOID: "epoch", CapacityAuthorityID: "authority",
		LeaseIntentID: "lease", LeaseWeight: 1, ProposalID: "continuation", Continuation: true}
	return result, payload, continuation
}

// TestContinuationTravelsInHeadersAFirstNodeWithoutItIgnores: the Result
// document is unchanged, so a first node that does not decide continuations
// accepts the Result and answers nothing for the continuation; one that
// decides them answers its signed receipt beside the Result's.
func TestContinuationTravelsInHeadersAFirstNodeWithoutItIgnores(t *testing.T) {
	result, payload, continuation := continuationWireProposals(t)
	old := newContinuationWireClient(t, &continuationWireBroker{})
	receipt, reply, err := old.SubmitResultWithContinuation(t.Context(), result, payload, continuation)
	require.NoError(t, err, "the Result is read by a first node without continuations")
	assert.True(t, receipt.Accepted)
	assert.False(t, reply.IsAnswered, "the node treats its continuation as not sent")

	deciding := newContinuationWireClient(t, &decidingContinuationWireBroker{})
	receipt, reply, err = deciding.SubmitResultWithContinuation(t.Context(), result, payload, continuation)
	require.NoError(t, err)
	assert.True(t, receipt.Accepted)
	require.True(t, reply.IsAnswered)
	assert.True(t, reply.Receipt.Accepted)
	assert.Equal(t, "claim-oid", reply.Receipt.OID)
}

// decliningContinuationWireBroker accepts each Result and answers its
// continuation as one it does not decide.
type decliningContinuationWireBroker struct {
	continuationWireBroker
}

func (b *decliningContinuationWireBroker) AcceptResultWithContinuation(ctx context.Context,
	p ChoreographyResultProposal, payload *os.File,
	_ ChoreographyClaimProposal) (ChoreographyReceipt, ChoreographyContinuationAnswer, error) {
	receipt, err := b.AcceptResult(ctx, p, payload)
	return receipt, ChoreographyContinuationAnswer{IsUndecided: true}, err
}

// TestContinuationAnsweredAsUndecidedReachesTheNodeAsNotDecided: a
// continuation the first node answers as undecided reaches the node exactly
// as from a first node that does not decide continuations, with its Result's
// receipt, so the node releases it instead of submitting the pair again.
func TestContinuationAnsweredAsUndecidedReachesTheNodeAsNotDecided(t *testing.T) {
	result, payload, continuation := continuationWireProposals(t)
	client := newContinuationWireClient(t, &decliningContinuationWireBroker{})
	receipt, reply, err := client.SubmitResultWithContinuation(t.Context(), result, payload, continuation)
	require.NoError(t, err)
	assert.True(t, receipt.Accepted)
	assert.False(t, reply.IsAnswered)
	assert.False(t, reply.IsUnsettled)
}
