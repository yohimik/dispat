// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57: the first node's return channel, sent requests no honest node
// sends, while a compilation run is in flight.
//
// Every request to the return channel is a signed document. A party that can
// reach the first node's address but does not hold the run's secret, or holds
// it and sends a document of the wrong kind, for another run, or one the
// protocol cannot parse, must be refused there and then: no ledger event, no
// receipt, no change to the run the honest node is serving. The scenario
// holds the run open on a build that waits for the test, sends every forged
// request, and then lets the run finish.

import (
	"bytes"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
)

const (
	returnForgeryPathPrefix      = "/dispat/choreography/v1/"
	returnForgerySignatureHeader = "X-Dispat-Signature"
	returnForgeryDocumentHeader  = "X-Dispat-Document"
	returnForgeryRequestTimeout  = 20 * time.Second
	returnForgeryStartWait       = 60 * time.Second
	returnForgeryPoll            = 50 * time.Millisecond
	// returnForgeryGateIterations bounds the build's wait for the gate at a
	// tenth of a second each, far past the scenario's own bound.
	returnForgeryGateIterations = 1200
	// returnForgeryOversizeBytes is larger than any document limit a first
	// node applies to a control request.
	returnForgeryOversizeBytes = 64 << 20
	returnForgeryOtherSecret   = "not-the-run-secret"
	returnForgeryRogueNode     = "rogue-node"
	// returnForgeryResultPayload is the body of every forged Result upload.
	returnForgeryResultPayload = "payload"
	// returnForgeryUnencodedDocument is not base64url.
	returnForgeryUnencodedDocument = "%%not-base64%%"
)

// returnForgeryRequest is one forged request and the status it must get.
type returnForgeryRequest struct {
	path     string
	method   string
	kind     string
	body     []byte
	secret   string
	isSigned bool
	// isDocumentHeader carries the signed document in the header a Result
	// upload uses, with body as its payload.
	isDocumentHeader bool
	// documentHeader replaces the encoded document with exact bytes.
	documentHeader string
	status         int
}

// returnForgeryBinding is the run identity every request names; the forged
// documents either name it exactly or name another run.
type returnForgeryBinding struct {
	Run         string `json:"run"`
	Generation  string `json:"generation"`
	PlanDigest  string `json:"planDigest"`
	GraphDigest string `json:"graphDigest"`
}

