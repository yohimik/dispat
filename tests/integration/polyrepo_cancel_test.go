//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

// polyrepoCancelStep is one commit of core's source history in the control
// layout, with the release tag cut at it, if any.
type polyrepoCancelStep struct {
	message, tag string
}

// planPolyrepoCancel writes the steps into the source repository of the
// final polyrepo fixture, checkpointing each, on top of a stable core@0.1.0,
// and returns the status run's events.
func planPolyrepoCancel(t *testing.T, steps []polyrepoCancelStep) harness.RunResult {
	t.Helper()
	f := finalPolyrepo(t)
	f.control.Git("-C", "sources/lib", "tag", "-a", "core@0.1.0", "-m", "stable record")
	for i, step := range steps {
		f.control.WriteFile("sources/lib/packages/core/step.txt", step.message+string(rune('a'+i))+"\n")
		commitPolyrepoSource(t, f.control, "sources/lib", step.message)
		checkpointPolyrepoSource(t, f.control, "sources/lib")
		if step.tag != "" {
			f.control.Git("-C", "sources/lib", "tag", "-a", "core@"+step.tag, "-m", "release record")
		}
	}
	return f.control.Status()
}

// TestPolyrepoCancelReadsEveryReleaseTag: across several histories a unit is
// shipped by any release tag of the package that holds it without a cancel
// that discards it, exactly as in one repository (§13.4a shippedBy). A cancel
// after beta.0 published a breaking change does not retract it once beta.1,
// whose tag holds the cancel too, is cut; a cancel before the first
// prerelease keeps its unit out of the train; a unit landed again after a
// cancel counts.
func TestPolyrepoCancelReadsEveryReleaseTag(t *testing.T) {
	for _, c := range []struct {
		name    string
		steps   []polyrepoCancelStep
		version string
	}{
		{"cancel after the tag, then another tag", []polyrepoCancelStep{
			{"feat(core)%beta!: breaking", "1.0.0-beta.0"},
			{"fix(core)%beta: one", ""},
			{"cancel(core): too late", ""},
			{"fix(core)%beta: two", "1.0.0-beta.1"},
			{"fix(core)%beta: three", ""},
		}, "1.0.0-beta.1 -> 1.0.0-beta.2"},
		{"cancel before the tag", []polyrepoCancelStep{
			{"feat(core)%beta!: breaking", ""},
			{"cancel(core): not this train", ""},
			{"fix(core)%beta: one", "0.1.1-beta.0"},
			{"fix(core)%beta: two", ""},
		}, "0.1.1-beta.0 -> 0.1.1-beta.1"},
		{"cancelled, then landed again", []polyrepoCancelStep{
			{"feat(core)%beta!: breaking", ""},
			{"cancel(core): not yet", ""},
			{"feat(core)%beta!: breaking, landed again", ""},
		}, "0.1.0 -> 1.0.0-beta.0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			res := planPolyrepoCancel(t, c.steps)
			require.Zero(t, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
			assert.Equal(t, c.version, harness.GraphLine(res.Events, "core").Str("version"))
			assert.False(t, harness.IsCodePresent(res.Events, "E195"))
		})
	}
}
