//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/ccme"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	retainedEvidencePackage = "core"
	retainedEvidenceVersion = "1.2.3"
	retainedEvidenceAttempt = 1
	retainedEvidenceNode    = "first"
)

type retainedEffectFixture struct {
	retainedRecoveryFixture
	binding execution.ChoreographyRunBinding
	spec    execution.ChoreographyTaskSpec
	rel     *plan.Release
	claim   string
}

func newRetainedEffectFixture(t *testing.T) retainedEffectFixture {
	t.Helper()
	f := newRetainedRecoveryFixture(t)
	version, err := ccme.ParseVersion(retainedEvidenceVersion)
	require.NoError(t, err)
	rel := &plan.Release{Pkg: &model.Package{Name: retainedEvidencePackage}, Next: version}
	spec := execution.ChoreographyTaskSpec{Task: "core:publish", Package: rel.Pkg.Name,
		Kind: execution.KindPublish, LocalAuthority: true}
	binding := execution.ChoreographyRunBinding{Run: f.initial.Run, Generation: reconcileRecoveryGeneration,
		PlanDigest: reconcileRecoveryPlan, GraphDigest: reconcileRecoveryGraph}
	return retainedEffectFixture{retainedRecoveryFixture: f, binding: binding, spec: spec,
		rel: rel, claim: recordGit(t, f.root, "rev-parse", "HEAD")}
}

func (f retainedEffectFixture) event(t *testing.T, spec execution.ChoreographyTaskSpec, evidence execution.ChoreographyLocalEffectEvidence, packageOutcome string) execution.ChoreographyEvent {
	t.Helper()
	digest, err := execution.DigestChoreographyLocalEffect(evidence)
	require.NoError(t, err)
	const (
		kind   = execution.MessageKind("choreography-local-outcome")
		folder = "dispat"
	)
	succeeded := evidence.Observation == "succeeded"
	outcome := execution.ChoreographyLocalOutcome{ChoreographyRunBinding: f.binding, Task: spec.Task,
		Node: retainedEvidenceNode, ClaimOID: f.claim, Succeeded: succeeded, PackageOutcome: packageOutcome,
		EffectEvidence: evidence, EffectDigest: digest}
	document, err := json.Marshal(outcome)
	require.NoError(t, err)
	oid, err := f.app.git.WriteTransportMessage(t.Context(), gitx.TransportMessage{Kind: string(kind), Folder: folder,
		Document: document, Signature: f.signer.Sign(kind, document), Parents: []string{f.claim}})
	require.NoError(t, err)
	return execution.ChoreographyEvent{Kind: execution.ChoreographyTerminal, Task: spec.Task, TaskOID: oid,
		PriorTaskOID: f.claim, Node: outcome.Node, Attempt: evidence.Attempt, Package: spec.Package,
		Succeeded: succeeded, PackageOutcome: packageOutcome}
}

func (f retainedEffectFixture) evidence(mode string) execution.ChoreographyLocalEffectEvidence {
	return execution.ChoreographyLocalEffectEvidence{Operation: f.spec.Kind, Package: f.spec.Package,
		Version: f.rel.Next.String(), Tag: f.rel.TagName(), Attempt: retainedEvidenceAttempt,
		PlanDigest: f.binding.PlanDigest, RecordingMode: mode, Observation: "succeeded"}
}

func (f retainedEffectFixture) options(private *App) retainedReleaseEffectOptions {
	return retainedReleaseEffectOptions{Identity: f.initial, Binding: f.binding, Mailbox: f.mailbox,
		Repositories: []execution.AssignmentRepository{{Path: "."}}, Tasks: []execution.ChoreographyTaskSpec{f.spec},
		Plan: &peerReleasePlan{app: private, plan: &plan.Plan{Releases: map[string]*plan.Release{f.spec.Package: f.rel}}}}
}