// TestExecutionReturnChannelRefusesForgedRequests: while a compilation run
// waits on a build, the first node's return channel is sent forged
// requests. An unknown path or method is not found. A claim, cancellation
// acknowledgement, receipt query, event query, held event query, join, drain
// or Result whose signature is missing, made with another secret or made for
// another kind of document is refused as invalid, and so is a correctly
// signed document that is oversized, carries a field the protocol does not
// define, has bytes after its document, or names another run. A correctly
// signed event query for the run is answered with a page signed by the run.
// A replay of the accepted claim gets its durable receipt; the same proposal
// with another body, a lease that is not the attempt's or another graph stays
// unsettled; a claim from a node the run never admitted gets a signed
// refusal for a stale epoch.
// None of it reaches the ledger: the honest node's build finishes, the
// package is published once, and no ledger event names the rogue node.
func TestExecutionReturnChannelRefusesForgedRequests(t *testing.T) {
	skipDistributedModeOnWindows(t)
	gate := filepath.Join(t.TempDir(), "gate")
	started := filepath.Join(t.TempDir(), "started")
	rig := newExecutionRig(t, func(cfg *models.File) {
		cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker, Publish: models.RunOnlyOrchestrator}
		cfg.Scripts["build"] = models.Script{executionRecordingScript + " && " + fmt.Sprintf(
			`printf started > %q; i=0; while [ ! -f %q ] && [ "$i" -lt %d ]; do i=$((i + 1)); sleep .1; done`,
			started, gate, returnForgeryGateIterations)}
	})
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 0)
	release := rig.repo.StartReleaseEnv(rig.env(), "release", "--return-endpoint", rig.returnURL)
	isReleaseWaited := false
	defer func() {
		if !isReleaseWaited {
			_ = os.WriteFile(gate, nil, 0o600)
			release.Wait()
		}
		stopAll(t, []*executionWorker{worker})
	}()
	returnForgeryAwaitFile(t, started)

	binding := returnForgeryRunBinding(t, rig.mailbox)
	other := binding
	other.Run = strings.Repeat("0", len(binding.Run))
	for name, request := range returnForgeryRequests(binding, other) {
		t.Run(name, func(t *testing.T) {
			status, _, _ := returnForgerySend(t, rig.returnURL, request)
			assert.Equal(t, request.status, status, "the first node answers %s %s", request.method, request.path)
		})
	}
	accepted := returnForgeryAcceptedClaim(t, rig.mailbox)
	for name, replay := range map[string]struct {
		change func(map[string]any)
		status int
		// isAccepted and refusalReason are what a signed 200 answer says.
		isAccepted    bool
		refusalReason string
	}{
		// The durable receipt answers an exact replay; nothing starts again.
		"the accepted claim replayed exactly": {change: func(map[string]any) {}, status: http.StatusOK,
			isAccepted: true},
		// The same proposal identity with another body is not the claim the
		// receipt is for, and no receipt is given for it.
		"the accepted claim's identity with another weight": {
			change: func(claim map[string]any) { claim["leaseWeight"] = 2 }, status: http.StatusServiceUnavailable},
		"a new proposal whose lease is not the attempt's": {
			change: func(claim map[string]any) {
				claim["proposalId"] = strings.Repeat("1", 64)
				claim["leaseIntentId"] = strings.Repeat("2", 64)
			}, status: http.StatusServiceUnavailable},
		"a new proposal naming another graph": {
			change: func(claim map[string]any) {
				claim["proposalId"] = strings.Repeat("3", 64)
				claim["graphRootOid"] = strings.Repeat("4", 40)
			}, status: http.StatusServiceUnavailable},
		// A node outside the run's membership epoch is refused in a signed
		// receipt, so it learns it must not build.
		"a new proposal from a node the run did not admit": {
			change: func(claim map[string]any) {
				claim["proposalId"] = strings.Repeat("5", 64)
				claim["node"] = returnForgeryRogueNode
			}, status: http.StatusOK, refusalReason: "stale-epoch"},
		"a continuation that binds its inputs": {
			change: func(claim map[string]any) {
				claim["proposalId"] = strings.Repeat("6", 64)
				claim["continuation"] = true
			}, status: http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			claim := map[string]any{}
			for key, value := range accepted {
				claim[key] = value
			}
			replay.change(claim)
			document, err := json.Marshal(claim)
			require.NoError(t, err)
			status, answer, _ := returnForgerySend(t, rig.returnURL, returnForgeryRequest{path: "claim",
				kind: "choreography-claim-proposal", body: document, secret: executionSecret, isSigned: true})
			require.Equal(t, replay.status, status, "answer: %s", answer)
			if status != http.StatusOK {
				return
			}
			var receipt struct {
				Accepted      bool   `json:"accepted"`
				Refused       bool   `json:"refused"`
				RefusalReason string `json:"refusalReason"`
				Node          string `json:"node"`
			}
			require.NoError(t, json.Unmarshal(answer, &receipt), "answer: %s", answer)
			assert.Equal(t, replay.isAccepted, receipt.Accepted, "answer: %s", answer)
			assert.Equal(t, !replay.isAccepted, receipt.Refused, "answer: %s", answer)
			assert.Equal(t, replay.refusalReason, receipt.RefusalReason, "answer: %s", answer)
			assert.Equal(t, claim["node"], receipt.Node, "the receipt answers the proposing node")
		})
	}
	t.Run("an event query for the run is answered and signed", func(t *testing.T) {
		query := returnForgeryEventQuery(binding, executionNode, 1)
		status, page, signature := returnForgerySend(t, rig.returnURL, returnForgeryRequest{
			path: "events", kind: "choreography-event-query", body: query, secret: executionSecret, isSigned: true})
		require.Equal(t, http.StatusOK, status, "page: %s", page)
		assert.Equal(t, executionSign("choreography-event-page", executionSecret, page), signature,
			"the page is signed by the run")
	})

	require.NoError(t, os.WriteFile(gate, nil, 0o600))
	res := release.Wait()
	isReleaseWaited = true
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.Equal(t, []string{"core"}, executionReleasedPackages(res), "the run published its package")
	assert.Equal(t, 1, executionBuildCount(rig, "core"), "the honest build ran once: %v", rig.runs())
	for _, event := range executionLateJoinLedgerEvents(t, rig.mailbox) {
		assert.NotEqual(t, returnForgeryRogueNode, event.Node, "no forged request reached the ledger: %+v", event)
	}
}

