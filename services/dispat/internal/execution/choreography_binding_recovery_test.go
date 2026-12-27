// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	bindingRecoveryForeign      = "other"
	bindingRecoveryManifest     = "signed-output-manifest"
	bindingRecoveryOwnDirectory = "pkg"
	bindingRecoveryMissingStage = "unavailable"
)

func TestInterpretedCarrierChecksThePrivatePlanAndSnapshotParent(t *testing.T) {
	f := newInterpretedBindingFixture(t)
	ctx := t.Context()
	prepared := f.prepared
	prepared.Bindings.Repositories = slices.Clone(prepared.Bindings.Repositories)
	prepared.Bindings.Repositories[0].Snapshot = f.root
	wrongParent, err := f.options.Mailbox.PrepareChoreographyPreparedCarrier(ctx, prepared, f.options.MaxBytes)
	require.NoError(t, err, "the carrier retains the named source object, independent of its planned parent")
	before := runPinnedBindingGit(t, f.options.Store.Dir, "for-each-ref")

	for _, tc := range []struct {
		name, reason string
		mismatch     bool
		edit         func(*testing.T, *ChoreographyInterpretedBindingOptions)
	}{
		{name: "retained object is another kind", reason: invalidChoreographyPreparedCarrierError,
			edit: func(_ *testing.T, o *ChoreographyInterpretedBindingOptions) {
				o.PreparedOID, o.State.PreparedInputOID = f.root, f.root
			}},
		{name: "private frame has another template", reason: interpretedBindingRunMismatchReason, mismatch: true,
			edit: func(_ *testing.T, o *ChoreographyInterpretedBindingOptions) {
				o.TemplateDigest = bindingRecoveryForeign
			}},
		{name: "ledger has another admitted predecessor", reason: interpretedBindingPredecessorMismatchReason, mismatch: true,
			edit: func(_ *testing.T, o *ChoreographyInterpretedBindingOptions) {
				o.State.PredecessorTaskOIDs = []string{f.snapshot}
			}},
		{name: "signed closure omits a private source", reason: interpretedBindingSourceCountMismatchReason, mismatch: true,
			edit: func(_ *testing.T, o *ChoreographyInterpretedBindingOptions) {
				o.Sources = append(o.Sources, Source{Name: bindingRecoveryForeign, Path: bindingRecoveryForeign,
					Dir: o.Request.Dir, Head: o.Sources[0].Head})
			}},
		{name: "private source head changed", reason: interpretedBindingPlannedHeadMismatchReason, mismatch: true,
			edit: func(_ *testing.T, o *ChoreographyInterpretedBindingOptions) { o.Sources[0].Head = f.root }},
		{name: "retained snapshot has no planned parent", reason: interpretedBindingSnapshotMismatchReason, mismatch: true,
			edit: func(_ *testing.T, o *ChoreographyInterpretedBindingOptions) {
				o.PreparedOID, o.State.PreparedInputOID = wrongParent, wrongParent
			}},
		{name: "selected package is outside its private repository", reason: packageDirEscapesSourceError,
			edit: func(t *testing.T, o *ChoreographyInterpretedBindingOptions) { o.Request.Dir = t.TempDir() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := f.options
			o.Sources = slices.Clone(o.Sources)
			tc.edit(t, &o)
			bindings, err := ResolveInterpretedChoreographyBindings(ctx, o)
			require.ErrorContains(t, err, tc.reason)
			require.Equal(t, tc.mismatch, IsInterpretedMismatch(err))
			require.Zero(t, bindings)
			require.Equal(t, before, runPinnedBindingGit(t, f.options.Store.Dir, "for-each-ref"))
		})
	}
	bindings, err := ResolveInterpretedChoreographyBindings(ctx, f.options)
	require.NoError(t, err)
	require.Equal(t, f.options.PreparedOID, bindings.PreparedInputOID)
	require.Equal(t, f.prepared.Bindings.Repositories, bindings.Repositories)
}

