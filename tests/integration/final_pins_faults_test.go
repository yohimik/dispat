// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Final production-review faults around transient fleet pins, the checks every
// native record transaction makes before it writes, and the fixed ref
// snapshot. These scenarios drive the compiled binary over real source/control
// repositories; only selected Git reads use GitFault.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

func rewriteFinalFleetConfig(t *testing.T, fleet finalFaultFleet, publish string, verify bool) {
	t.Helper()
	raw, err := os.ReadFile(fleet.control.Path("dispat.json"))
	require.NoError(t, err)
	var cfg map[string]any
	require.NoError(t, json.Unmarshal(raw, &cfg))
	scripts, ok := cfg["scripts"].(map[string]any)
	require.True(t, ok)
	scripts["publish"] = []string{publish}
	if verify {
		commit, ok := cfg["commit"].(map[string]any)
		require.True(t, ok)
		commit["verify"] = true
		overrides, ok := cfg["repositoryOverrides"].(map[string]any)
		require.True(t, ok)
		source, ok := overrides["lib-source"].(map[string]any)
		require.True(t, ok)
		sourceCommit, ok := source["commit"].(map[string]any)
		require.True(t, ok)
		sourceCommit["verify"] = true
	}
	writePolyrepoJSON(t, fleet.control, "dispat.json", cfg)
	fleet.control.Commit("chore: configure the final fault boundary")
	fleet.control.Git("push", "-q", "origin", "HEAD:refs/heads/"+harness.DefaultBranch)
}

const (
	finalPinReleaseTag  = "lib@0.1.0"
	finalPinTagRef      = "refs/tags/" + finalPinReleaseTag
	finalPinReceiptRef  = "refs/dispat/receipts/" + finalPinReleaseTag
	finalPinPreparedRef = "refs/dispat/prepared/" + finalPinReleaseTag
)

