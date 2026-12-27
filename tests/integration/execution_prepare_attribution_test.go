// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
)

const (
	executionAttributionProvider = "assets"
	executionAttributionConsumer = "ui"
)

func TestExecutionPreparedSummaryNamesItsSignedProducer(t *testing.T) {
	for _, placement := range []string{models.RunOnlyChoreographer, models.RunOnlyOrchestrator} {
		t.Run(placement, func(t *testing.T) {
			rig := newExecutionPrepareWorkspace(t, pinPreparedPackage(executionAttributionProvider,
				placedOn(placement, models.RunOnlyOrchestrator)))
			rig.commitTo("the page uses the new asset", executionAttributionConsumer)
			workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)
			defer stopAll(t, workers)

			result := rig.release()

			require.Equal(t, 0, result.Code, "stdout:\n%s\nstderr:\n%s", result.Stdout, result.Stderr)
			claims := executionClaimsOf(t, rig.mailbox, executionAttributionProvider)
			require.Len(t, claims, 1, "the signed ledger records one preparation claim")
			claim := claims[0]
			require.Equal(t, executionAttributionProvider+":"+executionPrepareKind, claim.Task)
			require.Equal(t, rig.nodesByPackage()[executionAttributionProvider], claim.Node)
			reports := executionPreparedReports(result)
			require.Len(t, reports, 1)
			report := reports[0]
			require.Equal(t, executionAttributionProvider, report.Package())
			require.Equal(t, claim.Task, report.Str("task"))
			if placement == models.RunOnlyOrchestrator {
				require.NotEmpty(t, report.Str("node"))
				require.Equal(t, report.Str("node"), claim.Node)
				assert.Empty(t, report.Str("worker"), "the first node is already named as the sender")
				return
			}
			require.Contains(t, []string{executionNode, executionSecondNode}, claim.Node)
			assert.Equal(t, claim.Node, report.Str("worker"), "the prepared summary names the remote producer from the signed claim")
		})
	}
}
