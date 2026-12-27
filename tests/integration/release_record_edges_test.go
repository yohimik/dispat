// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

// TestReleaseRecordSnapshotHeadReadFailureRefusesPublication proves a fleet
// whose source HEAD cannot be re-read at the pre-publish snapshot boundary is
// refused before its publish script or either repository's release record.
// Once Git answers again, the unchanged plan can publish and checkpoint once.
func TestReleaseRecordSnapshotHeadReadFailureRefusesPublication(t *testing.T) {
	fleet := newFinalFaultFleet(t)
	control := fleet.control
	sourceRoot := filepath.Join(canonicalRoot(t, control), "sources", "lib")
	const boundaryProbe = "rev-parse --show-prefix --show-toplevel"
	raw, err := os.ReadFile(control.Path("dispat.json"))
	require.NoError(t, err)
	var cfg map[string]any
	require.NoError(t, json.Unmarshal(raw, &cfg))
	cfg["scripts"].(map[string]any)["pre-publish-boundary"] = []string{"git " + boundaryProbe}
	cfg["flow"].(map[string]any)["beforePublish"] = []string{"pre-publish-boundary"}
	writePolyrepoJSON(t, control, "dispat.json", cfg)
	control.Commit("chore: mark entry to pre-publish validation")
	control.Git("push", "-q", "origin", "HEAD:refs/heads/"+harness.DefaultBranch)
	controlBefore := control.Git("rev-parse", "HEAD")
	fault := harness.NewGitFault(t, harness.GitFault{
		Pattern:  "*-C " + sourceRoot + " *rev-parse HEAD^{commit}*",
		ArmAfter: boundaryProbe,
		Nth:      1,
	})

	failed := control.CommandEnv(fault.Env())
	require.NotZero(t, failed.Code, "stdout:\n%s\nstderr:\n%s", failed.Stdout, failed.Stderr)
	combined := failed.Stdout + failed.Stderr
	assert.Contains(t, combined, harness.GitFaultMarker)
	assert.Contains(t, combined, "reading snapshot HEAD")
	assert.Contains(t, combined, "pre-publish repository validation failed", "%s", fault.Record())
	assert.True(t, harness.IsCodePresent(failed.Events, "E330"), "stdout:\n%s", failed.Stdout)
	assert.NoFileExists(t, control.Path("sources", "lib", "publish-count"))
	assert.Empty(t, polyrepoTags(control, "sources/lib"))
	assert.Empty(t, remoteRefs(t, control, fleet.sourceRemote)[finalPinReceiptRef])
	assert.Equal(t, fleet.sourceBefore, control.Git("rev-parse", "HEAD:sources/lib"))
	assert.Equal(t, controlBefore, control.Git("rev-parse", "HEAD"))

	// Observe the successful retry's one receipt push without intercepting it.
	receiptPush := harness.NewGitFault(t, harness.GitFault{
		Pattern: "*-C " + sourceRoot + " *push --porcelain* " + finalPinReceiptRef + ":" + finalPinReceiptRef,
		Nth:     2,
	})
	retry := control.CommandEnv(receiptPush.Env())
	require.Equal(t, 0, retry.Code, "stdout:\n%s\nstderr:\n%s", retry.Stdout, retry.Stderr)
	assert.Equal(t, 1, receiptPush.Matches(), "the healthy retry records the publication before settling it")
	assert.Equal(t, 1, finalPublishCount(t, control))
	sourceAfter := control.Git("-C", "sources/lib", "rev-parse", "HEAD")
	assert.Equal(t, sourceAfter, control.Git("-C", fleet.sourceRemote, "rev-parse", "lib@0.1.0^{commit}"))
	assert.Equal(t, sourceAfter, control.Git("rev-parse", "HEAD:sources/lib"))
	assert.Empty(t, remoteRefs(t, control, fleet.sourceRemote)[finalPinReceiptRef])
}

// TestReleaseRecordPostPublishHeadReadFailuresWithholdTheCheckpoint exercises
// the two source-HEAD reads after publication: one captures the commit just
// written, and the next proves that revision before tagging it. Either failure
// leaves the control repository at its old gitlink and reports publication as
// durable but incompletely recorded.
func TestReleaseRecordPostPublishHeadReadFailuresWithholdTheCheckpoint(t *testing.T) {
	for _, tc := range []struct {
		name       string
		read       int
		want       string
		isCaptured bool
	}{
		{name: "capturing the source release commit", read: 1, want: "source release commit failed"},
		{name: "proving the source revision before tagging", read: 2, want: "repository lib-source tag lib@0.1.0", isCaptured: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fleet := newFinalFaultFleet(t)
			control := fleet.control
			sourceRoot := filepath.Join(canonicalRoot(t, control), "sources", "lib")
			fault := harness.NewGitFault(t, harness.GitFault{
				Pattern:  "*-C " + sourceRoot + " *rev-parse HEAD^{commit}*",
				ArmAfter: "*-C " + sourceRoot + " *commit --only *packages/lib",
				Nth:      tc.read,
			})

			failed := control.CommandEnv(fault.Env())
			require.NotZero(t, failed.Code, "stdout:\n%s\nstderr:\n%s", failed.Stdout, failed.Stderr)
			combined := failed.Stdout + failed.Stderr
			assert.Contains(t, combined, harness.GitFaultMarker)
			assert.Contains(t, combined, tc.want, "%s", fault.Record())
			assert.Equal(t, tc.isCaptured, strings.Contains(failed.Stdout, `"message":"created release commit"`),
				"only the later proof fault is after the source commit was captured")
			assert.True(t, harness.IsCodePresent(failed.Events, "E335"), "stdout:\n%s", failed.Stdout)
			assert.Contains(t, failed.Stdout, `"status":"published"`)
			assert.Equal(t, 1, finalPublishCount(t, control))
			assert.Equal(t, "chore(release): "+finalPinReleaseTag,
				control.Git("-C", "sources/lib", "log", "-1", "--format=%s"))
			assert.Equal(t, fleet.sourceBefore, control.Git("-C", "sources/lib", "rev-parse", "HEAD^"))
			require.NotEmpty(t, remoteRefs(t, control, fleet.sourceRemote)[finalPinReceiptRef])
			assert.Equal(t, fleet.sourceBefore, control.Git("-C", fleet.sourceRemote, "rev-parse", finalPinReceiptRef+"^{commit}"))
			assert.Empty(t, polyrepoTags(control, "sources/lib"))
			assert.Empty(t, remoteRefs(t, control, fleet.sourceRemote)[finalPinTagRef])
			assert.Equal(t, fleet.sourceBefore, control.Git("rev-parse", "HEAD:sources/lib"),
				"control cannot claim a source revision that was not proven and tagged")
			assert.Equal(t, fleet.controlBefore, control.Git("rev-parse", "HEAD"))
		})
	}
}
