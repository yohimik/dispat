// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

func TestChoreographyResultPersistenceRefusesDamagedEvidenceAndAcceptsExactRetry(t *testing.T) {
	fixture, persist, binding, spec := newChoreographyLedgerFixture(t)
	claim := choreographyGitErrorsClaim(t, persist, spec)
	acceptedClaim, err := persist.PersistClaim(t.Context(), claim)
	require.NoError(t, err)
	require.True(t, acceptedClaim.Accepted)
	claimedHead, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)

	worker := fixture.second(t)
	foreignSigner, err := NewSigner("different result signer")
	require.NoError(t, err)
	result := Result{Header: Header{Protocol: ChoreographyProtocolVersion, Kind: spec.Kind,
		Run: binding.Run, Generation: binding.Generation, PlanDigest: binding.PlanDigest,
		Task: spec.Task, Attempt: claim.Attempt, Node: claim.Node, Branch: spec.Branch},
		Assignment: acceptedClaim.OID, Status: StatusSucceeded}
	prepare := func(t *testing.T, signer *Signer, kind MessageKind, document any) (ChoreographyResultProposal, *os.File) {
		t.Helper()
		encoded, err := json.Marshal(document)
		require.NoError(t, err)
		oid, err := formatMessageCommit(t.Context(), worker.git, signer, kind, encoded, nil, nil)
		require.NoError(t, err)
		pack, err := os.Create(filepath.Join(t.TempDir(), "result.pack"))
		require.NoError(t, err)
		t.Cleanup(func() { _ = pack.Close() })
		require.NoError(t, worker.git.ExportCommitPack(t.Context(), oid, pack))
		proposal, err := PrepareChoreographyResult(t.Context(), ChoreographyResultProposal{
			ChoreographyRunBinding: binding, Task: spec.Task, Attempt: claim.Attempt,
			Node: claim.Node, Branch: spec.Branch, ClaimOID: acceptedClaim.OID,
			InputsDigest: claim.InputsDigest, ProposalID: "result-return", ResultDigest: oid,
		}, pack, persist.opts.MaxPackBytes)
		require.NoError(t, err)
		return proposal, pack
	}
	exact, payload := prepare(t, worker.signer, MessageResult, result)
	wrongClaim := result
	wrongClaim.Assignment = spec.ReservationOID
	undeclaredOutputs := result
	undeclaredOutputs.Outputs = &OutputManifest{}
	checkUnchanged := func(t *testing.T, receipt ChoreographyReceipt) {
		t.Helper()
		require.Zero(t, receipt)
		require.Equal(t, acceptedClaim.OID, remoteChoreographyOID(t, fixture, spec.Branch))
		require.Equal(t, claimedHead.OID, remoteChoreographyOID(t, fixture, persist.opts.Ledger.Branch))
	}

	for _, test := range []struct {
		name      string
		signer    *Signer
		kind      MessageKind
		document  any
		change    func(*testing.T, *os.File) *os.File
		want      string
		cause     error
		rejection RejectReason
	}{
		{name: "missing pack", change: func(_ *testing.T, _ *os.File) *os.File {
			return nil
		}, want: choreographyGitResultPackIsMissingError},
		{name: "closed pack", change: func(t *testing.T, pack *os.File) *os.File {
			require.NoError(t, pack.Close())
			return pack
		}, cause: os.ErrClosed},
		{name: "bytes changed without changing length", change: func(t *testing.T, pack *os.File) *os.File {
			_, err := pack.WriteAt([]byte("X"), 0)
			require.NoError(t, err)
			return pack
		}, want: choreographyResultPackMismatchError},
		{name: "wrong message kind", kind: MessageAck, document: result,
			want: choreographyGitImportedResultIsNotASignedResultCommitError},
		{name: "foreign signer", signer: foreignSigner, rejection: ReasonSignature},
		{name: "invalid result JSON", document: []string{"result"}, want: "cannot unmarshal"},
		{name: "answers a different claim", document: wrongClaim, want: choreographyGitImportedResultAnswersAnotherClaimError},
		{name: "reports undeclared output", document: undeclaredOutputs, want: choreographyResultProofUndeclaredOutputError},
	} {
		t.Run(test.name, func(t *testing.T) {
			signer, kind, document := test.signer, test.kind, test.document
			if signer == nil {
				signer = worker.signer
			}
			if kind == "" {
				kind = MessageResult
			}
			if document == nil {
				document = result
			}
			proposal, pack := prepare(t, signer, kind, document)
			if test.change != nil {
				pack = test.change(t, pack)
			}
			refused, err := persist.PersistResult(t.Context(), proposal, pack)
			require.Error(t, err)
			switch {
			case test.cause != nil:
				require.ErrorIs(t, err, test.cause)
			case test.rejection != "":
				require.Equal(t, test.rejection, RejectionReason(err))
			default:
				require.ErrorContains(t, err, test.want)
			}
			checkUnchanged(t, refused)
		})
	}

	t.Run("result verifier refuses exact pack", func(t *testing.T) {
		denied := errors.New("result verification refused")
		verify := persist.opts.VerifyResult
		t.Cleanup(func() { persist.opts.VerifyResult = verify })
		persist.opts.VerifyResult = func(context.Context, ChoreographyResultProposal, Result, *gitx.LocalGitx) error {
			return denied
		}
		refused, err := persist.PersistResult(t.Context(), exact, payload)
		require.ErrorIs(t, err, denied)
		checkUnchanged(t, refused)
	})

	t.Run("remote refuses the atomic task and ledger update", func(t *testing.T) {
		hook := filepath.Join(fixture.endpoint, "hooks", "pre-receive")
		require.NoError(t, os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o700))
		t.Cleanup(func() { require.NoError(t, os.Remove(hook)) })
		refused, err := persist.PersistResult(t.Context(), exact, payload)
		require.ErrorIs(t, err, gitx.ErrRemoteRefused)
		checkUnchanged(t, refused)
		query, err := FormatResultReceiptQuery(exact)
		require.NoError(t, err)
		receipt, found, err := persist.LookupReceipt(t.Context(), query)
		require.NoError(t, err)
		require.False(t, found)
		require.Zero(t, receipt)
	})

	accepted, err := persist.PersistResult(t.Context(), exact, payload)
	require.NoError(t, err)
	require.True(t, accepted.Accepted)
	require.Equal(t, accepted.OID, remoteChoreographyOID(t, fixture, spec.Branch))
	query, err := FormatResultReceiptQuery(exact)
	require.NoError(t, err)
	receipt, found, err := persist.LookupReceipt(t.Context(), query)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, accepted, receipt)
}