func repairFinalPinRecord(t *testing.T, fleet finalFaultFleet, sourcePin string) {
	t.Helper()
	control := fleet.control
	const source = "sources/lib"
	branch := "refs/heads/" + harness.DefaultBranch
	receipt := remoteRefs(t, control, fleet.sourceRemote)[finalPinReceiptRef]
	require.NotEmpty(t, receipt, "the failed record must retain the exact publication receipt")
	require.Equal(t, receipt, control.Git("-C", source, "rev-parse", finalPinReceiptRef))
	require.Equal(t, fleet.sourceBefore, control.Git("-C", source, "rev-parse", finalPinReceiptRef+"^{commit}"))
	require.Equal(t, sourcePin, control.Git("-C", source, "rev-parse", "HEAD"))
	require.Equal(t, fleet.sourceBefore, control.Git("-C", source, "rev-parse", sourcePin+"^"))
	require.Equal(t, "chore(release): "+finalPinReleaseTag, control.Git("-C", source, "log", "-1", "--format=%s", sourcePin))
	prepared := control.Git("-C", source, "for-each-ref", "--format=%(objectname)", finalPinPreparedRef)
	if control.Git("-C", source, "tag", "--list", finalPinReleaseTag) == "" {
		control.Git("-C", source, "tag", "-a", finalPinReleaseTag, "-m", "release "+finalPinReleaseTag, sourcePin)
	}
	require.Equal(t, sourcePin, control.Git("-C", source, "rev-parse", finalPinTagRef+"^{commit}"))
	control.Git("-C", source, "push", "-q", "--atomic", "origin", "HEAD:"+branch, finalPinTagRef+":"+finalPinTagRef)
	require.Equal(t, sourcePin, control.Git("-C", fleet.sourceRemote, "rev-parse", branch))
	require.Equal(t, sourcePin, control.Git("-C", fleet.sourceRemote, "rev-parse", finalPinTagRef+"^{commit}"))
	require.Equal(t, control.Git("-C", source, "rev-parse", finalPinTagRef),
		control.Git("-C", fleet.sourceRemote, "rev-parse", finalPinTagRef))
	control.Git("add", "sources/lib")
	control.Git("commit", "-q", "-m", "chore(release): repair lib@0.1.0 checkpoint")
	control.Git("push", "-q", "origin", "HEAD:"+branch)
	require.Equal(t, sourcePin, control.Git("-C", fleet.controlRemote, "rev-parse", branch+":"+source))

	if prepared == "" {
		refused := control.Release()
		require.NotZero(t, refused.Code, "an unbound later tag must be refused\nstdout:\n%s\nstderr:\n%s", refused.Stdout, refused.Stderr)
		require.Contains(t, refused.Stdout+refused.Stderr, "no prepared finalization binds it; receipt kept")
		require.Equal(t, 1, finalPublishCount(t, control))
		require.Equal(t, receipt, remoteRefs(t, control, fleet.sourceRemote)[finalPinReceiptRef])
		require.Equal(t, receipt, control.Git("-C", source, "rev-parse", finalPinReceiptRef))
		require.Equal(t, sourcePin, control.Git("-C", fleet.sourceRemote, "rev-parse", finalPinTagRef+"^{commit}"))
		require.Equal(t, sourcePin, control.Git("-C", fleet.controlRemote, "rev-parse", branch+":"+source))

		// The reviewed branch, tag and checkpoint now verify. Retire only
		// the receipt we observed, refusing even a concurrent replacement.
		control.Git("-C", source, "push", "-q", "--force-with-lease="+finalPinReceiptRef+":"+receipt,
			"origin", ":"+finalPinReceiptRef)
		control.Git("-C", source, "update-ref", "-d", finalPinReceiptRef, receipt)
	}

	retry := control.Release()
	require.Equal(t, 0, retry.Code, "stdout:\n%s\nstderr:\n%s", retry.Stdout, retry.Stderr)
	assert.Equal(t, 1, finalPublishCount(t, control),
		"the repaired immutable record prevents a second upload")
	assert.Equal(t, sourcePin, control.Git("rev-parse", "HEAD:sources/lib"))
	assert.Empty(t, remoteRefs(t, control, fleet.sourceRemote)[finalPinReceiptRef])
	assert.Empty(t, control.Git("-C", source, "for-each-ref", "--format=%(objectname)", finalPinReceiptRef))
}

