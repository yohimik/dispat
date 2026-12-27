// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const bindingStorageSmallLimitBytes = 1

func bindingStorageResolver(f interpretedBindingFixture) (*Coordinator, ChoreographyBindingResolution) {
	opts := f.options
	coordinator := &Coordinator{Run: opts.Binding.Run, PlanDigest: opts.Binding.PlanDigest,
		Generation: opts.Binding.Generation, GraphDigest: opts.Binding.GraphDigest, GraphRootOID: opts.GraphRootOID,
		canonicalMailbox: opts.Mailbox, Limits: TransferLimits{MaxManifestBytes: opts.MaxBytes}, Log: zerolog.Nop(),
		PinnedInputs: &PinnedRunInputs{Repositories: f.prepared.Bindings.Repositories},
		dispatch: Dispatch{Sources: func(string) []Source { return opts.Sources },
			Inputs: func(string) []InputPackage { return nil }, Store: opts.Store}}
	const node = "node-a"
	return coordinator, ChoreographyBindingResolution{Node: node, Request: opts.Request,
		State: opts.State, TemplateDigest: opts.TemplateDigest}
}

func TestCompiledBindingsRefuseToReplaceAnUnreadablePreparedCarrier(t *testing.T) {
	f := newInterpretedBindingFixture(t)
	for _, row := range []struct {
		name   string
		edit   func(*Coordinator, *ChoreographyBindingResolution)
		want   string
		reject RejectReason
	}{
		{name: "object is not a prepared carrier", want: invalidChoreographyPreparedCarrierError,
			edit: func(_ *Coordinator, r *ChoreographyBindingResolution) { r.State.PreparedInputOID = f.snapshot }},
		{name: "predecessor changed after preparation", want: invalidChoreographyPreparedCarrierError,
			edit: func(_ *Coordinator, r *ChoreographyBindingResolution) {
				r.State.PredecessorTaskOIDs = []string{f.snapshot}
			}},
		{name: "carrier exceeds local read limit", reject: ReasonOversize,
			edit: func(c *Coordinator, _ *ChoreographyBindingResolution) {
				c.Limits.MaxManifestBytes = bindingStorageSmallLimitBytes
			}},
		{name: "pinned frame may not admit a prepared carrier", want: pinnedBindingPreparedIdentityErrorText,
			edit: func(_ *Coordinator, r *ChoreographyBindingResolution) { r.IsPinned = true }},
	} {
		t.Run(row.name, func(t *testing.T) {
			coordinator, request := bindingStorageResolver(f)
			coordinator.dispatch.Sources = func(string) []Source {
				t.Fatal("resolving a retained carrier tried to rebuild its source bindings")
				return nil
			}
			row.edit(coordinator, &request)
			bindings, err := coordinator.ResolveChoreographyBindings(t.Context(), request)
			if row.reject != ReasonAccepted {
				require.Equal(t, row.reject, RejectionReason(err), "%v", err)
			} else {
				require.EqualError(t, err, row.want)
			}
			require.Empty(t, bindings)

			coordinator.Limits.MaxManifestBytes = f.options.MaxBytes
			request.State = f.options.State
			request.IsPinned = false
			bindings, err = coordinator.ResolveChoreographyBindings(t.Context(), request)
			require.NoError(t, err)
			require.Equal(t, f.options.PreparedOID, bindings.PreparedInputOID)
		})
	}
}

