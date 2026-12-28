//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/model"
)

const (
	retirementInventoryRecordTaskName        = "core:record"
	retirementInventoryCreateTagCommand      = "tag"
	retirementInventoryAnnotatedTagFlag      = "-a"
	retirementInventoryTagMessageFlag        = "-m"
	retirementInventoryTagMessage            = "signed native outcome fixture"
	retirementInventoryTagRefPrefix          = "refs/tags/"
	retirementInventoryEmptyPackageOutcome   = ""
	retirementInventoryExplicitCommitEnabled = true
	retirementInventoryExpectedProofCount    = 1
)

func TestCheckoutRetirementRefusesTwoSignedNativeEffectsForOneDeferredTag(t *testing.T) {
	f := newRetainedEffectFixture(t)
	f.rel.Pkg.Space = &model.Space{}
	tag := f.rel.TagName()
	fixtureGit(t, f.root, retirementInventoryCreateTagCommand, retirementInventoryAnnotatedTagFlag,
		retirementInventoryTagMessageFlag, retirementInventoryTagMessage, tag, f.claim)
	object := recordGit(t, f.root, retirementReadRefCommand, retirementInventoryTagRefPrefix+tag)
	commitEnabled := retirementInventoryExplicitCommitEnabled
	private := newTestApp(f.root, &config.File{Commit: &config.CommitConfig{Enabled: &commitEnabled}}, f.app.log)
	options := f.options(private)
	options.Identity.DeferredTags = map[string]firstRunDeferredTag{tag: {Tag: tag, Object: object, Target: f.claim}}
	opened := openedRetainedRelease{
		bootstrap: execution.RunBootstrap{
			ChoreographyRunBinding: f.binding, PinnedInputs: execution.PinnedRunInputs{Repositories: options.Repositories},
		},
		mailbox: f.mailbox,
		plan:    options.Plan,
	}
	stopped := retirementLedger{
		claims: make(map[retirementPickupKey]execution.ChoreographyEvent),
		final:  make(map[retirementPickupKey]execution.ChoreographyEvent),
	}
	addEffect := func(spec execution.ChoreographyTaskSpec) {
		evidence := f.evidence(releaseEffectDeferredFinalizeMode)
		evidence.Operation, evidence.TagObject, evidence.TagTarget = spec.Kind, object, f.claim
		terminal := f.event(t, spec, evidence, retirementInventoryEmptyPackageOutcome)
		key := retirementPickupKey{task: spec.Task, node: terminal.Node, attempt: terminal.Attempt}
		stopped.claims[key] = execution.ChoreographyEvent{TaskOID: terminal.PriorTaskOID}
		stopped.final[key] = terminal
		opened.retained.Carrier.Tasks = append(opened.retained.Carrier.Tasks, spec)
	}
	addEffect(f.spec)
	proofs, err := f.app.verifyRetirementEffects(t.Context(), options.Identity, &opened, stopped)
	require.NoError(t, err)
	require.Len(t, proofs, retirementInventoryExpectedProofCount)
	require.True(t, proofs[0].Deferred)
	require.Equal(t, object, proofs[0].Object)
	require.Equal(t, f.claim, proofs[0].Target)

	record := f.spec
	record.Task, record.Kind = retirementInventoryRecordTaskName, retainedRunRecordStageName
	addEffect(record)
	proofs, err = f.app.verifyRetirementEffects(t.Context(), options.Identity, &opened, stopped)
	require.EqualError(t, err, fmt.Sprintf(retainedReleaseDuplicateDeferredTagErrorFormat, tag))
	require.Empty(t, proofs)
	require.Equal(t, object, recordGit(t, f.root, retirementReadRefCommand, retirementInventoryTagRefPrefix+tag))
}