// TestFinalLivePinWriteFaultsStopBeforeTagAndCheckpoint: publication has
// completed when the source recorder commits and atomically advertises that
// revision to later legs. If the private coordinator becomes unwritable or
// its destination is replaced by a directory, the commit remains reviewable
// but no tag or control checkpoint may claim the incomplete transaction.
// Retry refuses an unbound later tag. Reviewed record repair and retirement of
// the exact receipt make retry a publication no-op.
func TestFinalLivePinWriteFaultsStopBeforeTagAndCheckpoint(t *testing.T) {
	digest := sha256.Sum256([]byte("lib-source"))
	pinName := hex.EncodeToString(digest[:]) + ".pin"
	for _, tc := range []struct {
		name, sabotage string
		restore        func(*testing.T, string)
	}{
		{
			name:     "coordinator becomes unwritable",
			sabotage: `chmod 500 "$DISPAT_INTERNAL_WORKSPACE_LIVE_PINS"`,
			restore: func(t *testing.T, dir string) {
				t.Helper()
				if _, err := os.Stat(dir); err == nil {
					require.NoError(t, os.Chmod(dir, 0o700))
				}
			},
		},
		{
			name:     "atomic destination becomes a directory",
			sabotage: `mkdir "$DISPAT_INTERNAL_WORKSPACE_LIVE_PINS/` + pinName + `"`,
			restore:  func(*testing.T, string) {},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fleet := newFinalFaultFleet(t)
			control := fleet.control
			publish := `printf '%s\n' "$DISPAT_INTERNAL_WORKSPACE_LIVE_PINS" > ../../../../live-pin-path; ` +
				`printf 'published\n' >> ../../publish-count; ` + tc.sabotage
			rewriteFinalFleetConfig(t, fleet, publish, false)
			controlBefore := control.Git("rev-parse", "HEAD")

			failed := control.Release()
			require.NotZero(t, failed.Code, "stdout:\n%s\nstderr:\n%s", failed.Stdout, failed.Stderr)
			combined := failed.Stdout + failed.Stderr
			assert.True(t, harness.IsCodePresent(failed.Events, "E335"), "stdout:\n%s", failed.Stdout)
			assert.Contains(t, combined, "source release commit failed")
			assert.Contains(t, failed.Stdout, `"status":"published"`)
			assert.Equal(t, 1, finalPublishCount(t, control))
			sourceAfter := control.Git("-C", "sources/lib", "rev-parse", "HEAD")
			require.NotEqual(t, fleet.sourceBefore, sourceAfter, "the truthful source commit survives")
			assert.Empty(t, polyrepoTags(control, "sources/lib"), "no tag may outrun the failed live pin")
			assert.Empty(t, remoteRefs(t, control, fleet.sourceRemote)[finalPinTagRef])
			assert.Empty(t, control.Git("-C", "sources/lib", "for-each-ref", "--format=%(objectname)", finalPinPreparedRef))
			assert.Equal(t, fleet.sourceBefore, control.Git("rev-parse", "HEAD:sources/lib"))
			assert.Equal(t, controlBefore, control.Git("rev-parse", "HEAD"))

			path, err := os.ReadFile(control.Path("live-pin-path"))
			require.NoError(t, err)
			tc.restore(t, strings.TrimSpace(string(path)))
			repairFinalPinRecord(t, fleet, sourceAfter)
		})
	}
}

// TestFinalMutationCommonDirectoryFailureRefusesBeforePlanning: every snapshot
// and record transaction is serialized by the repository's Git common
// directory, so the first one of a run has to resolve it. Git failing to
// answer is a repository dispat cannot serialize; release must report E330
// before planning or publication and recover cleanly once Git answers again.
func TestFinalMutationCommonDirectoryFailureRefusesBeforePlanning(t *testing.T) {
	fleet := newFinalFaultFleet(t)
	control := fleet.control
	sourceRoot := filepath.Join(canonicalRoot(t, control), "sources", "lib")
	fault := harness.NewGitFault(t, harness.GitFault{
		Pattern: "*-C " + sourceRoot + " *rev-parse --path-format=absolute --git-common-dir*",
		Code:    128,
	})

	failed := control.CommandEnv(fault.Env())
	require.NotZero(t, failed.Code, "stdout:\n%s\nstderr:\n%s", failed.Stdout, failed.Stderr)
	combined := failed.Stdout + failed.Stderr
	assert.True(t, harness.IsCodePresent(failed.Events, "E330"), "stdout:\n%s", failed.Stdout)
	assert.Contains(t, combined, "resolving Git common directory")
	assert.Contains(t, combined, harness.GitFaultMarker)
	assert.Equal(t, 1, fault.Matches())
	assert.NotContains(t, combined, "release plan ready")
	assert.NoFileExists(t, control.Path("sources", "lib", "publish-count"))
	assert.Empty(t, polyrepoTags(control, "sources/lib"))
	assert.Equal(t, fleet.sourceBefore, control.Git("rev-parse", "HEAD:sources/lib"))

	retry := control.Release()
	require.Equal(t, 0, retry.Code, "stdout:\n%s\nstderr:\n%s", retry.Stdout, retry.Stderr)
	assert.Equal(t, 1, finalPublishCount(t, control))
}