func TestPreparedBindingWriteCanRetryAfterFrameSizeRefusal(t *testing.T) {
	f := newInterpretedBindingFixture(t)
	ctx := t.Context()
	coordinator, _ := bindingStorageResolver(f)
	request := choreographyPreparedBindingResolution{TaskID: f.prepared.Task, TemplateDigest: f.prepared.TemplateDigest,
		Prepare: func() (ChoreographyTaskBindings, error) { return f.prepared.Bindings, nil }}
	coordinator.Limits.MaxManifestBytes = bindingStorageSmallLimitBytes

	rejected, err := coordinator.resolvePreparedChoreographyBindings(ctx, request)

	require.EqualError(t, err, missingChoreographyPreparedCarrierError)
	require.Empty(t, rejected)
	coordinator.Limits.MaxManifestBytes = f.options.MaxBytes
	retried, err := coordinator.resolvePreparedChoreographyBindings(ctx, request)
	require.NoError(t, err)
	require.NotEmpty(t, retried.PreparedInputOID)
	wantBindings := f.prepared.Bindings
	wantBindings.PreparedInputOID = retried.PreparedInputOID
	require.Equal(t, wantBindings, retried)

	carrier, err := f.options.Mailbox.ReadChoreographyPreparedCarrier(ctx, retried.PreparedInputOID, f.options.MaxBytes)
	require.NoError(t, err)
	require.Equal(t, f.prepared, carrier)

	// A repeated write can get a different commit timestamp. The tree and
	// parents still identify the exact same frame and source snapshot.
	wantTree, err := f.options.Store.CommitTreeOID(ctx, f.options.PreparedOID)
	require.NoError(t, err)
	retryTree, err := f.options.Store.CommitTreeOID(ctx, retried.PreparedInputOID)
	require.NoError(t, err)
	require.Equal(t, wantTree, retryTree)
	parents, err := f.options.Store.CommitParents(ctx, retried.PreparedInputOID)
	require.NoError(t, err)
	require.Equal(t, []string{f.root, f.snapshot}, parents)
}

func TestBindingResolutionRejectsUnavailableCarriedExports(t *testing.T) {
	const (
		exportName = "ASSET"
		buildTask  = "provider:build"
		provider   = "provider"
		digest     = "manifest"
		root       = "dist"
		asset      = "asset"
	)
	f := newInterpretedBindingFixture(t)
	output := plan.Output{Name: exportName, Source: buildTask, Value: filepath.Join(f.options.Request.Dir, root, asset)}
	resultOID, err := f.options.Mailbox.commitMessage(t.Context(), MessageResult, []byte(`{"status":"succeeded"}`), nil, nil)
	require.NoError(t, err)
	exact := ChoreographyVerifiedCarriedExport{
		Signed: ExportedValue{Name: output.Name, Source: output.Source, DeclaredPath: &ExportedDeclaredPath{
			Repository: f.options.Sources[0].Name, Package: provider, Root: root, Relative: asset}},
		Output: ChoreographyVerifiedOutput{Task: buildTask, Package: provider, ResultOID: resultOID,
			Manifest: &OutputManifest{Digest: digest}},
	}
	for _, resolver := range []struct {
		name string
		call func(*Coordinator, context.Context, ChoreographyBindingResolution) (ChoreographyTaskBindings, error)
	}{
		{name: "compiled", call: (*Coordinator).ResolveChoreographyBindings},
		{name: "sweep", call: (*Coordinator).ResolveChoreographySweepBindings},
	} {
		t.Run(resolver.name, func(t *testing.T) {
			coordinator, request := bindingStorageResolver(f)
			request.IsPinned = true
			request.State = ChoreographyVerifiedBindingState{}
			request.Request.Descriptor.Inputs = release.InputsProviderOutputs
			withExports := *request.Request.Release
			withExports.Outputs = []plan.Output{output}
			request.Request.Release = &withExports
			for _, row := range []struct {
				name string
				want string
				edit func(*testing.T, *Coordinator, *ChoreographyBindingResolution)
			}{
				{name: "source directory outside the repository", want: "is not inside its repository", edit: func(t *testing.T, _ *Coordinator, r *ChoreographyBindingResolution) { r.Request.Dir = t.TempDir() }},
				{name: "pinned sources unavailable", want: "has no pinned snapshot", edit: func(_ *testing.T, c *Coordinator, _ *ChoreographyBindingResolution) { c.PinnedInputs = nil }},
				{name: "signed export lacks its manifest", want: choreographyBindingMissingCarriedResultError, edit: func(_ *testing.T, _ *Coordinator, r *ChoreographyBindingResolution) {
					missing := exact
					missing.Output.Manifest = nil
					r.State.VerifiedCarriedExports[output] = missing
				}},
				{name: "destination object store unavailable", want: "carrying signed result " + resultOID, edit: func(t *testing.T, c *Coordinator, _ *ChoreographyBindingResolution) {
					c.dispatch.Store = &gitx.LocalGitx{Dir: filepath.Join(t.TempDir(), "missing-store"), Log: zerolog.Nop()}
				}},
			} {
				t.Run(row.name, func(t *testing.T) {
					fresh, _ := bindingStorageResolver(f)
					rejected := request
					rejected.State.VerifiedCarriedExports = map[plan.Output]ChoreographyVerifiedCarriedExport{output: exact}
					row.edit(t, fresh, &rejected)
					bindings, err := resolver.call(fresh, t.Context(), rejected)
					require.ErrorContains(t, err, row.want)
					require.Empty(t, bindings)
				})
			}
			request.State.VerifiedCarriedExports = map[plan.Output]ChoreographyVerifiedCarriedExport{output: exact}
			bindings, err := resolver.call(coordinator, t.Context(), request)
			require.NoError(t, err)
			require.Equal(t, []ExportedValue{exact.Signed}, bindings.Exports)
			require.Equal(t, []AssignmentInput{{Task: buildTask, Package: provider,
				Commit: resultOID, Digest: digest, Path: f.options.Sources[0].Path}}, bindings.Inputs)
		})
	}
}

