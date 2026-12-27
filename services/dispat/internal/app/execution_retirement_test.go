// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	public "github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

type retirementLedgerFixture struct {
	head execution.ChoreographyEventCursor
	page execution.ChoreographyEventPage
}

func (f retirementLedgerFixture) LedgerHead(context.Context) (execution.ChoreographyEventCursor, error) {
	return f.head, nil
}

func (f retirementLedgerFixture) ReadEvents(context.Context, execution.ChoreographyEventCursor, int) (execution.ChoreographyEventPage, error) {
	return f.page, nil
}

func TestCheckoutRetirementRequiresAnUnsealedStableSignedStop(t *testing.T) {
	stop := execution.ChoreographyEvent{Kind: execution.ChoreographyRunStopping, LedgerOID: "stop"}
	cases := []struct {
		name   string
		events []execution.ChoreographyEvent
		moved  bool
		want   string
	}{
		{name: "missing stop", want: "no signed run-stopping fence"},
		{name: "sealed", events: []execution.ChoreographyEvent{stop, {Kind: execution.ChoreographyRunSealed}}, want: "already has a signed run seal"},
		{name: "admission after stop", events: []execution.ChoreographyEvent{stop, {Kind: execution.ChoreographyClaimAccepted}}, want: "accepted claim follows"},
		{name: "head moved", events: []execution.ChoreographyEvent{stop}, moved: true, want: "ledger head changed"},
		{name: "stable stop", events: []execution.ChoreographyEvent{stop}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			head := execution.ChoreographyEventCursor{OID: "head", Sequence: uint64(len(tc.events))}
			page := execution.ChoreographyEventPage{Head: head, Cursor: head, Events: tc.events}
			if tc.moved {
				page.Head.OID = "new head"
			}
			stopped, err := readRetirementLedger(t.Context(), retirementLedgerFixture{head: head, page: page}, "old-run")
			if tc.want != "" {
				require.ErrorContains(t, err, tc.want)
			} else {
				require.NoError(t, err)
				require.Equal(t, "stop", stopped.stop)
				require.Equal(t, head, stopped.head)
			}
		})
	}
}

type retirementPickupVerification func(execution.ChoreographyAttemptFinalityProof) error

func (f retirementPickupVerification) VerifyAttemptFinality(_ context.Context, proof execution.ChoreographyAttemptFinalityProof) error {
	return f(proof)
}

func TestCheckoutRetirementProvesEachAcceptedPickupIndependently(t *testing.T) {
	old := retirementPickupKey{task: "pkg:build", node: "old-node", pickup: "old-pickup", attempt: 1}
	next := retirementPickupKey{task: old.task, node: "new-node", pickup: "new-pickup", attempt: 2}
	stopped := retirementLedger{
		claims: map[retirementPickupKey]execution.ChoreographyEvent{
			old:  {LedgerOID: "01", TaskOID: "old-claim", AssignmentOID: "old-assignment"},
			next: {LedgerOID: "02", TaskOID: "new-claim", AssignmentOID: "new-assignment"},
		},
		final: map[retirementPickupKey]execution.ChoreographyEvent{
			next: {LedgerOID: "new-final", ResultReceiptOID: "new-result"},
		},
	}
	proofs, err := verifyRetirementPickups(t.Context(), nil, stopped, retirementPickupVerification(func(execution.ChoreographyAttemptFinalityProof) error {
		t.Fatal("the predecessor was not settled by the successor")
		return nil
	}))
	require.ErrorContains(t, err, old.pickup)
	require.Empty(t, proofs)

	stopped.final[old] = execution.ChoreographyEvent{LedgerOID: "old-final", ResultReceiptOID: "old-ack"}
	verify := retirementPickupVerification(func(proof execution.ChoreographyAttemptFinalityProof) error {
		switch proof.ClaimOID {
		case "old-claim":
			require.Equal(t, "old-assignment", proof.AssignmentOID)
			require.Equal(t, "old-ack", proof.ReceiptOID)
		case "new-claim":
			require.Equal(t, "new-assignment", proof.AssignmentOID)
			require.Equal(t, "new-result", proof.ReceiptOID)
		default:
			return fmt.Errorf("unexpected claim %q", proof.ClaimOID)
		}
		return nil
	})
	proofs, err = verifyRetirementPickups(t.Context(), nil, stopped, verify)
	require.NoError(t, err)
	require.Equal(t, []retirementPickupProof{
		{Claim: "old-claim", Receipt: "old-ack", Final: "old-final"},
		{Claim: "new-claim", Receipt: "new-result", Final: "new-final"},
	}, proofs)

	_, err = verifyRetirementPickups(t.Context(), nil, stopped, retirementPickupVerification(func(execution.ChoreographyAttemptFinalityProof) error {
		return fmt.Errorf("mismatched signed receipt")
	}))
	require.ErrorContains(t, err, "mismatched signed receipt")
}