func TestRetainedReleaseEffectsRequireExactLocalTagTargetAndSignedRecord(t *testing.T) {
	f := newRetainedEffectFixture(t)
	tag := f.rel.TagName()
	fixtureGit(t, f.root, "tag", "-a", "-m", "local release", tag, f.claim)
	local := f.evidence(retainedRunLocalRecordingModeName)
	local.TagObject, local.TagTarget = recordGit(t, f.root, "rev-parse", "refs/tags/"+tag), f.claim
	prior := recordGit(t, f.root, "rev-parse", "HEAD^")

	for _, row := range []struct {
		name string
		want string
		edit func(*execution.ChoreographyLocalEffectEvidence)
	}{
		{name: "exact local tag"},
		{name: "retained object has a different peeled target", want: fmt.Sprintf(retainedReleaseLocalTargetMismatchErrorFormat, tag), edit: func(e *execution.ChoreographyLocalEffectEvidence) { e.TagTarget = prior }},
		{name: "signed tag version differs from the release plan", want: fmt.Sprintf(retainedReleaseEffectPlanMismatchErrorFormat, f.spec.Task), edit: func(e *execution.ChoreographyLocalEffectEvidence) { e.Version = "9.0.0" }},
		{name: "tag-push evidence cannot satisfy local recording", want: "recording mode", edit: func(e *execution.ChoreographyLocalEffectEvidence) { e.RecordingMode = choreographyTagPushModeName }},
		{name: "failed effect requires no native tag", edit: func(e *execution.ChoreographyLocalEffectEvidence) {
			e.Observation, e.TagObject, e.TagTarget = "failed", "", ""
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			options := f.options(f.cold())
			evidence := local
			if row.edit != nil {
				row.edit(&evidence)
			}
			options.Events = []execution.ChoreographyEvent{f.event(t, f.spec, evidence, "")}
			err := f.app.verifyRetainedReleaseEffects(t.Context(), options)
			if row.want == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, row.want)
			}
		})
	}

	options := f.options(f.cold())
	exact := f.event(t, f.spec, local, "")
	options.Events = []execution.ChoreographyEvent{{Kind: execution.ChoreographyTerminal, Task: "core:build"}, exact}
	require.NoError(t, f.app.verifyRetainedReleaseEffects(t.Context(), options))
	options.Events = []execution.ChoreographyEvent{exact, exact}
	require.EqualError(t, f.app.verifyRetainedReleaseEffects(t.Context(), options),
		fmt.Sprintf(retainedReleaseDuplicateEffectErrorFormat, f.spec.Task))
	copy := exact
	copy.PriorTaskOID = prior
	options.Events = []execution.ChoreographyEvent{copy}
	require.ErrorContains(t, f.app.verifyRetainedReleaseEffects(t.Context(), options), "is not authentic")
	options.Events = []execution.ChoreographyEvent{exact}
	wrongRoot := newTestApp(filepath.Join(t.TempDir(), "missing-checkout"), f.settings, f.app.log)
	require.ErrorIs(t, wrongRoot.verifyRetainedReleaseEffects(t.Context(), options), fs.ErrNotExist)
	options.Plan.app.workspace = &config.Workspace{ControlRoot: f.root}
	require.EqualError(t, f.app.verifyRetainedReleaseEffects(t.Context(), options),
		fmt.Sprintf(choreographyMissingEffectRepositoryErrorFormat, f.rel.Pkg.Repository))
	options.Plan.app.workspace = nil

	fixtureGit(t, f.root, "tag", "-d", tag)
	tree := recordGit(t, f.root, "rev-parse", "HEAD^{tree}")
	fixtureGit(t, f.root, "tag", "-a", "-m", "tag names a tree", tag, tree)
	local.TagObject = recordGit(t, f.root, "rev-parse", "refs/tags/"+tag)
	options.Events = []execution.ChoreographyEvent{f.event(t, f.spec, local, "")}
	require.ErrorContains(t, f.app.verifyRetainedReleaseEffects(t.Context(), options), "retained local tag target")
}

func TestRetainedReleaseDeferredAndPushedEvidenceUsesOnlyTheJournaledIdentity(t *testing.T) {
	f := newRetainedEffectFixture(t)
	tag := f.rel.TagName()
	fixtureGit(t, f.root, "tag", "-a", "-m", "release record", tag, f.claim)
	tagObject := recordGit(t, f.root, "rev-parse", "refs/tags/"+tag)
	fixtureGit(t, f.root, "push", f.remote, "refs/tags/"+tag)
	commitEnabled := true
	private := newTestApp(f.root, &config.File{Commit: &config.CommitConfig{Enabled: &commitEnabled}}, f.app.log)
	options := f.options(private)
	evidence := f.evidence(releaseEffectDeferredFinalizeMode)
	options.Events = []execution.ChoreographyEvent{f.event(t, f.spec, evidence, "")}
	require.EqualError(t, f.app.verifyRetainedReleaseEffects(t.Context(), options),
		fmt.Sprintf(retainedReleaseDeferredTagReceiptMismatchErrorFormat, tag))
	options.Identity.DeferredTags = map[string]firstRunDeferredTag{tag: {Tag: tag, Object: tagObject, Target: f.claim}}
	require.NoError(t, f.app.verifyRetainedReleaseEffects(t.Context(), options))
	second := f.spec
	second.Task, second.Kind = "core:record", retainedRunRecordStageName
	evidence.Operation = second.Kind
	options.Tasks = append(options.Tasks, second)
	options.Events = append(options.Events, f.event(t, second, evidence, ""))
	require.EqualError(t, f.app.verifyRetainedReleaseEffects(t.Context(), options),
		fmt.Sprintf(retainedReleaseDuplicateDeferredTagErrorFormat, tag))

	private = newTestApp(f.root, &config.File{Commit: &config.CommitConfig{Push: true}}, f.app.log)
	options = f.options(private)
	pushed := f.evidence(choreographyTagPushModeName)
	pushed.ReceiptObject, pushed.ReceiptCommit = tagObject, f.claim
	options.Events = []execution.ChoreographyEvent{f.event(t, f.spec, pushed, "")}
	require.EqualError(t, f.app.verifyRetainedReleaseEffects(t.Context(), options),
		fmt.Sprintf(retainedReleaseDestinationMissingErrorFormat, f.spec.Task))
	options.Identity.PreparedLocks = map[string]release.PreparedLockIdentity{"": {Remote: f.remote, Run: f.binding.Run}}
	require.NoError(t, f.app.verifyRetainedReleaseEffects(t.Context(), options),
		"without a separate tag target, the native tag must peel to the exact receipt commit")
}