func TestCompiledBindingsWaitForExactPreparedProviderAndOwnOutputs(t *testing.T) {
	const provider, providerTask, digest = "provider", "provider:prepare", "manifest"
	f := newInterpretedBindingFixture(t)
	coordinator, request := bindingStorageResolver(f)
	request.IsPinned = true
	request.State = ChoreographyVerifiedBindingState{}
	request.Request.Descriptor.Inputs = release.InputsOwnOutputs
	coordinator.dispatch.Inputs = func(string) []InputPackage {
		return []InputPackage{{Package: provider, Path: provider, IsPrepared: true}}
	}
	refused, err := coordinator.ResolveChoreographyBindings(t.Context(), request)
	require.EqualError(t, err, fmt.Sprintf(choreographyBindingMissingPreparedProviderOutputErrorFormat, provider, request.Request.TaskID))
	require.Empty(t, refused)

	resultOID, err := f.options.Mailbox.commitMessage(t.Context(), MessageResult, []byte(`{"status":"succeeded"}`), nil, nil)
	require.NoError(t, err)
	verified := ChoreographyVerifiedOutput{Task: providerTask, Package: provider, ResultOID: resultOID, Manifest: &OutputManifest{Digest: digest}}
	request.State.VerifiedOutputByPackage = map[string]ChoreographyVerifiedOutput{provider: verified}
	missing := verified
	missing.Manifest = nil
	request.State.VerifiedOutputByStage = map[string]ChoreographyVerifiedOutput{choreographyOwnBuildStage: missing}
	refused, err = coordinator.ResolveChoreographyBindings(t.Context(), request)
	require.EqualError(t, err, choreographyBindingMissingOutputIdentityError)
	require.Empty(t, refused, "an invalid own output discards the earlier verified provider binding")

	delete(request.State.VerifiedOutputByStage, choreographyOwnBuildStage)
	bindings, err := coordinator.ResolveChoreographyBindings(t.Context(), request)
	require.NoError(t, err)
	require.Equal(t, []AssignmentInput{{Task: providerTask, Package: provider,
		Commit: resultOID, Digest: digest, Path: provider}}, bindings.Inputs)
}
