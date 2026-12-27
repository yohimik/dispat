// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNativeOutcomePersistenceAndColdFinalityRequireTheExactEffect(t *testing.T) {
	f, persist, binding, spec := newChoreographyLedgerFixture(t, ChoreographyTaskSpec{
		Task: "api:publish", Package: "api", Kind: KindPublish, ExecutorOwned: true, LocalAuthority: true,
		EligibleNodes: []string{"node-a"},
	})
	ctx := t.Context()
	options := choreographyFixtureBrokerOptions(persist)
	options.OutcomePolicy = preparedBrokerPolicy{}
	broker, err := RecoverFirstNodeBroker(ctx, options)
	require.NoError(t, err)
	inputs, _, err := broker.ExpectedInputIdentity(spec.Task)
	require.NoError(t, err)
	claim := choreographyGitErrorsClaim(t, persist, spec)
	claim.InputsDigest = inputs
	accepted, err := broker.AcceptClaim(ctx, claim)
	require.NoError(t, err)
	require.True(t, accepted.Accepted)
	evidence := ChoreographyLocalEffectEvidence{Operation: KindPublish, Package: spec.Package,
		Version: "1.2.3", Tag: "api@1.2.3", Attempt: 1, PlanDigest: binding.PlanDigest,
		RecordingMode: "command-only", Observation: "succeeded"}
	digest, err := DigestChoreographyLocalEffect(evidence)
	require.NoError(t, err)
	outcome := ChoreographyLocalOutcome{ChoreographyRunBinding: binding, Task: spec.Task,
		Node: claim.Node, ClaimOID: accepted.OID, Succeeded: true,
		EffectEvidence: evidence, EffectDigest: digest}
	for _, test := range []struct {
		name, want string
		change     func(*ChoreographyLocalOutcome)
	}{
		{name: "publication belongs to another run", want: choreographyGitInvalidLocalAuthorityOutcomeError,
			change: func(o *ChoreographyLocalOutcome) { o.Run = FormatRunID() }},
		{name: "digest names another observation", want: "effect digest",
			change: func(o *ChoreographyLocalOutcome) { o.EffectEvidence.Tag = "api@9.0.0" }},
		{name: "claim observes success but package says failed", want: choreographyGitDeadPackageOutcomeRequiresFailedTaskError,
			change: func(o *ChoreographyLocalOutcome) { o.PackageOutcome = "failed" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			stale := outcome
			test.change(&stale)
			oid, err := persist.PersistLocalOutcome(t.Context(), stale)
			require.ErrorContains(t, err, test.want)
			require.Empty(t, oid)
			require.Equal(t, accepted.Cursor.OID, remoteChoreographyOID(t, f, persist.opts.Ledger.Branch))
			require.Equal(t, accepted.OID, remoteChoreographyOID(t, f, spec.Branch))
		})
	}

	oid, err := persist.PersistLocalOutcome(ctx, outcome)
	require.NoError(t, err)
	page, err := persist.ReadEvents(ctx, accepted.Cursor, 1)
	require.NoError(t, err)
	require.Len(t, page.Events, 1)
	term := page.Events[0]
	require.Equal(t, ChoreographyTerminal, term.Kind)
	require.Equal(t, oid, term.TaskOID)
	require.Equal(t, oid, remoteChoreographyOID(t, f, spec.Branch))
	locator := NodeSlotNativeRecoveryLocator{Binding: binding,
		CanonicalEndpoint: f.endpoint, BootstrapOID: persist.opts.BootstrapOID, LedgerRootOID: persist.opts.Ledger.OID,
		TaskBranch: spec.Branch, ReservationOID: spec.ReservationOID, Kind: spec.Kind, Node: claim.Node}
	cold := coldNativeFinalityFeed(t, f, persist.opts)
	wrongOwner := locator
	wrongOwner.Node = "other-node"
	require.Equal(t, ReasonChain, RejectionReason(cold.VerifyNativeTaskFinality(ctx, spec.Task, wrongOwner, term)))
	wrongRoot := locator
	wrongRoot.ReservationOID = persist.opts.BootstrapOID
	require.Equal(t, ReasonChain, RejectionReason(cold.VerifyNativeTaskFinality(ctx, spec.Task, wrongRoot, term)))
	bounded := *cold
	bounded.maxDocumentBytes = 1
	require.Equal(t, ReasonOversize, RejectionReason(bounded.VerifyNativeTaskFinality(ctx, spec.Task, locator, term)))
	require.NoError(t, cold.VerifyNativeTaskFinality(ctx, spec.Task, locator, term))
	check, err := cold.reader.opts.Mailbox.ReadChoreographyLocalOutcome(ctx, binding, term, spec)
	require.NoError(t, err)
	require.Equal(t, outcome, check)
}