// TestFinalImmutableBaselineRefDriftNeedsExactRepair: an immutable baseline is
// part of the fixed snapshot as a ref object, not only as a peeled commit. A
// hook deleting it or replacing its annotation while retaining the same
// commit must stop publication. Restoring the exact original tag object makes
// the unchanged plan safe to run once.
func TestFinalImmutableBaselineRefDriftNeedsExactRepair(t *testing.T) {
	for _, tc := range []struct {
		name, hook, want string
	}{
		{name: "baseline deleted", hook: "git tag -d lib@1.0.0", want: "was deleted"},
		{name: "annotation replaced at the same commit",
			hook: "git tag -f -a lib@1.0.0 -m replacement HEAD~1", want: "moved from"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := harness.New(t)
			source.SeedPackage("packages", "lib")
			source.Commit("feat(lib): baseline")
			source.Git("tag", "-a", "lib@1.0.0", "-m", "original baseline")
			source.WriteFile("packages/lib/next.txt", "next\n")
			source.Commit("feat(lib): next feature")
			control := harness.New(t)
			addPolyrepoSource(t, control, "lib-source", "sources/lib", source)
			cfg := polyrepoFile()
			cfg["concurrency"] = []int{1}
			cfg["spaces"] = centralSpaces(map[string]string{"libs": "sources/lib/packages"})
			cfg["scripts"] = map[string]any{
				"build": []string{"echo building"}, "drift": []string{tc.hook},
				"publish": []string{"printf 'published\\n' >> ../../publish-count"},
			}
			cfg["flow"] = map[string]any{
				"build": []string{"build"}, "beforePublish": []string{"drift"}, "publish": []string{"publish"},
			}
			writePolyrepoJSON(t, control, "dispat.json", cfg)
			control.Commit("chore: configure exact baseline drift")
			originalTagObject := control.Git("-C", "sources/lib", "rev-parse", "refs/tags/lib@1.0.0")

			failed := control.Release()
			require.NotZero(t, failed.Code, "stdout:\n%s\nstderr:\n%s", failed.Stdout, failed.Stderr)
			combined := failed.Stdout + failed.Stderr
			assert.True(t, harness.IsCodePresent(failed.Events, "E330"), "stdout:\n%s", failed.Stdout)
			assert.Contains(t, combined, "relevant tag lib@1.0.0")
			assert.Contains(t, combined, tc.want)
			assert.NoFileExists(t, control.Path("sources", "lib", "publish-count"))
			assert.NotContains(t, polyrepoTags(control, "sources/lib"), "lib@1.1.0")

			control.Git("-C", "sources/lib", "update-ref", "refs/tags/lib@1.0.0", originalTagObject)
			cfg["flow"] = map[string]any{
				"build": []string{"build"}, "publish": []string{"publish"},
			}
			writePolyrepoJSON(t, control, "dispat.json", cfg)
			control.Commit("chore: remove the completed drift probe")
			retry := control.Release()
			require.Equal(t, 0, retry.Code, "stdout:\n%s\nstderr:\n%s", retry.Stdout, retry.Stderr)
			assert.Equal(t, 1, finalPublishCount(t, control))
			assert.Contains(t, polyrepoTags(control, "sources/lib"), "lib@1.1.0")
		})
	}
}

