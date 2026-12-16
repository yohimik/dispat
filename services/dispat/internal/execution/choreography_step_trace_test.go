// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

// interpretedBindingFixture is one signed prepared carrier over one source
// snapshot, and the node-side options that resolve it.
type interpretedBindingFixture struct {
	options  ChoreographyInterpretedBindingOptions
	prepared ChoreographyPreparedCarrier
	snapshot string
	root     string
}

func newInterpretedBindingFixture(t *testing.T) interpretedBindingFixture {
	t.Helper()
	fixture := newMailboxFixture(t)
	ctx := t.Context()
	root, err := fixture.mailbox.commitMessage(ctx, choreographyBootstrapKind, []byte(`{"root":true}`), nil, nil)
	require.NoError(t, err)
	head, err := fixture.mailbox.commitMessage(ctx, choreographyBootstrapKind, []byte(`{"head":true}`), nil, nil)
	require.NoError(t, err)
	snapshot, err := fixture.mailbox.commitMessage(ctx, choreographyBootstrapKind,
		[]byte(`{"snapshot":true}`), []string{head}, nil)
	require.NoError(t, err)
	binding := ChoreographyRunBinding{Run: "run", Generation: "generation", PlanDigest: "plan", GraphDigest: "graph"}
	request := release.StageRequest{TaskID: "core:build", Dir: fixture.git.Dir,
		Release: &plan.Release{Pkg: &model.Package{Name: "core", Repository: "repo"}},
		Env:     []string{"DISPAT_VALUE=private"}}
	sources := []Source{{Name: "repo", Path: ".", Dir: request.Dir, Head: head}}
	producer := Coordinator{dispatch: Dispatch{Store: fixture.git}}
	repositories, err := producer.carrySourceInputs(ctx, sources, []string{snapshot})
	require.NoError(t, err)
	prepared := ChoreographyPreparedCarrier{ChoreographyRunBinding: binding, GraphRootOID: root,
		Task: request.TaskID, TemplateDigest: "template",
		Bindings: ChoreographyTaskBindings{Repositories: repositories, Env: []string{"DISPAT_VALUE=private"}}}
	preparedOID, err := fixture.mailbox.PrepareChoreographyPreparedCarrier(ctx, prepared, interpretedBindingTestLimit)
	require.NoError(t, err)
	return interpretedBindingFixture{prepared: prepared, snapshot: snapshot, root: root,
		options: ChoreographyInterpretedBindingOptions{Request: request, PreparedOID: preparedOID,
			State:   ChoreographyVerifiedBindingState{PreparedInputOID: preparedOID},
			Sources: sources, Mailbox: fixture.mailbox, Store: fixture.git,
			Binding: binding, GraphRootOID: root, TemplateDigest: "template",
			MaxBytes: interpretedBindingTestLimit}}
}

// TestInterpretedBindingsTraceEachPreparationStep: a node's ready-frame
// resolution names the carrier read, the snapshot-parent checks and the
// binding import as one trace line each, with the task and the duration, so
// the per-claim cost of interpretation can be split by step.
func TestInterpretedBindingsTraceEachPreparationStep(t *testing.T) {
	fixture := newInterpretedBindingFixture(t)
	written := &lockedBuffer{}
	fixture.options.Trace = NewReadyFrameStepTrace(zerolog.New(written).Level(zerolog.TraceLevel), "run", "core:build")
	_, err := ResolveInterpretedChoreographyBindings(t.Context(), fixture.options)
	require.NoError(t, err)
	lines := written.lines(t, readyFrameStepTraceMessage)
	steps := make([]string, 0, len(lines))
	for _, line := range lines {
		require.Equal(t, "run", line[ChoreographyRunLogField])
		require.Equal(t, "core:build", line[ChoreographyTaskLogField])
		require.Contains(t, line, ChoreographyTookLogField)
		require.Equal(t, "trace", line["level"])
		steps = append(steps, line[ChoreographyStepLogField].(string))
	}
	require.Equal(t, []string{readyFrameStepCarrierRead, readyFrameStepSnapshotParents, readyFrameStepBindingImport}, steps)
}
