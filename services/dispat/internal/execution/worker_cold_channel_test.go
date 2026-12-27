// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func TestWorkerColdChannelRequiresExactSignedAssignmentAndBootstrap(t *testing.T) {
	ctx := t.Context()
	fixture := newCompiledStageRecoveryFixture(t, KindBuild)
	_, claim := fixture.acceptClaim(t)
	canonical := fixture.mailbox
	const documentLimit = 1 << 20
	view, err := canonical.mailbox.OpenCarriedAssignment(ctx, claim.AssignmentOID, documentLimit)
	require.NoError(t, err)
	signed := view.Assignment
	signedTip := ChainTip{Branch: signed.Branch, OID: claim.AssignmentOID}
	bootstrap, err := canonical.mailbox.ReadChoreographyBootstrap(ctx, signed.BootstrapOID, documentLimit, documentLimit)
	require.NoError(t, err)

	wrongBootstrap := signed
	wrongBootstrap.BootstrapOID = fixture.provider.ReservationOID
	reservationHeader := signed.Header
	reservationHeader.Node = ""
	reservationHeader.IssuedAt = time.Unix(1, 0).UTC().Format(time.RFC3339)
	wrongReservation, err := canonical.mailbox.PrepareChoreographyReservation(ctx, &Reservation{
		Header: reservationHeader, BootstrapOID: wrongBootstrap.BootstrapOID,
		MaxAttempts: 1})
	require.NoError(t, err)
	wrongAssignment, err := canonical.mailbox.PrepareAssignmentOnReservation(ctx, &wrongBootstrap, wrongReservation)
	require.NoError(t, err)

	for _, tc := range []struct {
		name, reason string
		alter        func(*Worker, *ChainTip, *Assignment)
	}{
		{"missing run signer", workerRuntimeTaskAuthorityError, func(w *Worker, _ *ChainTip, _ *Assignment) { w.ReturnSigner = nil }},
		{"unverifiable carrier store", workerRuntimeTaskReaderError, func(w *Worker, _ *ChainTip, _ *Assignment) { w.Mailbox = &fakeMailbox{} }},
		{"missing assignment object", strings.Split(workerRuntimeTaskCarrierErrorFormat, ": %w")[0], func(_ *Worker, tip *ChainTip, _ *Assignment) { tip.OID = strings.Repeat("d", 40) }},
		{"substituted task weight", workerRuntimeTaskCarrierError, func(_ *Worker, _ *ChainTip, a *Assignment) { a.Weight++ }},
		{"commit is not a bootstrap", "authenticating retained task bootstrap", func(_ *Worker, tip *ChainTip, a *Assignment) {
			*a, tip.OID = wrongBootstrap, wrongAssignment
		}},
		{"different node mailbox endpoint", workerRuntimeTaskReturnIdentity, func(w *Worker, _ *ChainTip, _ *Assignment) { w.Endpoint = "file:///unknown-mailbox" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			worker := &Worker{Node: signed.Node, Endpoint: canonical.endpoint, Mailbox: canonical.mailbox,
				ReturnSigner: canonical.signer, Report: NodeReport{Limits: TransferLimits{
					MaxManifestBytes: documentLimit, MaxPackBytes: documentLimit}}, Log: zerolog.Nop()}
			t.Cleanup(worker.closeReturnChannels)
			assignment, tip := signed, signedTip
			tc.alter(worker, &tip, &assignment)
			channel, err := worker.returnChannelForTask(ctx, tip, assignment)
			require.ErrorContains(t, err, tc.reason)
			require.Nil(t, channel)
			require.Empty(t, worker.returnChannels)

			worker.ReturnSigner, worker.Mailbox = canonical.signer, canonical.mailbox
			worker.Report.Limits.MaxPackBytes, worker.Endpoint = documentLimit, canonical.endpoint
			channel, err = worker.returnChannelForTask(ctx, signedTip, signed)
			require.NoError(t, err)
			require.Equal(t, bootstrap.ChoreographyRunBinding, channel.binding)
			require.Equal(t, signed.BootstrapOID, channel.bootstrapOID)
			require.Equal(t, bootstrap.ReturnEndpoint, channel.endpoint)
			require.Equal(t, bootstrap.ReturnCertSHA256, channel.certSHA256)
			cached, err := worker.returnChannelForTask(ctx, signedTip, signed)
			require.NoError(t, err)
			require.Same(t, channel, cached)
			foreign, err := worker.prepareReturnChannel(channel.binding, bootstrap.ReturnEndpoint, strings.Repeat("a", 64))
			require.ErrorContains(t, err, workerRuntimeReturnIdentityError)
			require.Nil(t, foreign)
			require.Same(t, channel, worker.returnChannels[signed.Run])
		})
	}
}