// returnForgeryRequests are the forged requests and the answers they get.
func returnForgeryRequests(binding, other returnForgeryBinding) map[string]returnForgeryRequest {
	claim := returnForgeryClaim(binding)
	otherClaim := returnForgeryClaim(other)
	query := returnForgeryEventQuery(binding, returnForgeryRogueNode, 1)
	signed := func(path, kind string, body []byte, status int) returnForgeryRequest {
		return returnForgeryRequest{path: path, kind: kind, body: body, secret: executionSecret, isSigned: true, status: status}
	}
	requests := map[string]returnForgeryRequest{
		"an unknown path":        signed("forged", "choreography-claim-proposal", claim, http.StatusNotFound),
		"a read of a claim path": {path: "claim", method: http.MethodGet, status: http.StatusNotFound},
		"an oversized claim":     signed("claim", "choreography-claim-proposal", bytes.Repeat([]byte(" "), returnForgeryOversizeBytes), http.StatusBadRequest),
		"a claim with a field the protocol does not define": signed("claim", "choreography-claim-proposal",
			returnForgeryWithField(claim, "forged", true), http.StatusBadRequest),
		"a claim with bytes after its document": signed("claim", "choreography-claim-proposal",
			append(append([]byte{}, claim...), []byte(" {}")...), http.StatusBadRequest),
		"a claim for another run":              signed("claim", "choreography-claim-proposal", otherClaim, http.StatusBadRequest),
		"an event query for another run":       signed("events", "choreography-event-query", returnForgeryEventQuery(other, returnForgeryRogueNode, 1), http.StatusBadRequest),
		"an event query for no events":         signed("events", "choreography-event-query", returnForgeryEventQuery(binding, returnForgeryRogueNode, 0), http.StatusBadRequest),
		"a held event query for another run":   signed("events/wait", "choreography-event-wait", returnForgeryEventQuery(other, returnForgeryRogueNode, 1), http.StatusBadRequest),
		"an acknowledgement naming no attempt": signed("ack", "choreography-ack-proposal", returnForgeryWithBinding(binding, map[string]any{"task": "core"}), http.StatusBadRequest),
		"a receipt query naming nothing":       signed("receipt", "choreography-receipt-query", returnForgeryWithBinding(binding, map[string]any{}), http.StatusBadRequest),
		"a join naming nothing":                signed("join", "choreography-join-proposal", returnForgeryWithBinding(binding, map[string]any{}), http.StatusBadRequest),
		"a join receipt query naming nothing":  signed("join-receipt", "choreography-join-query", returnForgeryWithBinding(binding, map[string]any{}), http.StatusBadRequest),
		"a drain naming nothing":               signed("drain", "choreography-drain-proposal", returnForgeryWithBinding(binding, map[string]any{}), http.StatusBadRequest),
		"a drain receipt query naming nothing": signed("drain-receipt", "choreography-drain-query", returnForgeryWithBinding(binding, map[string]any{}), http.StatusBadRequest),
		"a Result whose document is not encoded": {path: "result", kind: "choreography-result-proposal",
			body: claim, secret: executionSecret, isSigned: true, isDocumentHeader: true,
			documentHeader: returnForgeryUnencodedDocument, status: http.StatusBadRequest},
		"a Result naming nothing": {path: "result", kind: "choreography-result-proposal",
			body: returnForgeryWithBinding(binding, map[string]any{}), secret: executionSecret, isSigned: true,
			isDocumentHeader: true, status: http.StatusBadRequest},
	}
	for path, kind := range map[string]string{
		"claim": "choreography-claim-proposal", "ack": "choreography-ack-proposal",
		"receipt": "choreography-receipt-query", "events": "choreography-event-query",
		"events/wait": "choreography-event-wait", "join": "choreography-join-proposal",
		"join-receipt": "choreography-join-query", "drain": "choreography-drain-proposal",
		"drain-receipt": "choreography-drain-query",
	} {
		body := query
		if path == "claim" {
			body = claim
		}
		requests["an unsigned "+path] = returnForgeryRequest{path: path, kind: kind, body: body, status: http.StatusBadRequest}
		requests["a "+path+" signed with another secret"] = returnForgeryRequest{path: path, kind: kind, body: body,
			secret: returnForgeryOtherSecret, isSigned: true, status: http.StatusBadRequest}
		requests["a "+path+" signed as another kind"] = returnForgeryRequest{path: path, kind: "choreography-receipt",
			body: body, secret: executionSecret, isSigned: true, status: http.StatusBadRequest}
	}
	requests["a Result signed with another secret"] = returnForgeryRequest{path: "result",
		kind: "choreography-result-proposal", body: claim, secret: returnForgeryOtherSecret, isSigned: true,
		isDocumentHeader: true, status: http.StatusBadRequest}
	return requests
}

