// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/release"
)

// TestNodeReportedScriptFailureIsThePackagesOwn: a node that reports a failed
// hook or command of the frame it ran reports the package's own failure, with
// no profile code and the command's exit status, as a frame run here does; a
// frame that failed at its inputs or outputs, or ended at its deadline, is
// still an io-integrity failure (E227).
func TestNodeReportedScriptFailureIsThePackagesOwn(t *testing.T) {
	coordinator := &Coordinator{Log: zerolog.Nop(), Run: "run"}
	for _, tc := range []struct {
		name     string
		part     string
		exit     int
		code     string
		category string
		message  string
	}{
		{name: "the command", part: release.PartCommands, exit: 3,
			message: "the node a-node reported that a command of the build frame failed: exit status 3"},
		{name: "the before hook", part: release.PartBefore, exit: 1,
			message: "the node a-node reported that a command of the build frame failed: exit status 1"},
		{name: "the after hook", part: release.PartAfter, exit: 2,
			message: "the node a-node reported that a command of the build frame failed: exit status 2"},
		{name: "the inputs", part: release.PartInputs, code: CodeIntegrity, category: CategoryIntegrity,
			message: "could not be executed"},
		{name: "the outputs", part: release.PartOutputs, code: CodeIntegrity, category: CategoryIntegrity,
			message: "could not be executed"},
		{name: "the deadline", part: release.PartDeadline, code: CodeIntegrity, category: CategoryIntegrity,
			message: "could not be executed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := Result{Header: Header{Node: "a-node", Kind: "build"}, Status: StatusFailed, FailedPart: tc.part, Exit: tc.exit}

			outcome, err := coordinator.readReportedOutcome("pkg:1:", 1, release.StageOutcome{}, result)

			require.Error(t, err)
			assert.Equal(t, tc.part, outcome.FailedPart, "the failing part still names the label")
			assert.Equal(t, tc.code, diagnosticCodeOf(err))
			assert.Equal(t, tc.category, DiagnosticCategory(err))
			assert.Contains(t, err.Error(), tc.message)
		})
	}
}
