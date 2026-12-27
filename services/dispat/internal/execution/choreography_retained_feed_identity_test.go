// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

type retainedFeedIdentityFault struct {
	transportx
	ledger    string
	listings  int
	at        int
	advertise string
	listErr   error
	fetchErr  error
}

func (tr *retainedFeedIdentityFault) ListRemoteHeads(ctx context.Context, endpoint, pattern string) ([]gitx.RemoteHead, error) {
	if pattern == "refs/heads/"+tr.ledger {
		tr.listings++
		if tr.listings == tr.at {
			switch {
			case tr.listErr != nil:
				return nil, tr.listErr
			case tr.advertise != "":
				return []gitx.RemoteHead{{Name: tr.ledger, OID: tr.advertise}}, nil
			}
		}
	}
	return tr.transportx.ListRemoteHeads(ctx, endpoint, pattern)
}

func (tr *retainedFeedIdentityFault) FetchRefs(ctx context.Context, endpoint string, branches []string) error {
	if tr.fetchErr != nil && tr.listings == tr.at && len(branches) == 1 && branches[0] == tr.ledger {
		return tr.fetchErr
	}
	return tr.transportx.FetchRefs(ctx, endpoint, branches)
}

func TestRetainedFeedRejectsInconsistentLedgerAfterVerifyingTheTaskInventory(t *testing.T) {
	f, writer, binding, spec := newChoreographyLedgerFixture(t)
	ctx := t.Context()
	head, err := writer.LedgerHead(ctx)
	require.NoError(t, err)
	options := func(m *GitMailbox) RetainedChoreographyFeedOptions {
		return RetainedChoreographyFeedOptions{Mailbox: m, Binding: binding, BootstrapOID: writer.opts.BootstrapOID,
			MaxDocumentBytes: returnReplyLimit, MaxTagBytes: writer.opts.MaxPackBytes}
	}
	ledger := writer.opts.Ledger
	control := f.second(t)
	counter := &retainedFeedIdentityFault{transportx: control.mailbox.remote, ledger: ledger.Branch}
	control.mailbox.remote = counter
	exact, err := ReadRetainedChoreographyIdentity(ctx, options(control.mailbox))
	require.NoError(t, err)
	require.NotZero(t, counter.listings)
	lastIdentityListing := counter.listings
	require.Equal(t, writer.opts.InitializationCompleteOID, exact.InitializationCompleteOID)

	readFailure := errors.New("retained ledger could not be listed")
	fetchFailure := errors.New("could not fetch the latest ledger tip")
	for _, test := range []struct {
		name              string
		advertise         string
		listErr, fetchErr error
		want              string
	}{
		{name: "final listing is unavailable", listErr: readFailure},
		{name: "final fetch is unavailable", fetchErr: fetchFailure},
		{name: "advertised tip is a graph commit", advertise: writer.opts.GraphRootOID, want: "not on the raw first-parent chain"},
		{name: "advertised tip predates initialization", advertise: ledger.OID, want: retainedFeedInitializationErrorMessage},
	} {
		t.Run(test.name, func(t *testing.T) {
			peer := f.second(t)
			real := peer.mailbox.remote
			peer.mailbox.remote = &retainedFeedIdentityFault{transportx: real, ledger: ledger.Branch, at: lastIdentityListing,
				advertise: test.advertise, listErr: test.listErr, fetchErr: test.fetchErr}
			got, err := ReadRetainedChoreographyIdentity(t.Context(), options(peer.mailbox))
			switch {
			case test.listErr != nil:
				require.ErrorIs(t, err, test.listErr)
			case test.fetchErr != nil:
				require.ErrorIs(t, err, test.fetchErr)
			default:
				require.ErrorContains(t, err, test.want)
			}
			require.Zero(t, got)

			peer.mailbox.remote = real
			feed, err := OpenRetainedChoreographyFeed(t.Context(), options(peer.mailbox))
			require.NoError(t, err)
			now, err := feed.Head(t.Context())
			require.NoError(t, err)
			require.Equal(t, head, now)
		})
	}

	peer := f.second(t)
	real := peer.mailbox.remote
	peer.mailbox.remote = &retainedFeedIdentityFault{transportx: real, ledger: ledger.Branch,
		at: lastIdentityListing + 1, listErr: readFailure}
	feed, err := OpenRetainedChoreographyFeed(ctx, options(peer.mailbox))
	require.ErrorIs(t, err, readFailure, "successful graph verification cannot hide a failed replay")
	require.Nil(t, feed)
	peer.mailbox.remote = real
	feed, err = OpenRetainedChoreographyFeed(ctx, options(peer.mailbox))
	require.NoError(t, err)

	stopping, err := writer.StopClaims(ctx)
	require.NoError(t, err)
	peer.mailbox.remote = &retainedFeedIdentityFault{transportx: real, ledger: ledger.Branch, at: 1, listErr: readFailure}
	sequence, found, err := feed.SequenceForOID(ctx, stopping.OID)
	require.ErrorIs(t, err, readFailure)
	require.False(t, found)
	require.Zero(t, sequence)
	peer.mailbox.remote = real
	sequence, found, err = feed.SequenceForOID(ctx, stopping.OID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, stopping.Sequence, sequence)
	require.Equal(t, spec.ReservationOID, remoteChoreographyOID(t, f, spec.Branch))
}

