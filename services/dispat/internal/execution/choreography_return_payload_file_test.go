// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

// A node submits the same prepared Result file again after an unanswered
// reply. The HTTP transport closes a request body that can be closed, so the
// client must not hand it the file itself: the resubmission would then find
// a closed file and could never be answered.
func TestChoreographyResultFileCanBeSubmittedAgain(t *testing.T) {
	fixture, persist, broker, binding, spec, offered := newCompiledCancellationFixture(t)
	handler, err := NewChoreographyReturnHandler(ReturnHandlerOptions{
		Broker: broker, Signer: fixture.signer, Binding: binding,
		MaxClaimBytes:  choreographyReturnHTTPTestMaximumDocumentBytes,
		MaxResultBytes: choreographyReturnHTTPTestMaximumDocumentBytes,
		TempDir:        t.TempDir()})
	require.NoError(t, err)
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	pinned := sha256.Sum256(server.Certificate().Raw)
	client, err := NewChoreographyReturnClient(ReturnClientOptions{BaseURL: server.URL,
		PinnedCertSHA256: hex.EncodeToString(pinned[:]), Signer: fixture.signer,
		Binding: binding, MaxResultBytes: choreographyReturnHTTPTestMaximumDocumentBytes})
	require.NoError(t, err)
	defer client.Close()
	claim := ChoreographyClaimProposal{ChoreographyRunBinding: binding,
		Task: spec.Task, Attempt: 1, Node: "node-a", Branch: spec.Branch,
		PickupID:    NewChoreographyPickupID(),
		ExpectedOID: offered.AssignmentOID, InputsDigest: spec.InputsDigest,
		ProposalID: choreographyReturnHTTPTestClaimID}
	completeChoreographyFixtureClaim(t, persist, &claim)
	accepted, err := client.SubmitClaim(t.Context(), claim)
	require.NoError(t, err)
	result := Result{Header: Header{Protocol: ChoreographyProtocolVersion,
		Kind: KindBuild, Run: binding.Run, Generation: binding.Generation,
		PlanDigest: binding.PlanDigest, Task: spec.Task, Attempt: 1,
		Node: claim.Node, Branch: spec.Branch}, Assignment: accepted.OID,
		Status: StatusSucceeded}
	proposal, pack := prepareChoreographyFixturePickupResult(t, fixture,
		choreographyFixturePickupResult{Claim: claim, Accepted: accepted,
			Result: result, ProposalID: choreographyReturnHTTPTestResultID})
	first, err := client.SubmitResult(t.Context(), proposal, pack)
	require.NoError(t, err)
	again, err := client.SubmitResult(t.Context(), proposal, pack)
	require.NoError(t, err, "the same prepared file is still readable for the resubmission")
	require.Equal(t, first, again)
}
