//go:build !tinygo && !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	boxkeys "golang.org/x/crypto/nacl/box"
)

type coordinatorBoundaryChain struct {
	Chainx
	bondedChainx
	t               *testing.T
	id              string
	status          string
	paid            [32]byte
	fault           error
	fail            string
	step            string
	announcement    string
	calls           []string
	disputeEvidence [32]byte
}

func (c *coordinatorBoundaryChain) call(id, name string) error {
	c.t.Helper()
	require.Equal(c.t, c.id, id)
	c.calls = append(c.calls, name)
	if c.fail == name {
		return c.fault
	}
	return nil
}

func (c *coordinatorBoundaryChain) AnnounceInputs(_ context.Context, id, location string) error {
	c.announcement = location
	return c.call(id, "announce")
}

func (c *coordinatorBoundaryChain) Advance(_ context.Context, id string) (string, error) {
	return c.step, c.call(id, "advance")
}

func (c *coordinatorBoundaryChain) Settlement(_ context.Context, id string) (string, [32]byte, error) {
	return c.status, c.paid, c.call(id, "settlement")
}

func (c *coordinatorBoundaryChain) IsAcceptable(_ context.Context, id string, digest [32]byte) (bool, error) {
	c.t.Helper()
	require.Equal(c.t, c.paid, digest)
	return true, c.call(id, "acceptable")
}

func (c *coordinatorBoundaryChain) Accept(_ context.Context, id string, digest [32]byte) error {
	c.t.Helper()
	require.Equal(c.t, c.paid, digest)
	return c.call(id, "accept")
}

func (c *coordinatorBoundaryChain) ForgetOpened(_ context.Context, id string) error {
	return c.call(id, "forget")
}

func (c *coordinatorBoundaryChain) Dispute(ctx context.Context, id, wallet string, evidence [32]byte) error {
	c.t.Helper()
	require.NoError(c.t, ctx.Err(), "finalization outlives the interrupted transfer")
	require.Equal(c.t, "test/worker", wallet)
	c.disputeEvidence = evidence
	return c.call(id, "dispute")
}

func TestCoordinatorDoesNotPayWhenEscalatingDisagreement(t *testing.T) {
	for _, tc := range []struct {
		name, status, step, fail, message string
		calls                             []string
	}{
		{
			name: "announcement fails but escalation is canonical", status: jobStatusOpen, step: "escalate", fail: "announce",
			message: "bonded offer not announced", calls: []string{"announce", "settlement", "advance"},
		},
		{
			name: "the miners already opened the case", status: jobStatusDisputed,
			message: "a disagreeing bonded job is with the jury", calls: []string{"announce", "settlement"},
		},
		{
			name: "unconfirmed escalation during shutdown", status: jobStatusOpen, fail: "advance",
			calls: []string{"announce", "settlement", "advance"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			job := Work{ID: "test/slice", JobID: memoryMiningJob, Terms: Offer{IsBonded: true}}
			chain := &coordinatorBoundaryChain{t: t, id: job.JobID, status: tc.status, step: tc.step,
				fail: tc.fail, fault: errors.New("chain fixture dropped this call")}
			var logs bytes.Buffer
			r := &round{job: job, chain: chain, log: zerolog.New(&logs)}
			ctx := t.Context()
			if tc.fail == "advance" {
				cancelled, cancel := context.WithCancel(ctx)
				cancel()
				ctx = cancelled
			}
			require.EqualError(t, r.escalate(ctx), disagreedBondedError)
			location, err := offerLocation(job)
			require.NoError(t, err)
			require.Equal(t, location, chain.announcement)
			require.Equal(t, tc.calls, chain.calls)
			if tc.message != "" {
				require.Contains(t, logs.String(), tc.message)
			}
		})
	}
}

func TestCoordinatorKeepsPaymentAndDeliveryFailuresSeparate(t *testing.T) {
	fault := errors.New("chain returned no observation")
	digest := [32]byte{0x41}
	for _, tc := range []struct {
		fail, state string
		wantCalls   []string
	}{
		{fail: "settlement", state: jobStatusOpen, wantCalls: []string{"settlement"}},
		{fail: "acceptable", state: jobStatusOpen, wantCalls: []string{"settlement", "acceptable"}},
		{fail: "accept", state: jobStatusOpen, wantCalls: []string{"settlement", "acceptable", "accept"}},
		{fail: "forget", state: jobStatusAccepted, wantCalls: []string{"settlement", "forget"}},
	} {
		t.Run(tc.fail, func(t *testing.T) {
			job := Work{ID: "test/slice", JobID: memoryMiningJob}
			chain := &coordinatorBoundaryChain{t: t, id: job.JobID, status: tc.state, paid: digest, fail: tc.fail, fault: fault}
			var logs bytes.Buffer
			r := &round{job: job, chain: chain, log: zerolog.New(&logs)}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			err := r.awaitPayment(ctx, digest)
			switch tc.fail {
			case "accept":
				require.ErrorIs(t, err, context.Canceled)
				require.Contains(t, logs.String(), "Sonic acceptance not confirmed")
			case "forget":
				require.NoError(t, err, "an unreadable journal cannot undo canonical acceptance")
				require.Contains(t, logs.String(), "settled Sonic job not removed")
			default:
				require.ErrorIs(t, err, fault)
			}
			require.Equal(t, tc.wantCalls, chain.calls)
		})
	}
}

