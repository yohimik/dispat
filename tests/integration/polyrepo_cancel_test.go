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

// TestPolyrepoCancelReadsReleaseTagsInTheControlRepository: the breaking unit
// beta.0 shipped, and the cancel after it, are commits of the control
// repository, a second repository the package's windows cover beside its
// source. beta.0's and beta.1's tags are read there at the control revision
// each release carried, so beta.0 shipped the unit without the cancel and
// the train continues after beta.1, as in one repository.
func TestPolyrepoCancelReadsReleaseTagsInTheControlRepository(t *testing.T) {
	f := finalPolyrepo(t)
	// A release's checkpoint in the control repository names its tag and moves
	// the source's gitlink to the tagged commit, which is how the control
	// revision the release carried is proved.
	sourceStep := func(message, tag string) {
		f.control.WriteFile("sources/lib/packages/core/step.txt", message+"\n")
		commitPolyrepoSource(t, f.control, "sources/lib", message)
		if tag == "" {
			checkpointPolyrepoSource(t, f.control, "sources/lib")
			return
		}
		f.control.Git("-C", "sources/lib", "tag", "-a", "core@"+tag, "-m", "release record")
		f.control.Git("add", "sources/lib")
		f.control.Git("commit", "-q", "-m", "chore(release): core@"+tag)
	}
	sourceStep("chore(core): cut the stable release", "0.1.0")
	f.control.CommitEmpty("feat(core)%beta!: breaking, written in the control repository")
	sourceStep("chore(core): cut beta.0", "1.0.0-beta.0")
	f.control.CommitEmpty("cancel(core): too late, in the control repository")
	sourceStep("fix(core)%beta: two", "1.0.0-beta.1")
	sourceStep("fix(core)%beta: three", "")

	res := f.control.Status()
	require.Zero(t, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.Equal(t, "1.0.0-beta.1 -> 1.0.0-beta.2", harness.GraphLine(res.Events, "core").Str("version"))
	assert.False(t, harness.IsCodePresent(res.Events, "E195"))
}
