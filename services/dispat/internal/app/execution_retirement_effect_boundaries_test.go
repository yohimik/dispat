// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func newRetirementEffectBoundary(t *testing.T) (deferredTagsErrorsRepo, retirementEffectQuery, execution.ChoreographyLocalOutcome) {
	t.Helper()
	f := deferredTagsErrorsFixture(t)
	f.rel.Pkg.Space = &model.Space{}
	task := execution.ChoreographyTaskSpec{Task: "core:record", Package: f.rel.Pkg.Name, Kind: "record", LocalAuthority: true}
	key := retirementPickupKey{task: task.Task, node: "first", attempt: 1}
	query := retirementEffectQuery{
		opened: &openedRetainedRelease{
			plan: &peerReleasePlan{app: f.app, plan: &plan.Plan{Releases: map[string]*plan.Release{
				f.rel.Pkg.Name: f.rel,
			}}},
			bootstrap: execution.RunBootstrap{
				ChoreographyRunBinding: execution.ChoreographyRunBinding{PlanDigest: "plan"},
				PinnedInputs:           execution.PinnedRunInputs{Repositories: []execution.AssignmentRepository{{}}},
			},
		},
		spec: task, claims: []retirementPickupKey{key},
		stopped: retirementLedger{
			claims: map[retirementPickupKey]execution.ChoreographyEvent{key: {TaskOID: "claim"}},
			final:  map[retirementPickupKey]execution.ChoreographyEvent{key: {Kind: execution.ChoreographyTerminal, Succeeded: true}},
		},
	}
	outcome := execution.ChoreographyLocalOutcome{ClaimOID: "claim", Succeeded: true,
		EffectEvidence: execution.ChoreographyLocalEffectEvidence{
			Operation: task.Kind, Package: task.Package, Version: f.rel.Next.String(),
			Tag: f.tag, PlanDigest: "plan", Attempt: key.attempt, RecordingMode: "local-only",
			TagObject: f.object, TagTarget: f.head,
		},
	}
	return f, query, outcome
}

func retirementEffectBoundaryOutcome(outcome execution.ChoreographyLocalOutcome) func(context.Context,
	execution.ChoreographyRunBinding, execution.ChoreographyEvent, execution.ChoreographyTaskSpec) (execution.ChoreographyLocalOutcome, error) {
	return func(context.Context, execution.ChoreographyRunBinding, execution.ChoreographyEvent,
		execution.ChoreographyTaskSpec) (execution.ChoreographyLocalOutcome, error) {
		return outcome, nil
	}
}

func TestCheckoutRetirementBoundaryRefusesDeficientNativeEvidence(t *testing.T) {
	f, query, baseline := newRetirementEffectBoundary(t)
	for _, test := range []struct {
		name, diagnostic string
		change           func(*execution.ChoreographyLocalOutcome)
	}{
		{name: "record blocked", diagnostic: retirementNativeRecordMissing, change: func(o *execution.ChoreographyLocalOutcome) {
			o.PackageOutcome = string(release.OutcomeRecordBlocked)
		}},
		{name: "different claim", diagnostic: retirementNativeIdentityMissing, change: func(o *execution.ChoreographyLocalOutcome) {
			o.ClaimOID = "other-claim"
		}},
		{name: "different recording mode", diagnostic: retirementNativeIdentityMissing, change: func(o *execution.ChoreographyLocalOutcome) {
			o.EffectEvidence.RecordingMode = "tag-push"
		}},
		{name: "different prepared target", diagnostic: retirementNativeRecordMissing, change: func(o *execution.ChoreographyLocalOutcome) {
			o.EffectEvidence.PreparedTarget = f.localOnly
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			outcome := baseline
			test.change(&outcome)
			query.readOutcome = retirementEffectBoundaryOutcome(outcome)
			_, err := f.app.verifyRetirementEffect(t.Context(), query)
			require.ErrorContains(t, err, test.diagnostic)
			require.ErrorContains(t, err, query.spec.Task)
			require.ErrorContains(t, err, f.tag)
		})
	}

	cause := errors.New("retained outcome signature did not verify")
	query.readOutcome = func(context.Context, execution.ChoreographyRunBinding, execution.ChoreographyEvent,
		execution.ChoreographyTaskSpec) (execution.ChoreographyLocalOutcome, error) {
		return execution.ChoreographyLocalOutcome{}, cause
	}
	_, err := f.app.verifyRetirementEffect(t.Context(), query)
	require.ErrorIs(t, err, cause)
	require.ErrorContains(t, err, query.spec.Task)

	f.rel.Pkg.GitHub = model.GitHubSpec{Enabled: true, Owner: "retained-owner", Repo: "retained-repo"}
	_, err = f.app.verifyRetirementEffect(t.Context(), query)
	require.ErrorContains(t, err, retirementNativeGitHub)
	require.ErrorContains(t, err, "retained-owner/retained-repo")
	require.ErrorContains(t, err, f.tag)
	f.rel.Pkg.GitHub = model.GitHubSpec{}
	query.opened.bootstrap.PinnedInputs.Repositories = nil
	query.readOutcome = retirementEffectBoundaryOutcome(baseline)
	_, err = f.app.verifyRetirementEffect(t.Context(), query)
	require.ErrorContains(t, err, "absent from pinned sources")
}