func TestCheckoutRetirementNativeAbsenceRequiresNoAcceptedClaim(t *testing.T) {
	fixture := deferredTagsErrorsFixture(t)
	fixture.rel.Pkg.Space = &model.Space{}
	task := execution.ChoreographyTaskSpec{Task: "core:record", Package: fixture.rel.Pkg.Name, Kind: "record", LocalAuthority: true}
	other := retirementPickupKey{task: task.Task, node: "first", attempt: 2}
	key := retirementPickupKey{task: task.Task, node: "first", attempt: 1}
	query := retirementEffectQuery{
		opened: &openedRetainedRelease{
			plan: &peerReleasePlan{app: fixture.app, plan: &plan.Plan{Releases: map[string]*plan.Release{
				fixture.rel.Pkg.Name: fixture.rel,
			}}},
			bootstrap: execution.RunBootstrap{PinnedInputs: execution.PinnedRunInputs{
				Repositories: []execution.AssignmentRepository{{}},
			}},
		},
		spec: task,
		stopped: retirementLedger{
			claims: make(map[retirementPickupKey]execution.ChoreographyEvent),
			final:  make(map[retirementPickupKey]execution.ChoreographyEvent),
		},
	}
	_, err := fixture.app.verifyRetirementEffect(t.Context(), query)
	require.ErrorContains(t, err, retirementNativeUnexpectedTag)
	fixtureGit(t, fixture.app.root, "tag", "-d", fixture.tag)
	proof, err := fixture.app.verifyRetirementEffect(t.Context(), query)
	require.NoError(t, err)
	require.Empty(t, proof.Claim)
	require.Equal(t, fixture.tag, proof.Tag)

	query.claims = []retirementPickupKey{key}
	query.stopped.claims[key] = execution.ChoreographyEvent{TaskOID: "claim"}
	_, err = fixture.app.verifyRetirementEffect(t.Context(), query)
	require.ErrorContains(t, err, retirementNativeUnsettled)
	require.ErrorContains(t, err, fixture.tag)
	query.stopped.final[key] = execution.ChoreographyEvent{Kind: execution.ChoreographyTerminal}
	_, err = fixture.app.verifyRetirementEffect(t.Context(), query)
	require.ErrorContains(t, err, retirementNativeFailed)
	fixture.rel.Pkg.Space.PublishScript = []string{"an opaque publisher"}
	_, err = fixture.app.verifyRetirementEffect(t.Context(), query)
	require.ErrorContains(t, err, retirementNativeOpaque)
	require.ErrorContains(t, err, task.Task)
	require.ErrorContains(t, err, "publisher of core")
	query.claims = append(query.claims, other)
	_, err = fixture.app.verifyRetirementEffect(t.Context(), query)
	require.ErrorContains(t, err, retirementNativeAmbiguous)
}