// returnForgeryClaim is a claim proposal every field of which is filled, by
// a node no run admitted.
func returnForgeryClaim(binding returnForgeryBinding) []byte {
	return returnForgeryWithBinding(binding, map[string]any{
		"task": "core:1:", "attempt": 1, "node": returnForgeryRogueNode, "branch": "dispat-task-forged",
		"expectedOid": strings.Repeat("a", 40), "expectedLedgerOid": strings.Repeat("b", 40),
		"graphRootOid": strings.Repeat("c", 40), "membershipEpochOid": strings.Repeat("d", 40),
		"capacityAuthorityId": "forged", "leaseIntentId": "forged", "leaseWeight": 1,
		"inputsDigest": strings.Repeat("e", 64), "proposalId": "forged",
	})
}

// returnForgeryEventQuery asks for one page of the run's signed feed.
func returnForgeryEventQuery(binding returnForgeryBinding, node string, maxEvents int) []byte {
	return returnForgeryWithBinding(binding, map[string]any{
		"node": node, "cursor": map[string]any{"oid": "", "sequence": 0}, "maxEvents": maxEvents})
}

// returnForgeryWithBinding is a document of these fields that names the run.
func returnForgeryWithBinding(binding returnForgeryBinding, fields map[string]any) []byte {
	document := map[string]any{"run": binding.Run, "generation": binding.Generation,
		"planDigest": binding.PlanDigest, "graphDigest": binding.GraphDigest}
	for key, value := range fields {
		document[key] = value
	}
	encoded, err := json.Marshal(document)
	if err != nil {
		panic(err)
	}
	return encoded
}

// returnForgeryWithField adds one field to a document.
func returnForgeryWithField(document []byte, key string, value any) []byte {
	var fields map[string]any
	if err := json.Unmarshal(document, &fields); err != nil {
		panic(err)
	}
	fields[key] = value
	encoded, err := json.Marshal(fields)
	if err != nil {
		panic(err)
	}
	return encoded
}

// returnForgerySend sends one request and returns the status, the body and
// the signature header of the answer.
//
// The client does not check the first node's certificate: the run's own
// nodes pin it, and what this scenario proves is what the first node does
// with a request from a party that does not.
func returnForgerySend(t *testing.T, endpoint string, request returnForgeryRequest) (int, []byte, string) {
	t.Helper()
	method := request.method
	if method == "" {
		method = http.MethodPost
	}
	body := request.body
	if request.isDocumentHeader {
		body = []byte(returnForgeryResultPayload)
	}
	httpRequest, err := http.NewRequest(method, endpoint+returnForgeryPathPrefix+request.path, bytes.NewReader(body))
	require.NoError(t, err)
	if request.isDocumentHeader {
		document := request.documentHeader
		if document == "" {
			document = base64.RawURLEncoding.EncodeToString(request.body)
		}
		httpRequest.Header.Set(returnForgeryDocumentHeader, document)
	}
	if request.isSigned {
		httpRequest.Header.Set(returnForgerySignatureHeader, executionSign(request.kind, request.secret, request.body))
	}
	client := &http.Client{Timeout: returnForgeryRequestTimeout, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}} //nolint:gosec // see the comment above
	response, err := client.Do(httpRequest)
	require.NoError(t, err)
	defer response.Body.Close()
	answer, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	return response.StatusCode, answer, response.Header.Get(returnForgerySignatureHeader)
}

// returnForgeryAwaitFile waits for the build to say it started.
func returnForgeryAwaitFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(returnForgeryStartWait)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(returnForgeryPoll)
	}
	t.Fatalf("the build did not start within %s", returnForgeryStartWait)
}

// returnForgeryRunBinding reads the run identity off the signed ledger
// root, as a party with read access to the mailbox can.
func returnForgeryRunBinding(t *testing.T, mailbox string) returnForgeryBinding {
	t.Helper()
	refs := executionProtocolRefs(t, mailbox, "dispat-ledger-")
	require.Len(t, refs, 1, "the run has one signed ledger")
	document := bareGit(t, mailbox, "show", "refs/heads/"+refs[0]+":dispat/choreography-ledger.json")
	var binding returnForgeryBinding
	require.NoError(t, json.Unmarshal([]byte(document), &binding))
	require.NotEmpty(t, binding.Run, "the ledger names its run: %s", document)
	require.NotEmpty(t, binding.GraphDigest, "the ledger names its graph: %s", document)
	return binding
}

// returnForgeryAcceptedClaim is the claim document the honest node's
// accepted claim was persisted as, read off its task ref.
func returnForgeryAcceptedClaim(t *testing.T, mailbox string) map[string]any {
	t.Helper()
	for _, ref := range executionProtocolRefs(t, mailbox, "dispat-task-") {
		for _, carried := range executionChain(t, mailbox, ref) {
			if carried != "choreography-claim" {
				continue
			}
			return executionMessage(t, mailbox, ref, carried)
		}
	}
	t.Fatal("no task ref carries the accepted claim")
	return nil
}