// TestFinalSourceRecordPreflightGitFaultsRefuseBeforePublication: a pushable
// source has to prove its branch, remote position, and release paths before
// package work. Failure of any inquiry leaves every repository unchanged; a
// healthy retry then publishes and records exactly once.
func TestFinalSourceRecordPreflightGitFaultsRefuseBeforePublication(t *testing.T) {
	for _, tc := range []struct {
		name, pattern string
	}{
		{name: "current branch", pattern: "*rev-parse --abbrev-ref HEAD*"},
		{name: "remote position", pattern: "*ls-remote origin refs/heads/" + harness.DefaultBranch + "*"},
		{name: "release paths", pattern: "*status --porcelain=v1 -z --untracked-files=all --*"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fleet := newFinalFaultFleet(t)
			rewriteFinalFleetConfig(t, fleet, "printf 'published\\n' >> ../../publish-count", true)
			control := fleet.control
			sourceRoot := filepath.Join(canonicalRoot(t, control), "sources", "lib")
			beforeControl := control.Git("rev-parse", "HEAD")
			fault := harness.NewGitFault(t, harness.GitFault{
				Pattern: "*-C " + sourceRoot + " *" + tc.pattern,
			})

			failed := control.CommandEnv(fault.Env())
			require.NotZero(t, failed.Code, "stdout:\n%s\nstderr:\n%s", failed.Stdout, failed.Stderr)
			combined := failed.Stdout + failed.Stderr
			assert.Contains(t, combined, harness.GitFaultMarker)
			assert.Equal(t, 1, fault.Matches())
			assert.NotContains(t, combined, `"status":"published"`)
			assert.NoFileExists(t, control.Path("sources", "lib", "publish-count"))
			assert.Empty(t, polyrepoTags(control, "sources/lib"))
			assert.Equal(t, fleet.sourceBefore, control.Git("rev-parse", "HEAD:sources/lib"))
			assert.Equal(t, beforeControl, control.Git("rev-parse", "HEAD"))

			retry := control.Release()
			require.Equal(t, 0, retry.Code, "stdout:\n%s\nstderr:\n%s", retry.Stdout, retry.Stderr)
			assert.Equal(t, 1, finalPublishCount(t, control))
		})
	}
}

// The fixed fleet snapshot must lock the real Git common directory before it
// plans or publishes. A successful but malformed rev-parse reply must not
// redirect that lock to the worktree or turn an absent directory into an
// apparently valid publication boundary.
func TestFinalMutationCommonDirectoryRepliesRefuseBeforePublication(t *testing.T) {
	for _, tc := range []struct {
		name, reply, want string
	}{
		{name: "empty reply", reply: "\n", want: "empty common directory"},
		{name: "missing absolute directory", reply: filepath.Join(t.TempDir(), "missing-git-common"), want: "resolving Git common directory path"},
		{name: "relative worktree directory", reply: ".", want: "absolute Git common directory"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fleet := newFinalFaultFleet(t)
			control := fleet.control
			sourceRoot := filepath.Join(canonicalRoot(t, control), "sources", "lib")
			controlBefore := control.Git("rev-parse", "HEAD")
			fault := harness.NewGitFault(t, harness.GitFault{
				Pattern: "*-C " + sourceRoot + " *rev-parse --path-format=absolute --git-common-dir*",
				Output:  tc.reply,
			})

			failed := control.CommandEnv(fault.Env())
			require.NotZero(t, failed.Code, "stdout:\n%s\nstderr:\n%s", failed.Stdout, failed.Stderr)
			combined := failed.Stdout + failed.Stderr
			assert.Contains(t, combined, tc.want)
			assert.Equal(t, 1, fault.Matches())
			assert.NoFileExists(t, control.Path("sources", "lib", "publish-count"))
			assert.Empty(t, polyrepoTags(control, "sources/lib"))
			assert.Equal(t, fleet.sourceBefore, control.Git("rev-parse", "HEAD:sources/lib"))
			assert.Equal(t, controlBefore, control.Git("rev-parse", "HEAD"))

			retry := control.Release()
			require.Equal(t, 0, retry.Code, "stdout:\n%s\nstderr:\n%s", retry.Stdout, retry.Stderr)
			assert.Equal(t, 1, finalPublishCount(t, control))
		})
	}
}

