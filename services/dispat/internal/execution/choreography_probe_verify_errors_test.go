// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestProbeVerifyErrorsReadsOnlyPinnedProbes reads one signed probe per
// row that breaks one rule of the retained probe binding.
func TestProbeVerifyErrorsReadsOnlyPinnedProbes(t *testing.T) {
	fixture := newBootstrapErrorsFixture(t)
	mailbox := fixture.mailbox.mailbox
	bootstrap := fixture.bootstrap()
	document, err := json.Marshal(bootstrap)
	require.NoError(t, err)
	bootstrapOID, err := mailbox.commitMessage(t.Context(), choreographyBootstrapKind, document, []string{fixture.snapshot}, nil)
	require.NoError(t, err)
	probe := func() Assignment {
		inputs := bootstrap.PinnedInputs
		return Assignment{Header: Header{Protocol: ChoreographyProtocolVersion, Kind: KindProbe, Run: bootstrap.Run,
			Generation: bootstrap.Generation, PlanDigest: bootstrap.PlanDigest, Node: "peer", Branch: "probe"},
			GraphDigest: bootstrap.GraphDigest, BootstrapOID: bootstrapOID, PinnedInputs: &inputs,
			DistributionMode: bootstrap.Mode, ReturnEndpoint: bootstrap.ReturnEndpoint, ReturnCertSHA256: bootstrap.ReturnCertSHA256}
	}
	rows := []struct {
		name    string
		kind    MessageKind
		mutate  func(*Assignment)
		parents func(Assignment) []string
		reason  RejectReason
	}{
		{name: "another kind", kind: choreographyLedgerKind, reason: ReasonChain},
		{name: "repeated snapshot", kind: MessageAssignment, reason: ReasonChain, mutate: func(a *Assignment) {
			a.PinnedInputs.Repositories = append(a.PinnedInputs.Repositories, a.PinnedInputs.Repositories[0])
		}},
		{name: "parents differ", kind: MessageAssignment, reason: ReasonChain,
			parents: func(Assignment) []string { return []string{bootstrapOID} }},
		{name: "another graph than the bootstrap", kind: MessageAssignment, reason: ReasonChain,
			mutate: func(a *Assignment) { a.GraphDigest = "other-graph" }},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			signed := probe()
			signed.PinnedInputs.Repositories = append([]AssignmentRepository{}, signed.PinnedInputs.Repositories...)
			if row.mutate != nil {
				row.mutate(&signed)
			}
			parents := []string{fixture.snapshot, bootstrapOID}
			if row.parents != nil {
				parents = row.parents(signed)
			}
			data, err := json.Marshal(signed)
			require.NoError(t, err)
			oid, err := mailbox.commitMessage(t.Context(), row.kind, data, parents, nil)
			require.NoError(t, err)
			read, _, err := mailbox.ReadVerifiedPinnedProbe(t.Context(), oid, bootstrapErrorsLimitBytes, bootstrapErrorsLimitBytes)
			var rejection *Rejection
			require.ErrorAs(t, err, &rejection)
			require.Equal(t, row.reason, rejection.Reason)
			require.Nil(t, read)
		})
	}
	_, _, err = mailbox.ReadVerifiedPinnedProbe(t.Context(), "", bootstrapErrorsLimitBytes, bootstrapErrorsLimitBytes)
	require.EqualError(t, err, choreographyPinnedProbeIncompleteReadError)
	_, _, err = mailbox.ReadVerifiedPinnedProbe(t.Context(), blockedVerifyErrorsMissingOID, bootstrapErrorsLimitBytes, bootstrapErrorsLimitBytes)
	require.Error(t, err, "an absent probe cannot be read")

	signed := probe()
	data, err := json.Marshal(signed)
	require.NoError(t, err)
	oid, err := mailbox.commitMessage(t.Context(), MessageAssignment, data, []string{fixture.snapshot, bootstrapOID}, nil)
	require.NoError(t, err)
	read, readBootstrap, err := mailbox.ReadVerifiedPinnedProbe(t.Context(), oid, bootstrapErrorsLimitBytes, bootstrapErrorsLimitBytes)
	require.NoError(t, err, "the unmodified probe is read")
	require.Equal(t, bootstrap.Run, readBootstrap.Run)
	require.Equal(t, KindProbe, read.Kind)
}
