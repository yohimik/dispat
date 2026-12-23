// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// A task's checkout is made ahead of its claim only where git runs nothing
// configured.
//
// A node may add a claimed task's worktrees while it publishes its pending
// ref and reads the task branch again, because adding them runs no program
// of the task's. Where the node's git configuration could run one, such as
// a hook in the folder its core.hooksPath names, the checkout is made only once the claim is confirmed, as it always was.
// The hook below records whether the node's pending ref was in the mailbox
// when git ran it.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
)

const (
	// checkoutAheadMailboxEnv names the mailbox the hook reads.
	checkoutAheadMailboxEnv = "DISPAT_IT_CHECKOUT_MAILBOX"
	// checkoutAheadHookLogEnv names the file the hook appends to.
	checkoutAheadHookLogEnv = "DISPAT_IT_CHECKOUT_HOOK_LOG"
	// checkoutAheadHook is a post-checkout hook that records whether a
	// pending ref of the node was in the mailbox when git ran it: the ref
	// the node publishes once its claim was accepted, before its task may
	// start.
	checkoutAheadHook = `#!/bin/sh
if git --git-dir="$` + checkoutAheadMailboxEnv + `" for-each-ref --format=x 'refs/heads/dispat-pending-*' | grep -q x; then
	echo confirmed >> "$` + checkoutAheadHookLogEnv + `"
else
	echo early >> "$` + checkoutAheadHookLogEnv + `"
fi
`
	checkoutAheadHookName      = "post-checkout"
	checkoutAheadHookMode      = 0o755
	checkoutAheadConfigMode    = 0o644
	checkoutAheadConfirmedLine = "confirmed"
	checkoutAheadConfigFormat  = "[core]\n\thooksPath = %s\n"
)

// checkoutAheadHooks is one way the node's configuration has git run a hook
// when it adds a task's worktree.
type checkoutAheadHooks struct {
	name string
	// arrange answers the hooks path the node's global configuration names,
	// after putting the hook where that path leads.
	arrange func(t *testing.T) string
}

var checkoutAheadHookPlaces = []checkoutAheadHooks{
	{
		name: "an absolute core.hooksPath",
		arrange: func(t *testing.T) string {
			folder := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(folder, checkoutAheadHookName), []byte(checkoutAheadHook),
				checkoutAheadHookMode))
			return folder
		},
	},
}

// TestExecutionCheckoutAheadWaitsForTheClaimWhereGitCouldRunCode: on a node
// whose git configuration names a hooks folder holding a post-checkout
// hook, the post-checkout
// hook that adding the task's worktree runs runs only after the node's
// pending ref is in the mailbox, every time, and the task still runs there
// and the sweep ends with exit 0.
func TestExecutionCheckoutAheadWaitsForTheClaimWhereGitCouldRunCode(t *testing.T) {
	for _, place := range checkoutAheadHookPlaces {
		t.Run(place.name, func(t *testing.T) {
			rig := newExecutionRig(t, func(cfg *models.File) {
				cfg.Scripts["tests"] = models.Script{executionRecordingScript}
				executionSweepPinnedToWorkers(cfg)
			})
			hooksPath := place.arrange(t)
			config := filepath.Join(t.TempDir(), "gitconfig")
			require.NoError(t, os.WriteFile(config, []byte(fmt.Sprintf(checkoutAheadConfigFormat, hooksPath)),
				checkoutAheadConfigMode))
			hookLog := filepath.Join(t.TempDir(), "hook.log")
			worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 0, "GIT_CONFIG_GLOBAL="+config,
				checkoutAheadMailboxEnv+"="+rig.mailbox, checkoutAheadHookLogEnv+"="+hookLog)
			result := rig.sweep(nil)
			replies := stopAll(t, []*executionWorker{worker})
			require.Equal(t, 0, result.Code, "stdout:\n%s\nstderr:\n%s\nworker:\n%s",
				result.Stdout, result.Stderr, replies[0].Stderr)
			assert.Equal(t, executionNode, rig.nodesByPackage()["core"], "the task ran on the worker")
			content, err := os.ReadFile(hookLog)
			require.NoError(t, err, "git ran the hook when it added the task's worktree\nworker:\n%s", replies[0].Stderr)
			lines := strings.Fields(string(content))
			require.NotEmpty(t, lines)
			for _, line := range lines {
				assert.Equal(t, checkoutAheadConfirmedLine, line,
					"the hook ran only once the node's pending ref was in the mailbox: %v", lines)
			}
		})
	}
}