func TestRetainedFeedVerifiesBootstrapEndpointAndReadOnlyBoundary(t *testing.T) {
	f, writer, binding, spec := newChoreographyLedgerFixture(t)
	ctx := t.Context()
	options := RetainedChoreographyFeedOptions{Binding: binding, BootstrapOID: writer.opts.BootstrapOID,
		MaxDocumentBytes: returnReplyLimit, MaxTagBytes: writer.opts.MaxPackBytes}
	peer := f.second(t)
	// The same repository reached under another pathname is not the
	// endpoint exact bootstrap evidence names.
	peer.mailbox.endpoint = f.endpoint + "/."
	options.Mailbox = peer.mailbox
	got, err := ReadRetainedChoreographyIdentity(ctx, options)
	require.EqualError(t, err, retainedFeedBootstrapMismatchError)
	require.Zero(t, got)
	peer.mailbox.endpoint = f.endpoint
	feed, err := OpenRetainedChoreographyFeed(ctx, options)
	require.NoError(t, err)
	head, err := feed.Head(ctx)
	require.NoError(t, err)
	_, err = feed.reader.StopClaims(ctx)
	require.EqualError(t, err, retainedFeedReadOnlyErrorMessage)
	require.Equal(t, head.OID, remoteChoreographyOID(t, f, writer.opts.Ledger.Branch))
	require.Equal(t, spec.ReservationOID, remoteChoreographyOID(t, f, spec.Branch))
}

func TestRetainedCleanupWaitsForReadableSealedLedger(t *testing.T) {
	f, writer, binding, spec := newChoreographyLedgerFixture(t)
	ctx := t.Context()
	_, err := writer.StopClaims(ctx)
	require.NoError(t, err)
	seal, err := writer.SealRun(ctx, true)
	require.NoError(t, err)

	cold := f.second(t)
	opts := RetainedChoreographyFeedOptions{Mailbox: cold.mailbox, Binding: binding, BootstrapOID: writer.opts.BootstrapOID,
		MaxDocumentBytes: returnReplyLimit, MaxTagBytes: writer.opts.MaxPackBytes}
	blocked := errors.New("retained ledger unavailable")
	real := cold.mailbox.remote
	cold.mailbox.remote = &cleanupExactListingFailure{transportx: real, branch: writer.opts.Ledger.Branch, err: blocked}
	identity, err := ReadRetainedChoreographyIdentity(ctx, opts)
	require.ErrorIs(t, err, blocked)
	require.Zero(t, identity)
	cold.mailbox.remote = real

	bounded := opts
	bounded.MaxDocumentBytes = 1
	identity, err = ReadRetainedChoreographyIdentity(ctx, bounded)
	require.Equal(t, ReasonOversize, RejectionReason(err), "%v", err)
	require.Zero(t, identity)

	feed, err := OpenRetainedChoreographyFeed(ctx, opts)
	require.NoError(t, err)
	page, err := feed.ReadEvents(ctx, ChoreographyEventCursor{Sequence: seal.Sequence}, 1)
	require.EqualError(t, err, choreographyLedgerCursorInvalidErr)
	require.Zero(t, page)
	cold.mailbox.remote = &cleanupExactListingFailure{transportx: real, branch: writer.opts.Ledger.Branch, err: blocked}
	leases, err := feed.reader.CanonicalTaskLeases(ctx)
	require.ErrorIs(t, err, blocked)
	require.Nil(t, leases)
	completed, err := feed.reader.AbortedSealOfCompletedRun(ctx)
	require.ErrorIs(t, err, blocked)
	require.False(t, completed)
	cold.mailbox.remote = real

	leases, err = feed.reader.CanonicalTaskLeases(ctx)
	require.NoError(t, err)
	require.Equal(t, []gitx.BranchLease{{Branch: spec.Branch, ExpectedOld: spec.ReservationOID}}, leases)
	head, err := feed.Head(ctx)
	require.NoError(t, err)
	require.Equal(t, seal, head)
	require.Equal(t, spec.ReservationOID, remoteChoreographyOID(t, f, spec.Branch))
}
