// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	returnPayloadRecoveryTaskName      = "build"
	returnPayloadRecoveryNodeName      = "node-a"
	returnPayloadRecoveryClaimOID      = "claim"
	returnPayloadRecoveryInputsDigest  = "inputs"
	returnPayloadRecoveryProposalID    = "result-proposal"
	returnPayloadRecoveryResultDigest  = "result"
	returnPayloadRecoveryReceiptOID    = "result-receipt"
	returnPayloadRecoveryBody          = "worker result payload"
	returnPayloadRecoveryFaultMessage  = "result file could not be read"
	returnPayloadRecoveryFirstRewind   = 1
	returnPayloadRecoverySecondRewind  = 2
	returnPayloadRecoveryNoRewindFault = 0
	returnPayloadRecoveryStartOffset   = 0
	returnPayloadRecoveryMissingLimit  = 0
	returnPayloadRecoveryExtraByte     = "!"
)

var errReturnPayloadRecoveryFile = errors.New(returnPayloadRecoveryFaultMessage)

type returnPayloadRecoveryFile struct {
	*strings.Reader
	failRewind    int
	rewindCount   int
	shouldFailEnd bool
}

func (f *returnPayloadRecoveryFile) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekEnd:
		if f.shouldFailEnd {
			return returnPayloadRecoveryStartOffset, errReturnPayloadRecoveryFile
		}
	case io.SeekStart:
		f.rewindCount++
		if f.rewindCount == f.failRewind {
			return returnPayloadRecoveryStartOffset, errReturnPayloadRecoveryFile
		}
	}
	return f.Reader.Seek(offset, whence)
}

type returnPayloadRecoveryTransport struct {
	t     *testing.T
	reply *returnEvidenceTransport
}

func (r returnPayloadRecoveryTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	r.t.Helper()
	require.NotNil(r.t, r.reply, "an unusable result payload must be refused before transmission")
	payload, err := io.ReadAll(request.Body)
	require.NoError(r.t, err)
	require.Equal(r.t, returnPayloadRecoveryBody, string(payload))
	require.Equal(r.t, int64(len(payload)), request.ContentLength)
	return r.reply.RoundTrip(request)
}

func returnPayloadRecoveryProposal(client *ChoreographyReturnClient) ChoreographyResultProposal {
	return ChoreographyResultProposal{
		ChoreographyRunBinding: client.binding,
		Task:                   returnPayloadRecoveryTaskName,
		Node:                   returnPayloadRecoveryNodeName,
		Attempt:                returnMinimumTaskAttempt,
		Branch:                 FormatChoreographyTaskBranch(client.binding.Run, returnPayloadRecoveryTaskName),
		ClaimOID:               returnPayloadRecoveryClaimOID,
		InputsDigest:           returnPayloadRecoveryInputsDigest,
		ProposalID:             returnPayloadRecoveryProposalID,
		ResultDigest:           returnPayloadRecoveryResultDigest,
	}
}

func TestChoreographyResultPreparationRefusesAnUnreadablePayload(t *testing.T) {
	client, _ := newReturnEvidenceClient(t)
	proposal := returnPayloadRecoveryProposal(client)
	for _, test := range []struct {
		name       string
		failRewind int
		cause      error
		message    string
	}{
		{name: "first rewind", failRewind: returnPayloadRecoveryFirstRewind, cause: errReturnPayloadRecoveryFile,
			message: fmt.Errorf(returnResultRewindErrorFormat, errReturnPayloadRecoveryFile).Error()},
		{name: "rewind after hashing", failRewind: returnPayloadRecoverySecondRewind, cause: errReturnPayloadRecoveryFile,
			message: fmt.Errorf(returnResultRewindErrorFormat, errReturnPayloadRecoveryFile).Error()},
		{name: "cancelled hashing", failRewind: returnPayloadRecoveryNoRewindFault, cause: context.Canceled,
			message: fmt.Errorf(returnResultHashErrorFormat, context.Canceled).Error()},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if errors.Is(test.cause, context.Canceled) {
				cancel()
			}
			file := &returnPayloadRecoveryFile{Reader: strings.NewReader(returnPayloadRecoveryBody), failRewind: test.failRewind}
			got, err := PrepareChoreographyResult(ctx, proposal, file, client.maxResultBytes)
			require.EqualError(t, err, test.message)
			require.ErrorIs(t, err, test.cause)
			require.Zero(t, got)
		})
	}

	got, err := PrepareChoreographyResult(t.Context(), proposal, strings.NewReader(returnPayloadRecoveryBody), returnPayloadRecoveryMissingLimit)
	require.EqualError(t, err, returnResultPayloadLimitError)
	require.Zero(t, got)

	file := strings.NewReader(returnPayloadRecoveryBody)
	got, err = PrepareChoreographyResult(t.Context(), proposal, file, client.maxResultBytes)
	require.NoError(t, err)
	require.Equal(t, int64(len(returnPayloadRecoveryBody)), got.PayloadBytes)
	require.NotEmpty(t, got.PayloadSHA256)
	payload, err := io.ReadAll(file)
	require.NoError(t, err)
	require.Equal(t, returnPayloadRecoveryBody, string(payload))
}

func TestChoreographyResultSubmissionSendsOnlyThePreparedPayload(t *testing.T) {
	client, transport := newReturnEvidenceClient(t)
	file := strings.NewReader(returnPayloadRecoveryBody)
	proposal, err := PrepareChoreographyResult(t.Context(), returnPayloadRecoveryProposal(client), file, client.maxResultBytes)
	require.NoError(t, err)
	client.client.Transport = returnPayloadRecoveryTransport{t: t}
	for _, test := range []struct {
		name    string
		file    io.ReadSeeker
		cause   error
		message string
	}{
		{name: "missing payload", message: returnResultRunMismatchError},
		{name: "changed length", file: strings.NewReader(returnPayloadRecoveryBody + returnPayloadRecoveryExtraByte),
			message: returnResultPayloadLengthChangedError},
		{name: "failed length check", file: &returnPayloadRecoveryFile{Reader: strings.NewReader(returnPayloadRecoveryBody), shouldFailEnd: true},
			message: returnResultPayloadLengthChangedError},
		{name: "failed rewind", file: &returnPayloadRecoveryFile{Reader: strings.NewReader(returnPayloadRecoveryBody), failRewind: returnPayloadRecoveryFirstRewind},
			cause: errReturnPayloadRecoveryFile, message: fmt.Errorf(returnResultRewindErrorFormat, errReturnPayloadRecoveryFile).Error()},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := client.SubmitResult(t.Context(), proposal, test.file)
			require.EqualError(t, err, test.message)
			if test.cause != nil {
				require.ErrorIs(t, err, test.cause)
			}
			require.Zero(t, got)
		})
	}

	client.client.Transport = returnPayloadRecoveryTransport{t: t, reply: transport}
	query, err := FormatResultReceiptQuery(proposal)
	require.NoError(t, err)
	exact := ChoreographyReceipt{ChoreographyRunBinding: query.ChoreographyRunBinding,
		Kind: query.Kind, Task: query.Task, Attempt: query.Attempt, Node: query.Node, Branch: query.Branch,
		ProposalID: query.ProposalID, ProposalDigest: query.ProposalDigest, OID: returnPayloadRecoveryReceiptOID, Accepted: true}
	transport.answer(t, client.signer, returnReplyKind, exact)
	got, err := client.SubmitResult(t.Context(), proposal, file)
	require.NoError(t, err)
	require.Equal(t, exact, got)
}