func TestCheckoutRetirementNativeSuccessRequiresTheExactRecord(t *testing.T) {
	fixture := deferredTagsErrorsFixture(t)
	fixture.rel.Pkg.Space = &model.Space{}
	task := execution.ChoreographyTaskSpec{Task: "core:record", Package: fixture.rel.Pkg.Name, Kind: "record", LocalAuthority: true}
	key := retirementPickupKey{task: task.Task, node: "first", attempt: 1}
	query := retirementEffectQuery{
		opened: &openedRetainedRelease{
			plan: &peerReleasePlan{app: fixture.app, plan: &plan.Plan{Releases: map[string]*plan.Release{
				fixture.rel.Pkg.Name: fixture.rel,
			}}},
			bootstrap: execution.RunBootstrap{PinnedInputs: execution.PinnedRunInputs{
				Repositories: []execution.AssignmentRepository{{}},
			}},
		},
		spec: task, claims: []retirementPickupKey{key},
		stopped: retirementLedger{
			claims: map[retirementPickupKey]execution.ChoreographyEvent{key: {TaskOID: "claim"}},
			final: map[retirementPickupKey]execution.ChoreographyEvent{
				key: {Kind: execution.ChoreographyTerminal, Succeeded: true},
			},
		},
	}
	evidence := execution.ChoreographyLocalEffectEvidence{
		Operation: task.Kind, Package: task.Package, Version: fixture.rel.Next.String(),
		Tag: fixture.tag, Attempt: key.attempt, RecordingMode: "local-only",
		TagObject: fixture.object, TagTarget: fixture.head,
	}
	outcome := execution.ChoreographyLocalOutcome{ClaimOID: "claim", Succeeded: true, EffectEvidence: evidence}
	query.readOutcome = func(context.Context, execution.ChoreographyRunBinding, execution.ChoreographyEvent,
		execution.ChoreographyTaskSpec) (execution.ChoreographyLocalOutcome, error) {
		return outcome, nil
	}
	proof, err := fixture.app.verifyRetirementEffect(t.Context(), query)
	require.NoError(t, err)
	require.Equal(t, fixture.object, proof.Object)
	require.Equal(t, fixture.head, proof.Target)

	outcome.EffectEvidence.TagObject = ""
	_, err = fixture.app.verifyRetirementEffect(t.Context(), query)
	require.ErrorContains(t, err, retirementNativeRecordMissing)
	outcome.EffectEvidence.TagObject = fixture.unpushed
	_, err = fixture.app.verifyRetirementEffect(t.Context(), query)
	require.ErrorContains(t, err, retirementNativeTagChanged)
	outcome.EffectEvidence.TagObject, outcome.EffectEvidence.TagTarget = fixture.object, fixture.localOnly
	_, err = fixture.app.verifyRetirementEffect(t.Context(), query)
	require.ErrorContains(t, err, retirementNativeTagChanged)

	outcome.EffectEvidence = evidence
	fixture.rel.Pkg.Space.PublishScript = []string{"an opaque publisher"}
	_, err = fixture.app.verifyRetirementEffect(t.Context(), query)
	require.ErrorContains(t, err, retirementNativeOpaque)
}

func TestCheckoutRetirementRefusesUntrackedFirstNodeWork(t *testing.T) {
	fixture := deferredTagsErrorsFixture(t)
	fixture.rel.Pkg.Space = &model.Space{}
	opened := &openedRetainedRelease{
		plan: &peerReleasePlan{app: fixture.app, plan: &plan.Plan{Releases: map[string]*plan.Release{
			fixture.rel.Pkg.Name: fixture.rel,
		}}},
	}
	stopped := retirementLedger{claims: make(map[retirementPickupKey]execution.ChoreographyEvent)}
	require.NoError(t, verifyRetirementLocalPolicy(opened, stopped))
	fixture.app.cfg.Run = &public.RunConfig{BeforeAll: []string{"global"}}
	require.ErrorContains(t, verifyRetirementLocalPolicy(opened, stopped), "entry repository")
	fixture.app.cfg.Run = nil
	fixture.rel.Pkg.Space.OnFailScript = []string{"outcome"}
	require.ErrorContains(t, verifyRetirementLocalPolicy(opened, stopped), fixture.rel.Pkg.Name)
	fixture.rel.Pkg.Space.OnFailScript = nil
	fixture.rel.Pkg.Space.BeforeVersionScript = []string{"version hook"}
	opened.retained.Carrier.Tasks = []execution.ChoreographyTaskSpec{
		{Task: "core:version", Package: fixture.rel.Pkg.Name, Kind: "version", ExecutorOwned: true},
	}
	require.NoError(t, verifyRetirementLocalPolicy(opened, stopped), "unclaimed frame did not run")
	stopped.claims[retirementPickupKey{task: "core:version", node: "first", attempt: 1}] = execution.ChoreographyEvent{}
	require.ErrorContains(t, verifyRetirementLocalPolicy(opened, stopped), "core:version")
}

