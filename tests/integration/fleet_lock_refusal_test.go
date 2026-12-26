// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

// TestFleetLockRefusalNamesEveryStrandedLock (B2): a killed fleet run can
// leave its lock on several remotes. The next run refuses in one error line
// that names every repository whose remote holds the lock, the remotes, the
// tag and what to do, the way a single repository's refusal does, so the
// fleet is cleared in one go rather than one failed run per repository. It
// deletes nobody's lock and builds nothing.
func TestFleetLockRefusalNamesEveryStrandedLock(t *testing.T) {
	control, _, aRemote, zRemote := lockedFleet(t, "echo ran > ../../../../build-ran")
	for _, remote := range []string{aRemote, zRemote} {
		bareGit(t, remote, "-c", "user.email=other@dispat.test", "-c", "user.name=other clone",
			"tag", "-a", lockTag, "-m", "left by a killed release", harness.DefaultBranch)
	}
	aHeld, zHeld := lockObject(t, aRemote), lockObject(t, zRemote)

	res := releaseLocked(control)
	assert.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	var refusals []harness.Event
	for _, event := range res.Events {
		if event.Str("level") == "error" {
			refusals = append(refusals, event)
		}
	}
	require.Len(t, refusals, 1, "one error line\nstdout:\n%s", res.Stdout)
	refusal := refusals[0]
	assert.Equal(t, "E336", refusal.Code())
	assert.Equal(t, "a-source", refusal.Str("repository"), "the repository that refused")
	assert.Equal(t, []string{"a-source", "z-source"}, eventStrings(refusal, "repositories"))
	assert.Len(t, eventStrings(refusal, "remotes"), 2)
	assert.Equal(t, lockTag, refusal.Str("tag"))
	assert.NotEmpty(t, refusal.Str("remote"))
	assert.Contains(t, refusal.Str("remedy"), "git push <remote> --delete "+lockTag)
	assert.Contains(t, refusal.Str("error"), "a release lock is held in repositories a-source, z-source")

	assert.Equal(t, aHeld, lockObject(t, aRemote), "nobody's lock is deleted")
	assert.Equal(t, zHeld, lockObject(t, zRemote))
	_, err := os.Stat(filepath.Join(filepath.Dir(control.Root), "build-ran"))
	assert.True(t, os.IsNotExist(err), "nothing is built")
}