func TestInterpretedOwnOutputBindingsUseTheSignedStageAndPrivateDestination(t *testing.T) {
	f := newInterpretedBindingFixture(t)
	ctx := t.Context()
	target := newMailboxFixture(t)
	result, err := f.options.Mailbox.commitMessage(ctx, MessageResult,
		[]byte(`{"status":"succeeded"}`), []string{f.snapshot}, nil)
	require.NoError(t, err)
	output := ChoreographyVerifiedOutput{Task: f.options.Request.TaskID, Package: f.options.Request.Release.Pkg.Name,
		ResultOID: result, Manifest: &OutputManifest{Digest: bindingRecoveryManifest}}
	input := AssignmentInput{Task: output.Task, Package: output.Package, Commit: result,
		Digest: bindingRecoveryManifest, Path: bindingRecoveryOwnDirectory}
	o := f.options
	o.Store = target.git
	o.Request.Dir = filepath.Join(o.Request.Dir, bindingRecoveryOwnDirectory)
	o.Request.Descriptor.Inputs = release.InputsOwnOutputs
	o.InputProviders = []InputPackage{{Package: bindingRecoveryForeign}}
	o.State.VerifiedOutputByStage = map[string]ChoreographyVerifiedOutput{choreographyOwnBuildStage: output}
	o.State.PredecessorTaskOIDs = []string{result}
	prepared := f.prepared
	prepared.PredecessorResultOIDs = []string{result}
	prepared.Bindings.PredecessorResultOIDs = []string{result}
	prepared.Bindings.Inputs = []AssignmentInput{input}
	o.PreparedOID, err = o.Mailbox.PrepareChoreographyPreparedCarrier(ctx, prepared, o.MaxBytes)
	require.NoError(t, err)
	o.State.PreparedInputOID = o.PreparedOID
	refs := runPinnedBindingGit(t, target.git.Dir, "for-each-ref")
	_, err = target.git.ObjectType(ctx, result)
	require.Error(t, err)

	stale := o
	stale.State.VerifiedOutputByStage = map[string]ChoreographyVerifiedOutput{choreographyOwnBuildStage: {
		Task: output.Task, Package: output.Package, ResultOID: output.ResultOID}}
	bindings, err := ResolveInterpretedChoreographyBindings(ctx, stale)
	require.ErrorContains(t, err, choreographyBindingMissingOutputIdentityError)
	require.Zero(t, bindings)
	_, err = target.git.ObjectType(ctx, result)
	require.Error(t, err)

	stale = o
	missing := output
	missing.ResultOID = strings.Repeat("c", len(result))
	stale.State.VerifiedOutputByStage = map[string]ChoreographyVerifiedOutput{choreographyOwnBuildStage: missing}
	bindings, err = ResolveInterpretedChoreographyBindings(ctx, stale)
	require.ErrorContains(t, err, missing.ResultOID)
	require.ErrorContains(t, err, "carrying signed result")
	require.Zero(t, bindings)

	bindings, err = ResolveInterpretedChoreographyBindings(ctx, o)
	require.NoError(t, err, "an omitted own stage uses the admitted build")
	require.Equal(t, []AssignmentInput{input}, bindings.Inputs)
	require.Equal(t, []string{result}, bindings.PredecessorResultOIDs)
	require.Equal(t, o.PreparedOID, bindings.PreparedInputOID)
	require.Equal(t, refs, runPinnedBindingGit(t, target.git.Dir, "for-each-ref"))
	parents, err := target.git.CommitParents(ctx, result)
	require.NoError(t, err)
	require.Equal(t, []string{f.snapshot}, parents)

	o.Request.Descriptor.OwnOutputStages = []string{bindingRecoveryMissingStage, choreographyOwnBuildStage}
	bindings, err = ResolveInterpretedChoreographyBindings(ctx, o)
	require.NoError(t, err)
	require.Equal(t, []AssignmentInput{input}, bindings.Inputs)

	releaseCopy := *o.Request.Release
	releaseCopy.Outputs = []plan.Output{{Name: bindingRecoveryForeign}}
	o.Request.Release = &releaseCopy
	o.State.VerifiedCarriedExports = map[plan.Output]ChoreographyVerifiedCarriedExport{
		releaseCopy.Outputs[0]: {Output: output}}
	bindings, err = ResolveInterpretedChoreographyBindings(ctx, o)
	require.ErrorContains(t, err, choreographyBindingMissingCarriedResultError)
	require.Zero(t, bindings)
}
