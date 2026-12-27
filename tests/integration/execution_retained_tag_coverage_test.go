// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	retainedTagPreflightSeconds      = 10
	retainedTagTaskSeconds           = 30
	retainedTagWorkerIdleSeconds     = 90
	retainedTagReleaseFailureCode    = 1
	retainedTagGitFailureCode        = 128
	retainedTagRefsPrefix            = "refs/tags/"
	retainedTagLocalPublishScript    = `printf 'probe-publish %s %s\n' "$DISPAT_PACKAGE" "${DISPAT_EXECUTION_NODE:-orchestrator}" >> "$DISPAT_IT_EXECUTION_LOG"`
	retainedTagPublishLine           = "probe-publish core orchestrator\n"
	retainedTagOtherCommitMessage    = "different target for a split remote reply"
	retainedTagReplacementAnnotation = "a different annotation on the same release commit"
	retainedTagMismatchFormat        = "retained release tag %s differs from signed effect"
	retainedTargetMismatchFormat     = "retained release target %s differs from signed effect"
	retainedTagObjectQueryPattern    = "*ls-remote --tags -- * %s"
	retainedTagTargetQueryPattern    = "*ls-remote -- * %s %s^{}"
	retainedTagSplitReplyFormat      = "%s\t%s\n%s\t%s^{}\n"
)