// TestFinalSourceChangeAfterPublicationLeavesNoFalseRecord: the fixed snapshot
// was valid when package work began, but something commits into the source
// after upload and before native recording. The release commit re-proves the
// head the run expects before it writes, so the package is already published
// yet no source release commit, tag, or checkpoint can be written. Once the
// unplanned commit is removed, retry records the receipt's exact target.
func TestFinalSourceChangeAfterPublicationLeavesNoFalseRecord(t *testing.T) {
	fleet := newFinalFaultFleet(t)
	control := fleet.control
	publish := `printf 'published\n' >> ../../publish-count; ` +
		`git -c user.name=intruder -c user.email=intruder@dispat.test ` +
		`commit -q --allow-empty -m 'chore(lib): an unplanned source commit'`
	rewriteFinalFleetConfig(t, fleet, publish, false)
	controlBefore := control.Git("rev-parse", "HEAD")

	failed := control.Release()
	require.NotZero(t, failed.Code, "stdout:\n%s\nstderr:\n%s", failed.Stdout, failed.Stderr)
	combined := failed.Stdout + failed.Stderr
	assert.True(t, harness.IsCodePresent(failed.Events, "E335"), "stdout:\n%s", failed.Stdout)
	assert.Contains(t, combined, "repository changed after planning")
	assert.Contains(t, failed.Stdout, `"status":"published"`)
	assert.Equal(t, 1, finalPublishCount(t, control))
	assert.Equal(t, "chore(lib): an unplanned source commit",
		control.Git("-C", "sources/lib", "log", "-1", "--format=%s"), "no release commit follows the change")
	assert.Equal(t, fleet.sourceBefore, control.Git("-C", "sources/lib", "rev-parse", "HEAD~1"))
	assert.Empty(t, polyrepoTags(control, "sources/lib"))
	assert.Equal(t, fleet.sourceBefore, control.Git("rev-parse", "HEAD:sources/lib"))
	assert.Equal(t, controlBefore, control.Git("rev-parse", "HEAD"))
	require.NotEmpty(t, remoteRefs(t, control, fleet.sourceRemote)[finalPinReceiptRef])
	target := control.Git("-C", fleet.sourceRemote, "rev-parse", finalPinReceiptRef+"^{commit}")
	require.Equal(t, fleet.sourceBefore, target)

	control.Git("-C", "sources/lib", "reset", "-q", "--hard", fleet.sourceBefore)
	_ = os.Remove(control.Path("sources", "lib", "packages", "lib", "CHANGELOG.md"))
	rewriteFinalFleetConfig(t, fleet, "printf 'published\\n' >> ../../publish-count", false)
	retry := control.Release()
	require.Equal(t, 0, retry.Code, "stdout:\n%s\nstderr:\n%s", retry.Stdout, retry.Stderr)
	requireDiagnostic(t, retry, "W246")
	assert.Equal(t, 1, finalPublishCount(t, control), "the durable receipt prevents a second upload")
	assert.Equal(t, target, control.Git("-C", fleet.sourceRemote, "rev-parse", finalPinTagRef+"^{commit}"))
	assert.Equal(t, target, control.Git("rev-parse", "HEAD:sources/lib"))
	assert.Empty(t, remoteRefs(t, control, fleet.sourceRemote)[finalPinReceiptRef])
}

// TestFinalSourceTagWriteFaultKeepsCommitBelowTheCheckpoint: the source
// release commit is already truthful when Git refuses its immutable tag. The
// control gitlink must remain old. Explicitly publishing that exact commit and
// checkpoint makes retry a no-op instead of uploading the package again.
func TestFinalSourceTagWriteFaultKeepsCommitBelowTheCheckpoint(t *testing.T) {
	fleet := newFinalFaultFleet(t)
	control := fleet.control
	sourceRoot := filepath.Join(canonicalRoot(t, control), "sources", "lib")
	controlBefore := control.Git("rev-parse", "HEAD")
	fault := harness.NewGitFault(t, harness.GitFault{
		Pattern: "*-C " + sourceRoot + " *tag *-a lib@0.1.0*",
	})

	failed := control.CommandEnv(fault.Env())
	require.NotZero(t, failed.Code, "stdout:\n%s\nstderr:\n%s", failed.Stdout, failed.Stderr)
	combined := failed.Stdout + failed.Stderr
	assert.Contains(t, combined, harness.GitFaultMarker)
	assert.True(t, harness.IsCodePresent(failed.Events, "E335"), "stdout:\n%s", failed.Stdout)
	assert.Contains(t, failed.Stdout, `"status":"published"`)
	assert.Equal(t, 1, fault.Matches())
	assert.Equal(t, 1, finalPublishCount(t, control))
	sourceAfter := control.Git("-C", "sources/lib", "rev-parse", "HEAD")
	require.NotEqual(t, fleet.sourceBefore, sourceAfter)
	assert.Empty(t, polyrepoTags(control, "sources/lib"))
	assert.Equal(t, fleet.sourceBefore, control.Git("rev-parse", "HEAD:sources/lib"))
	assert.Equal(t, controlBefore, control.Git("rev-parse", "HEAD"))

	repairFinalPinRecord(t, fleet, sourceAfter)
}

