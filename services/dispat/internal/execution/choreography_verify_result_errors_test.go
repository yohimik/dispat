// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	verifyResultErrorsTask     = "core:build"
	verifyResultErrorsConsumer = "core:test"
)

// TestVerifyResultErrorsRefusesResultsOutsideTheirExpectation checks one
// Result per row against the registered command frame of its task.
func TestVerifyResultErrorsRefusesResultsOutsideTheirExpectation(t *testing.T) {
	coordinator := &Coordinator{Run: "run", Generation: "generation", PlanDigest: "plan"}
	require.NoError(t, coordinator.RegisterCompiledChoreographyResults([]ChoreographyCompiledTemplate{
		{Task: verifyResultErrorsTask, Outputs: []string{"dist"}}, {Task: verifyResultErrorsConsumer}}))
	store := &gitx.LocalGitx{Dir: t.TempDir(), Log: zerolog.Nop()}
	proposal := func(task string) ChoreographyResultProposal {
		return ChoreographyResultProposal{ChoreographyRunBinding: ChoreographyRunBinding{Run: "run",
			Generation: "generation", PlanDigest: "plan"}, Task: task, Attempt: 1}
	}
	rows := []struct {
		name     string
		proposal ChoreographyResultProposal
		result   Result
		want     string
	}{
		{name: "another run", proposal: ChoreographyResultProposal{Task: verifyResultErrorsTask},
			result: Result{Status: StatusSucceeded}, want: choreographyResultVerifyWrongRunError},
		{name: "unregistered task", proposal: proposal("missing"),
			result: Result{Status: StatusSucceeded}, want: choreographyResultVerifyUnregisteredTaskError},
		{name: "invalid status", proposal: proposal(verifyResultErrorsTask),
			result: Result{Status: "bogus"}, want: choreographyResultVerifyInvalidStatusError},
		{name: "producer without outputs", proposal: proposal(verifyResultErrorsTask),
			result: Result{Status: StatusSucceeded}, want: choreographyResultVerifyMissingOutputsError},
		{name: "outputs of a task that declares none", proposal: proposal(verifyResultErrorsConsumer),
			result: Result{Status: StatusSucceeded, Outputs: &OutputManifest{}}, want: choreographyResultVerifyUndeclaredOutputError},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			require.EqualError(t, coordinator.VerifyChoreographyResult(t.Context(), row.proposal, row.result, store), row.want)
		})
	}
	require.NoError(t, coordinator.VerifyChoreographyResult(t.Context(), proposal(verifyResultErrorsTask),
		Result{Status: StatusFailed}, store), "a failed producer may return no outputs")

	var missing *Coordinator
	require.EqualError(t, missing.RegisterCompiledChoreographyResults(nil), choreographyResultVerifyNoCoordinatorError)
	require.EqualError(t, coordinator.RegisterCompiledChoreographyResults([]ChoreographyCompiledTemplate{{}}),
		choreographyResultVerifyNoTaskError)
}