func TestCheckoutRetirementBoundaryRequiresTheDeferredTagIntentAndInventory(t *testing.T) {
	f, query, outcome := newRetirementEffectBoundary(t)
	enabled := true
	f.app.cfg.Commit = &public.CommitConfig{Enabled: &enabled}
	outcome.EffectEvidence.RecordingMode = releaseEffectDeferredFinalizeMode
	query.readOutcome = retirementEffectBoundaryOutcome(outcome)
	_, err := f.app.verifyRetirementEffect(t.Context(), query)
	require.ErrorContains(t, err, retirementNativeRecordMissing)
	query.identity.DeferredTags = map[string]firstRunDeferredTag{f.tag: {Tag: f.tag, Object: f.object, Target: f.head}}
	proof, err := f.app.verifyRetirementEffect(t.Context(), query)
	require.NoError(t, err)
	require.True(t, proof.Deferred)
	require.Equal(t, f.object, proof.Object)
	require.Equal(t, f.head, proof.Target)

	// A stale intent does not stand in for the successful native task
	// that must appear in this exact stopped feed.
	fixtureGit(t, f.app.root, "tag", "-d", f.tag)
	query.opened.retained.Carrier.Tasks = []execution.ChoreographyTaskSpec{query.spec}
	proofs, err := f.app.verifyRetirementEffects(t.Context(), query.identity, query.opened, retirementLedger{})
	require.ErrorContains(t, err, deferredTagOutcomeSetMismatchError)
	require.Empty(t, proofs)
}

func TestCheckoutRetirementBoundaryRequiresTheCapturedPushDestination(t *testing.T) {
	f, query, _ := newRetirementEffectBoundary(t)
	f.app.cfg.Commit = &public.CommitConfig{Push: true}
	query.claims = nil
	query.identity.Run = "old-run"
	_, err := f.app.verifyRetirementEffect(t.Context(), query)
	require.ErrorContains(t, err, retirementNativeIdentityMissing)
	require.ErrorContains(t, err, query.spec.Task)
	query.identity.PreparedLocks = map[string]release.PreparedLockIdentity{"": {
		Run: query.identity.Run, Remote: filepath.Join(t.TempDir(), "missing-destination"),
	}}
	_, err = f.app.verifyRetirementEffect(t.Context(), query)
	require.ErrorContains(t, err, retirementNativeTagReadFailed)
	require.ErrorContains(t, err, "missing-destination")
	require.ErrorContains(t, err, f.tag)
}

func TestCheckoutRetirementBoundaryChecksPinnedFirstNodeFramesAndImportedHooks(t *testing.T) {
	f, query, _ := newRetirementEffectBoundary(t)
	f.app.workspace = &config.Workspace{Repositories: []config.Repository{
		{Name: "source", Config: &config.File{Run: &public.RunConfig{BeforePush: []string{"before pushing"}}}},
	}}
	require.ErrorContains(t, verifyRetirementLocalPolicy(query.opened, query.stopped), "source")
	f.app.workspace = nil
	for _, test := range []struct {
		kind  string
		space *model.Space
	}{
		{kind: "beforeAll", space: &model.Space{BeforeAllScript: []string{"package hook"}}},
		{kind: "sign", space: &model.Space{PostSignScript: []string{"sign hook"}}},
		{kind: "syncLock", space: &model.Space{AutoVersion: &model.AutoVersion{SyncLock: []string{"sync lock script"}}}},
		{kind: "announce", space: &model.Space{BeforeAnnounceScript: []string{"announcement hook"}}},
		{kind: "stage", space: &model.Space{}},
	} {
		t.Run(test.kind, func(t *testing.T) {
			spec := execution.ChoreographyTaskSpec{Task: "core:" + test.kind, Kind: test.kind, Package: f.rel.Pkg.Name, ExecutorOwned: true}
			query.opened.retained.Carrier.Tasks = []execution.ChoreographyTaskSpec{spec}
			f.rel.Pkg.Space = test.space
			stopped := retirementLedger{claims: map[retirementPickupKey]execution.ChoreographyEvent{
				{task: spec.Task, node: "first", attempt: 1}: {},
			}}
			require.ErrorContains(t, verifyRetirementLocalPolicy(query.opened, stopped), spec.Task)
			require.ErrorContains(t, verifyRetirementLocalPolicy(query.opened, stopped), "cannot prove first-node quiescence")
		})
	}
}