func TestCheckoutRetirementBindsEachSlotToItsOriginalClaimOrProvisionalBlock(t *testing.T) {
	binding := execution.ChoreographyRunBinding{Run: "old", Generation: "generation"}
	identity := firstRunIdentity{Run: binding.Run, BootstrapOID: "bootstrap", LedgerRootOID: "ledger"}
	first := execution.ChoreographyRuntimeNode{Name: "first", AuthorityID: "original-authority"}
	lease := execution.NodeSlotLease{ID: "lease", Intent: execution.NodeSlotIntent{Run: binding.Run,
		Task: "core:record", Attempt: 1, NativeRecovery: &execution.NodeSlotNativeRecoveryLocator{
			Binding: binding, BootstrapOID: identity.BootstrapOID, LedgerRootOID: identity.LedgerRootOID,
			CanonicalEndpoint: "file:///old", Node: first.Name,
		}}}
	key := retirementPickupKey{task: lease.Intent.Task, node: first.Name, attempt: lease.Intent.Attempt}
	q := retirementSlotQuery{
		identity: identity,
		opened: &openedRetainedRelease{bootstrap: execution.RunBootstrap{
			ChoreographyRunBinding: binding, CoordinationEndpoint: lease.Intent.NativeRecovery.CanonicalEndpoint,
		}},
		stopped: retirementLedger{
			claims: map[retirementPickupKey]execution.ChoreographyEvent{
				key: {TaskOID: "claim", LeaseIntentID: lease.ID, CapacityAuthorityID: first.AuthorityID},
			},
			final:     map[retirementPickupKey]execution.ChoreographyEvent{key: {TaskOID: "final"}},
			slotFinal: make(map[string]execution.ChoreographyEvent),
		},
	}
	claim, err := retirementSlotClaim(q, first, lease, "final")
	require.NoError(t, err)
	require.Equal(t, "claim", claim)
	_, err = retirementSlotClaim(q, first, lease, "other lease finality")
	require.ErrorContains(t, err, lease.Intent.Task)
	replaced := first
	replaced.AuthorityID = "another authority"
	_, err = retirementSlotClaim(q, replaced, lease, "final")
	require.ErrorContains(t, err, "another accepted claim")
	lease.Intent.NativeRecovery.LedgerRootOID = "other-ledger"
	_, err = retirementSlotClaim(q, first, lease, "final")
	require.ErrorContains(t, err, "another run, ledger, or node")

	lease.Intent.NativeRecovery.LedgerRootOID = identity.LedgerRootOID
	delete(q.stopped.claims, key)
	_, err = retirementSlotClaim(q, first, lease, "final")
	require.ErrorContains(t, err, "another accepted claim")
	q.stopped.slotFinal["blocked"] = execution.ChoreographyEvent{Kind: execution.ChoreographyBlocked,
		Task: lease.Intent.Task, Attempt: lease.Intent.Attempt}
	claim, err = retirementSlotClaim(q, first, lease, "blocked")
	require.NoError(t, err)
	require.Empty(t, claim)
}