func TestCoordinatorCannotInstallUnreadablePaidArtifacts(t *testing.T) {
	job := Work{ID: "test/slice", JobID: memoryMiningJob}
	chain := &coordinatorBoundaryChain{t: t, id: job.JobID, fail: "dispute", fault: errors.New("dispute was not confirmed")}
	var logs bytes.Buffer
	r := &round{mailbox: &mailbox{}, job: job, chain: chain, log: zerolog.New(&logs)}
	a := assignment{oid: "test/assignment", wallet: "test/worker"}
	got, evidence, err := r.delivered(t.Context(), a, "slice/outcome/assignment", "invalid-object-id", [32]byte{0x41})
	require.EqualError(t, err, invalidExecutionObjectError)
	require.Equal(t, outcome{}, got)
	require.Equal(t, sha256.Sum256(nil), evidence)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.EqualError(t, r.undelivered(ctx, []disputed{{assignment: a, evidence: evidence}}, nil), undeliveredArtifactsError)
	require.Equal(t, evidence, chain.disputeEvidence)
	require.Equal(t, []string{"dispute"}, chain.calls)
	require.Contains(t, logs.String(), a.oid)
	require.Contains(t, logs.String(), "Sonic dispute not recorded")
}

func TestCoordinatorInstallsOnlyTheAuthorizedPaidArtifacts(t *testing.T) {
	project, _ := localMailbox(t)
	worker := roundPeer(t)
	stranger := roundPeer(t)
	public, secret, err := boxkeys.GenerateKey(rand.Reader)
	require.NoError(t, err)
	job := Work{ID: nonce(), JobID: memoryMiningJob, Recipient: *public, Outputs: []string{"result.txt"}}
	r := &round{mailbox: project, advert: "test/offer", job: job, secret: secret}
	expected := outcome{Offer: r.advert, Approval: "first", Success: true,
		Artifacts: artifactList{{Path: job.Outputs[0], Data: []byte("paid result")}}}
	digest, err := expected.digest(job)
	require.NoError(t, err)
	for _, tc := range []struct {
		name       string
		want       string
		signer     *mailbox
		mutate     func(*outcome)
		ciphertext []byte
	}{
		{name: "authorized result", signer: worker},
		{name: "different signer", signer: stranger, want: badSignature},
		{name: "unreadable encryption", signer: worker, ciphertext: []byte("junk"), want: unauthenticatedArtifactsError},
		{name: "missing output", signer: worker, mutate: func(o *outcome) { o.Artifacts = nil }, want: omittedOutputRootError},
		{name: "wrong approval", signer: worker, mutate: func(o *outcome) { o.Approval = "second" }, want: badSignature},
		{name: "wrong output bytes", signer: worker, mutate: func(o *outcome) {
			o.Artifacts = artifactList{{Path: job.Outputs[0], Data: []byte("other result")}}
		}, want: badSignature},
	} {
		t.Run(tc.name, func(t *testing.T) {
			given := expected
			if tc.mutate != nil {
				tc.mutate(&given)
			}
			ciphertext := tc.ciphertext
			if ciphertext == nil {
				var err error
				ciphertext, err = given.seal(*public)
				require.NoError(t, err)
			}
			ref := job.ID + "/outcome/" + nonce()
			id, err := tc.signer.publish(t.Context(), project.artifacts, ref, ciphertext)
			require.NoError(t, err)
			got, evidence, err := r.delivered(t.Context(), assignment{key: worker.identity(), oid: "first"}, ref, id, digest)
			require.Equal(t, sha256.Sum256(ciphertext), evidence)
			if tc.want == "" {
				require.NoError(t, err)
				require.Equal(t, expected, got)
			} else {
				require.EqualError(t, err, tc.want)
				require.Equal(t, outcome{}, got)
			}
		})
	}
}