// TestFinalCheckpointControlChangePreservesTheRemoteSource: the source commit,
// tag, branch, and live pin are durable before the source afterPush hook
// commits into the control repository. The checkpoint re-proves the control
// head the run expects before it writes, so it fails without advancing the
// gitlink. Repairing that one gitlink and retrying does not republish the
// source.
func TestFinalCheckpointControlChangePreservesTheRemoteSource(t *testing.T) {
	fleet := newFinalFaultFleet(t)
	control := fleet.control
	raw, err := os.ReadFile(control.Path("dispat.json"))
	require.NoError(t, err)
	var cfg map[string]any
	require.NoError(t, json.Unmarshal(raw, &cfg))
	scripts := cfg["scripts"].(map[string]any)
	scripts["move-control"] = []string{
		`git -C ` + harness.ShQuote(control.Root) + ` -c user.name=intruder -c user.email=intruder@dispat.test ` +
			`commit -q --allow-empty -m 'chore: an unplanned control commit'`,
	}
	cfg["run"] = map[string]any{"afterPush": []string{"move-control"}}
	writePolyrepoJSON(t, control, "dispat.json", cfg)
	control.Commit("chore: configure a control change during the record")
	control.Git("push", "-q", "origin", "HEAD:refs/heads/"+harness.DefaultBranch)
	controlBefore := control.Git("rev-parse", "HEAD")

	failed := control.Release()
	require.NotZero(t, failed.Code, "stdout:\n%s\nstderr:\n%s", failed.Stdout, failed.Stderr)
	combined := failed.Stdout + failed.Stderr
	assert.True(t, harness.IsCodePresent(failed.Events, "E335"), "stdout:\n%s", failed.Stdout)
	assert.Contains(t, combined, "control checkpoint failed")
	assert.Contains(t, combined, "repository changed after planning")
	assert.Equal(t, 1, finalPublishCount(t, control))
	sourceAfter := control.Git("-C", "sources/lib", "rev-parse", "HEAD")
	assert.Equal(t, sourceAfter, control.Git("-C", fleet.sourceRemote, "rev-parse", "lib@0.1.0^{commit}"))
	assert.Equal(t, sourceAfter,
		control.Git("-C", fleet.sourceRemote, "rev-parse", "refs/heads/"+harness.DefaultBranch))
	assert.Equal(t, fleet.sourceBefore, control.Git("rev-parse", "HEAD:sources/lib"))
	assert.Equal(t, "chore: an unplanned control commit", control.Git("log", "-1", "--format=%s"),
		"no checkpoint follows the change")
	assert.Equal(t, controlBefore, control.Git("rev-parse", "HEAD~1"))

	control.Git("add", "sources/lib")
	control.Git("commit", "-q", "-m", "chore(release): repair lib@0.1.0 checkpoint")
	control.Git("push", "-q", "origin", "HEAD:refs/heads/"+harness.DefaultBranch)
	retry := control.Release()
	require.Equal(t, 0, retry.Code, "stdout:\n%s\nstderr:\n%s", retry.Stdout, retry.Stderr)
	assert.Equal(t, 1, finalPublishCount(t, control))
}