// An exact pushed tag is the surviving record when a completed run has
// retired its receipt. A retry must preserve its release exclusion whenever
// the remote no longer proves both the object and its peeled target.
func TestExecutionRetainedReleaseRequiresExactPushedTag(t *testing.T) {
	skipDistributedModeOnWindows(t)
	rig := newExecutionRig(t, func(cfg *models.File) {
		cfg.Execution.Timeouts = &models.ExecutionTimeoutsConfig{
			Preflight: retainedTagPreflightSeconds, Task: retainedTagTaskSeconds,
		}
		cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker, Publish: models.RunOnlyOrchestrator}
		cfg.Commit = &models.CommitConfig{Push: true}
		cfg.Scripts["build"] = models.Script{executionRecordingScript}
		cfg.Scripts["publish"] = models.Script{retainedTagLocalPublishScript}
	})
	peer := rig.startWorker(executionWorkerConfig(rig.mailbox), retainedTagWorkerIdleSeconds)
	defer peer.stop(t)

	first := rig.release()
	require.Zero(t, first.Code, "initial release:\n%s\n%s", first.Stdout, first.Stderr)
	tags := rig.repo.TagList()
	require.Len(t, tags, 1)
	tag := tags[0]
	tagRef := retainedTagRefsPrefix + tag
	tagObject := strings.TrimSpace(rig.repo.Git("rev-parse", tagRef))
	require.Equal(t, tagObject, strings.TrimSpace(bareGit(t, rig.origin, "rev-parse", tagRef)))
	target := strings.TrimSpace(bareGit(t, rig.origin, "rev-parse", tagRef+"^{}"))
	otherTarget := strings.TrimSpace(bareGit(t, rig.origin, "commit-tree", target+"^{tree}",
		"-p", target, "-m", retainedTagOtherCommitMessage))
	require.NotEqual(t, target, otherTarget)

	scriptLog, err := os.ReadFile(rig.builds)
	require.NoError(t, err)
	require.Equal(t, executionNode, rig.nodesByPackage()["core"])
	require.Equal(t, 1, strings.Count(string(scriptLog), retainedTagPublishLine))
	signedTips := bareGit(t, rig.mailbox, "show-ref", "--heads")
	require.Contains(t, signedTips, "refs/heads/dispat-ledger-")

	run := journalRetainedRun(t, rig)
	var saved struct {
		PreparedLocks map[string]struct {
			Object string `json:"object"`
		} `json:"preparedLocks"`
	}
	require.NoError(t, json.Unmarshal(run.original, &saved))
	require.Len(t, saved.PreparedLocks, 1)
	lock := saved.PreparedLocks[""].Object
	require.NotEmpty(t, lock)
	lockRef := retainedTagRefsPrefix + lockTag
	bareGit(t, rig.origin, "update-ref", lockRef, lock)

	for _, test := range []struct {
		name    string
		damage  func(*testing.T)
		fault   harness.GitFault
		refusal string
	}{
		{
			name: "missing pushed tag",
			damage: func(t *testing.T) {
				bareGit(t, rig.origin, "update-ref", "-d", tagRef)
			},
			refusal: fmt.Sprintf(retainedTagMismatchFormat, tag),
		},
		{
			name: "different annotation on the same commit",
			damage: func(t *testing.T) {
				bareGit(t, rig.origin, "tag", "-f", "-a", "-m", retainedTagReplacementAnnotation, tag, target)
				require.NotEqual(t, tagObject, strings.TrimSpace(bareGit(t, rig.origin, "rev-parse", tagRef)))
				require.Equal(t, target, strings.TrimSpace(bareGit(t, rig.origin, "rev-parse", tagRef+"^{}")))
			},
			refusal: fmt.Sprintf(retainedTagMismatchFormat, tag),
		},
		{
			name: "object lookup unavailable",
			fault: harness.GitFault{
				Pattern: fmt.Sprintf(retainedTagObjectQueryPattern, tagRef),
				Code:    retainedTagGitFailureCode,
			},
			refusal: fmt.Sprintf(retainedTagMismatchFormat, tag) + ":",
		},
		{
			name: "target lookup unavailable",
			fault: harness.GitFault{
				Pattern: fmt.Sprintf(retainedTagTargetQueryPattern, tagRef, tagRef),
				Code:    retainedTagGitFailureCode,
			},
			refusal: fmt.Sprintf(retainedTargetMismatchFormat, tag) + ":",
		},
		{
			name: "inconsistent peeled target after matching tag object",
			fault: harness.GitFault{
				Pattern: fmt.Sprintf(retainedTagTargetQueryPattern, tagRef, tagRef),
				After:   true,
				Output:  fmt.Sprintf(retainedTagSplitReplyFormat, tagObject, tagRef, otherTarget, tagRef),
			},
			refusal: fmt.Sprintf(retainedTargetMismatchFormat, tag),
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			if test.damage != nil {
				test.damage(t)
				t.Cleanup(func() { bareGit(t, rig.origin, "update-ref", tagRef, tagObject) })
			}
			remoteTags := bareGit(t, rig.origin, "show-ref", "--tags")
			var env []string
			var fault *harness.GitFault
			if test.fault.Pattern != "" {
				fault = harness.NewGitFault(t, test.fault)
				env = fault.Env()
			}
			res := rig.release(env...)
			require.Equal(t, retainedTagReleaseFailureCode, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
			journalRequireRefusal(t, res.Stdout+res.Stderr, test.refusal)
			if fault != nil {
				require.Equal(t, 1, fault.Matches(), "%s", fault.Record())
			}

			active, err := os.ReadFile(run.locator)
			require.NoError(t, err)
			require.Equal(t, run.id, string(active), "the previous run still owns exclusion")
			identity, err := os.ReadFile(run.identity)
			require.NoError(t, err)
			require.Equal(t, run.original, identity)
			require.Equal(t, lock, lockObject(t, rig.origin))
			require.Equal(t, remoteTags, bareGit(t, rig.origin, "show-ref", "--tags"))
			require.Equal(t, tagObject, strings.TrimSpace(rig.repo.Git("rev-parse", tagRef)))
			require.Equal(t, signedTips, bareGit(t, rig.mailbox, "show-ref", "--heads"))
			after, err := os.ReadFile(rig.builds)
			require.NoError(t, err)
			require.Equal(t, scriptLog, after, "a refusal must not build or publish again")
		})
	}

	retry := rig.release()
	require.Zero(t, retry.Code, "retry with the exact native record:\n%s\n%s", retry.Stdout, retry.Stderr)
	require.NoFileExists(t, run.locator)
	require.False(t, remoteHoldsLock(t, rig.origin))
	require.Equal(t, tagObject, strings.TrimSpace(bareGit(t, rig.origin, "rev-parse", tagRef)))
	require.Equal(t, signedTips, bareGit(t, rig.mailbox, "show-ref", "--heads"))
	after, err := os.ReadFile(rig.builds)
	require.NoError(t, err)
	require.Equal(t, scriptLog, after, "verified recovery must not build or publish again")
}
