// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	mailboxErrorsSourceA      = "source-a"
	mailboxErrorsSourceB      = "source-b"
	mailboxErrorsBootstrap    = "bootstrap"
	mailboxErrorsReservation  = "reservation"
	mailboxErrorsOtherSecret  = "another-secret"
	mailboxErrorsMaxBytes     = 1 << 20
	mailboxErrorsBranchPrefix = "dispat/exact-"
)

func TestMailboxErrorsPinnedProbeNeedsExactCarriers(t *testing.T) {
	fixture := newMailboxFixture(t)
	probe := func(bootstrap string, snapshots ...string) *Assignment {
		repositories := make([]AssignmentRepository, len(snapshots))
		for index, snapshot := range snapshots {
			repositories[index] = AssignmentRepository{Snapshot: snapshot}
		}
		return &Assignment{Header: Header{Kind: KindProbe}, BootstrapOID: bootstrap,
			PinnedInputs: &PinnedRunInputs{Repositories: repositories}}
	}
	tests := []struct {
		name    string
		message *Assignment
		parents []string
		want    string
	}{
		{name: "no message", parents: []string{mailboxErrorsSourceA}, want: choreographyMailboxProbeNeedsCarriersError},
		{name: "no parents", message: probe("", mailboxErrorsSourceA), want: choreographyMailboxProbeNeedsCarriersError},
		{name: "repeated snapshot", message: probe("", mailboxErrorsSourceA, mailboxErrorsSourceA),
			parents: []string{mailboxErrorsSourceA}, want: choreographyMailboxRepeatedProbeCarrierError},
		{name: "bootstrap is a snapshot", message: probe(mailboxErrorsSourceA, mailboxErrorsSourceA),
			parents: []string{mailboxErrorsSourceA}, want: choreographyMailboxBootstrapDuplicateError},
		{name: "carrier count", message: probe("", mailboxErrorsSourceA),
			parents: []string{mailboxErrorsSourceA, mailboxErrorsSourceB}, want: choreographyMailboxCarrierSetMismatchError},
		{name: "source order", message: probe("", mailboxErrorsSourceA, mailboxErrorsSourceB),
			parents: []string{mailboxErrorsSourceB, mailboxErrorsSourceA}, want: choreographyMailboxSourceParentOrderError},
		{name: "bootstrap order", message: probe(mailboxErrorsBootstrap, mailboxErrorsSourceA),
			parents: []string{mailboxErrorsSourceA, mailboxErrorsSourceB}, want: choreographyMailboxBootstrapParentOrderError},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			oid, err := fixture.mailbox.PreparePinnedProbe(t.Context(), test.message, test.parents)
			require.ErrorContains(t, err, test.want)
			require.Empty(t, oid)
		})
	}
}

func TestMailboxErrorsAssignmentOnReservationNeedsDistinctCarriers(t *testing.T) {
	fixture := newMailboxFixture(t)
	tests := []struct {
		name        string
		message     *Assignment
		reservation string
		want        string
	}{
		{name: "no message", reservation: mailboxErrorsReservation, want: "assignment and reservation are required"},
		{name: "no reservation", message: &Assignment{}, want: "assignment and reservation are required"},
		{name: "repository without a snapshot", message: &Assignment{Repositories: []AssignmentRepository{{}}},
			reservation: mailboxErrorsReservation, want: "a repository has no snapshot"},
		{name: "carrier is the reservation", message: &Assignment{Repositories: []AssignmentRepository{
			{Snapshot: mailboxErrorsReservation}}}, reservation: mailboxErrorsReservation,
			want: "a carrier duplicates the reservation"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			oid, err := fixture.mailbox.PrepareAssignmentOnReservation(t.Context(), test.message, test.reservation)
			require.ErrorContains(t, err, test.want)
			require.Empty(t, oid)
		})
	}
}

func TestMailboxErrorsExactObservationIsBounded(t *testing.T) {
	fixture := newMailboxFixture(t)
	heads, err := fixture.mailbox.ObserveManyExact(t.Context(), nil)
	require.NoError(t, err)
	require.Empty(t, heads)
	tooMany := make([]string, gitx.MaxTransportBatch+1)
	for index := range tooMany {
		tooMany[index] = mailboxErrorsBranchPrefix + FormatRunID()
	}
	_, err = fixture.mailbox.ObserveManyExact(t.Context(), tooMany)
	require.ErrorIs(t, err, gitx.ErrTransportLimit)
	real := fixture.mailbox.remote
	fixture.mailbox.remote = &choreographyGitErrorsTransport{transportx: real,
		failing: choreographyGitErrorsListing, calls: make(map[string]int)}
	defer func() { fixture.mailbox.remote = real }()
	_, err = fixture.mailbox.ObserveManyExact(t.Context(), tooMany[:1])
	require.ErrorIs(t, err, choreographyGitErrorsRemoteCause)
}

func TestMailboxErrorsCarriedAssignmentMustBeSigned(t *testing.T) {
	fixture := newMailboxFixture(t)
	ctx := t.Context()
	other, err := NewSigner(mailboxErrorsOtherSecret)
	require.NoError(t, err)
	plumbing := gitx.NewPlumbing(fixture.git)
	parent := plumbing.CommitTree(ctx, plumbing.MakeTree(ctx, nil), nil, "assignment-parent")
	require.NoError(t, plumbing.Err())
	message := func(signer *Signer, kind MessageKind, document string, parents ...string) string {
		oid, err := formatMessageCommit(ctx, fixture.git, signer, kind, []byte(document), parents, nil)
		require.NoError(t, err)
		return oid
	}
	tests := []struct {
		name   string
		oid    string
		reason RejectReason
	}{
		{name: "signed by another key", oid: message(other, MessageAssignment, `{}`, parent), reason: ReasonSignature},
		{name: "no object", oid: message(fixture.signer, MessageAssignment, `[1]`, parent), reason: ReasonUnreadable},
		{name: "repository without a snapshot", oid: message(fixture.signer, MessageAssignment,
			`{"repositories":[{}]}`, parent), reason: ReasonChain},
		{name: "first parent is no message", oid: message(fixture.signer, MessageAssignment, `{}`, parent),
			reason: ReasonChain},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			view, err := fixture.mailbox.OpenCarriedAssignment(ctx, test.oid, mailboxErrorsMaxBytes)
			var rejection *Rejection
			require.True(t, errors.As(err, &rejection), "%v", err)
			require.Equal(t, test.reason, rejection.Reason)
			require.Nil(t, view)
		})
	}
}
