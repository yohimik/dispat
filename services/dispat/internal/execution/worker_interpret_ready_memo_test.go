// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

const readyMemoTestCommand = "sh ./build.sh"

// newPinnedRefreshFixture is the refresh fixture with pinned tasks, real
// templates, and an independent derivation that builds an exact frame and
// counts how often it runs. Every proposal is refused stale.
func newPinnedRefreshFixture(tb testing.TB, isReusable bool) (*compiledRefreshFixture, *int) {
	tb.Helper()
	fixture := newCompiledRefreshFixtureForRun(tb, "run-1")
	run := fixture.run
	run.templates = make(map[string]ChoreographyCompiledTemplate)
	run.member = ChoreographyRuntimeNode{Name: fixture.worker.Node}
	for name, task := range run.frontier.tasks {
		template := ChoreographyCompiledTemplate{Task: name, Kind: KindBuild, Weight: 1,
			Frame: &AssignmentFrame{Commands: []string{readyMemoTestCommand}}}
		digest, err := DigestChoreographyCompiledTemplate(template)
		if err != nil {
			tb.Fatal(err)
		}
		task.spec.TemplateDigest, task.spec.InputIdentity = digest, ChoreographyInputIdentityPinned
		run.templates[name] = template
	}
	derivations := 0
	run.interpreted = &InterpretedRun{IsReadyFrameReusable: isReusable,
		PrepareReady: func(_ context.Context, input InterpretedReadyInput) (InterpretedReadyFrame, error) {
			derivations++
			bindings := ChoreographyTaskBindings{PredecessorResultOIDs: input.PredecessorResultOIDs,
				Repositories: []AssignmentRepository{{Name: "repo", Path: ".", Snapshot: "snapshot", PlannedHead: "head"}}}
			assignment, err := BindChoreographyCompiledTemplate(ChoreographyTemplateBindingOptions{
				Template: run.templates[input.Task.Spec.Task], Bindings: bindings,
				BootstrapOID: run.bootstrapOID, GraphDigest: run.binding.GraphDigest,
				Header: Header{Protocol: ChoreographyProtocolVersion, Kind: KindBuild, Run: run.binding.Run,
					Generation: run.binding.Generation, PlanDigest: run.binding.PlanDigest,
					Task: input.Task.Spec.Task, Attempt: input.Task.Attempt, Node: run.member.Name,
					Branch: input.Task.Spec.Branch}})
			if err != nil {
				return InterpretedReadyFrame{}, err
			}
			assignment.GraphRootOID, assignment.InputsDigest = run.rootOID, input.InputsDigest
			return InterpretedReadyFrame{Assignment: assignment, Bindings: bindings}, nil
		}}
	return fixture, &derivations
}

// TestPinnedReadyFrameIsDerivedOnceAcrossStaleRefusals: a stale refusal
// makes the node propose the same task again at the next epoch. In a run
// whose pinned frames cannot change, the node proposes the frame it already
// derived instead of reading the signed ledger and every accepted Result
// again; every proposal still carries the same derived bindings digest. A
// run whose frames may change derives each time.
func TestPinnedReadyFrameIsDerivedOnceAcrossStaleRefusals(t *testing.T) {
	for _, test := range []struct {
		name        string
		isReusable  bool
		derivations int
	}{{name: "sweep", isReusable: true, derivations: 1}, {name: "release", isReusable: false, derivations: 3}} {
		t.Run(test.name, func(t *testing.T) {
			fixture, derivations := newPinnedRefreshFixture(t, test.isReusable)
			for range 3 {
				fixture.run.claimRefresh = nil
				_, err := fixture.worker.pickCompiledTasks(t.Context(), fixture.run)
				require.NoError(t, err)
				fixture.requireNoHeldSlots(t)
			}
			require.Len(t, fixture.proposals, 3)
			require.Equal(t, test.derivations, *derivations)
			for _, proposal := range fixture.proposals {
				require.Equal(t, fixture.proposals[0].Task, proposal.Task)
				require.NotEmpty(t, proposal.FrameBindingsDigest)
				require.Equal(t, fixture.proposals[0].FrameBindingsDigest, proposal.FrameBindingsDigest)
			}
		})
	}
}

// BenchmarkPinnedProposalAfterStaleRefusal reports the independent ready-frame
// derivations a node makes per proposal when every proposal of one task is
// refused stale, with frame reuse on (a sweep) and off (the behaviour before
// reuse). Each derivation measured end to end is one signed feed read: about
// 1 fetch, 5 ls-remote and 17 ls-tree at 64 tasks (see the S0 trace lines).
func BenchmarkPinnedProposalAfterStaleRefusal(b *testing.B) {
	for _, test := range []struct {
		name       string
		isReusable bool
	}{{name: "reuse=off", isReusable: false}, {name: "reuse=on", isReusable: true}} {
		b.Run(test.name, func(b *testing.B) {
			fixture, derivations := newPinnedRefreshFixture(b, test.isReusable)
			proposals := 0
			for range b.N {
				fixture.run.claimRefresh = nil
				if _, err := fixture.worker.pickCompiledTasks(b.Context(), fixture.run); err != nil {
					b.Fatal(err)
				}
				proposals++
			}
			b.ReportMetric(float64(*derivations)/float64(proposals), "derivations/proposal")
		})
	}
}
