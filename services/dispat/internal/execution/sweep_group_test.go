// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package execution

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

func TestSweepMemberPreparedCarrierRejectsChangedTypedAndScalarExports(t *testing.T) {
	f := newInterpretedBindingFixture(t)
	o := f.options
	o.Sweep = true
	ctx := t.Context()
	oid, err := o.Mailbox.commitMessage(ctx, MessageResult, []byte(`{"status":"succeeded"}`), nil, nil)
	require.NoError(t, err)
	member := SweepMemberID("provider", 0)
	typed := plan.Output{Name: "FILE", Source: "provider:run:wide", Value: filepath.Join(o.Request.Dir, "out", "a")}
	literal := plan.Output{Name: "STRING", Source: "provider:run:other", Value: "scalar"}
	o.Request.Release.Outputs = []plan.Output{typed, literal}
	signed := ExportedValue{Name: typed.Name, Source: typed.Source, DeclaredPath: &ExportedDeclaredPath{
		Repository: o.Sources[0].Name, Package: "provider", Root: "out", Relative: "a"}}
	carried := ChoreographyVerifiedCarriedExport{IsSweepMember: true, Signed: signed,
		Output: ChoreographyVerifiedOutput{Task: member, Package: "provider", ResultOID: oid,
			Manifest: &OutputManifest{Digest: "manifest"}}}
	o.State.VerifiedCarriedExports = map[plan.Output]ChoreographyVerifiedCarriedExport{typed: carried}
	prepared := f.prepared
	prepared.Bindings.Inputs = []AssignmentInput{{Task: member, Package: "provider", Commit: oid, Digest: "manifest", Path: "."}}
	prepared.Bindings.Exports = []ExportedValue{signed, {Name: literal.Name, Value: literal.Value, Source: literal.Source}}
	o.PreparedOID, err = o.Mailbox.PrepareChoreographyPreparedCarrier(ctx, prepared, o.MaxBytes)
	require.NoError(t, err)
	o.State.PreparedInputOID = o.PreparedOID
	check := func() {
		t.Helper()
		actual, err := ResolveInterpretedChoreographyBindings(ctx, o)
		require.NoError(t, err)
		require.Equal(t, prepared.Bindings.Exports, actual.Exports)
		require.Equal(t, prepared.Bindings.Inputs, actual.Inputs)
	}
	check()
	reject := func() {
		t.Helper()
		actual, err := ResolveInterpretedChoreographyBindings(ctx, o)
		require.ErrorContains(t, err, interpretedBindingComputedMismatchReason)
		require.Zero(t, actual)
	}
	altered := carried
	path := *signed.DeclaredPath
	path.Relative = "b"
	altered.Signed.DeclaredPath = &path
	o.State.VerifiedCarriedExports[typed] = altered
	reject()
	altered = carried
	altered.Output.Task = SweepMemberID("provider", 1)
	o.State.VerifiedCarriedExports[typed] = altered
	reject()
	o.State.VerifiedCarriedExports[typed] = carried
	o.Request.Release.Outputs[1].Value = "different"
	reject()
	o.Request.Release.Outputs[1] = literal
	check()
}
