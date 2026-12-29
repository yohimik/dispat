// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	recoverySourceRepository  = "source"
	recoveryIntegrityIdentity = "sha512-original-artifact"
)

func TestWorkspacePreparedReceiptKeepsRefusedRecordsInTheirOwner(t *testing.T) {
	for _, scenario := range []struct {
		name      string
		fault     string
		wantError string
	}{
		{name: "unreadable marker", fault: "malformed", wantError: "is malformed"},
		{name: "missing local tag leaves receipt for original-target recovery", fault: "no-tag"},
		{name: "marker names another receipt", fault: "identity", wantError: "names another receipt"},
		{name: "checkout does not reach the preparation", fault: "unreachable", wantError: "does not reach"},
		{name: "export disagrees with prepared target", fault: "export", wantError: "not the commit its receipt allows"},
		{name: "local tag is at another target", fault: "local", wantError: "not its prepared target"},
		{name: "remote tag is at another target", fault: "remote", wantError: "not its prepared target"},
		{name: "remote refuses atomic settlement", fault: "atomic", wantError: "pushing the record an earlier run prepared"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			workspace, releasePlan, sourceRemote, controlRemote := interruptedWorkspaceRecordFixture(t)
			source := workspace.byName[recoverySourceRepository]
			rel := releasePlan.Releases["lib"]
			root := source.repo.Root
			planned := source.expectedHead
			recordGit(t, root, "commit", "--allow-empty", "-qm", "chore: record release")
			preparedHead := recordGit(t, root, "rev-parse", "HEAD")
			if scenario.fault == "export" {
				rel = pinnedRelease(rel, planned)
			}
			require.NoError(t, workspace.RecordDurably(t.Context(), rel))
			receipt, isHeld := workspace.heldReceipt(source, rel.TagName())
			require.True(t, isHeld)
			markerReceipt := receipt
			if scenario.fault == "identity" {
				markerReceipt.Object = planned
			}
			require.NoError(t, source.git.PrepareRelease(t.Context(), markerReceipt, preparedHead, preparedHead))
			switch scenario.fault {
			case "malformed":
				recordGit(t, root, "update-ref", recoveryPreparedRefPrefix+receipt.Tag, planned)
			case "unreachable":
				recordGit(t, root, "reset", "--hard", planned)
			case "remote":
				recordGit(t, sourceRemote, "tag", receipt.Tag, planned)
			case "atomic":
				recordGit(t, sourceRemote, "config", "receive.advertiseAtomic", "false")
			}
			if scenario.fault != "no-tag" {
				target := preparedHead
				if scenario.fault == "local" {
					target = planned
				}
				recordGit(t, root, "tag", receipt.Tag, target)
			}
			sourceBefore, localBefore := recoveryRefs(t, sourceRemote), recoveryRefs(t, root)
			controlBefore := recoveryRefs(t, controlRemote)
			head := recordGit(t, root, "rev-parse", "HEAD")
			remaining, isResumed, err := workspace.resumePrepared(t.Context(), source, head, []gitx.Receipt{receipt})
			require.False(t, isResumed)
			if scenario.wantError != "" {
				require.ErrorContains(t, err, scenario.wantError)
				require.ErrorContains(t, err, receipt.Tag)
				require.Empty(t, remaining)
				require.Equal(t, localBefore, recoveryRefs(t, root))
			} else {
				require.NoError(t, err)
				require.Equal(t, []gitx.Receipt{receipt}, remaining)
				require.Empty(t, recordGit(t, root, "for-each-ref", recoveryPreparedRefPrefix, "refs/tags"))
				require.Equal(t, receipt.Object, recordGit(t, root, "rev-parse", receipt.Ref()))
			}
			require.Equal(t, sourceBefore, recoveryRefs(t, sourceRemote))
			require.Equal(t, controlBefore, recoveryRefs(t, controlRemote))
		})
	}
}

func TestWorkspaceReplansOnlyAfterThePreparedSourceRecordIsDurable(t *testing.T) {
	workspace, releasePlan, sourceRemote, controlRemote := interruptedWorkspaceRecordFixture(t)
	source := workspace.byName[recoverySourceRepository]
	rel := releasePlan.Releases["lib"]
	require.NoError(t, workspace.RecordDurably(t.Context(), rel))
	receipt, isHeld := workspace.heldReceipt(source, rel.TagName())
	require.True(t, isHeld)

	root := source.repo.Root
	recordGit(t, root, "commit", "--allow-empty", "-qm", "chore: record release")
	preparedHead := recordGit(t, root, "rev-parse", "HEAD")
	require.NoError(t, source.git.PrepareRelease(t.Context(), receipt, preparedHead, preparedHead))
	recordGit(t, root, "tag", receipt.Tag, preparedHead)
	controlBefore := recoveryRefs(t, controlRemote)
	replanErr := errors.New("updated plan unavailable")
	replan := func(context.Context, ReleaseOptions) (*plan.Plan, error) {
		require.Equal(t, preparedHead, recordGit(t, sourceRemote, "rev-parse", "refs/tags/"+receipt.Tag+"^{commit}"))
		require.Equal(t, preparedHead, recordGit(t, sourceRemote, "rev-parse", recoveryBranchRef))
		require.Empty(t, recordGit(t, sourceRemote, "for-each-ref", gitx.ReceiptRefPrefix))
		require.Equal(t, controlBefore, recoveryRefs(t, controlRemote))
		return nil, replanErr
	}

	result, err := workspace.settleReceipts(t.Context(), ReleaseOptions{}, releasePlan, replan)
	require.ErrorIs(t, err, replanErr)
	require.Nil(t, result)
	require.Empty(t, recordGit(t, root, "for-each-ref", "refs/dispat"))
}

func TestWorkspaceReceiptUsesTheOwnerHeadAndExactExport(t *testing.T) {
	workspace, releasePlan, sourceRemote, controlRemote := interruptedWorkspaceRecordFixture(t)
	source := workspace.byName[recoverySourceRepository]
	rel := releasePlan.Releases["lib"]
	root := source.repo.Root
	planned := source.expectedHead
	source.expectedHead = ""
	recordGit(t, root, "commit", "--allow-empty", "-qm", "fix: checkout advances before its export")
	head := recordGit(t, root, "rev-parse", "HEAD")
	exported := pinnedRelease(rel, "HEAD^")
	exported.Outputs = append(exported.Outputs,
		plan.Output{Name: release.IntegrityOutput, Value: " " + recoveryIntegrityIdentity + "\n"})
	receipt, err := workspace.writeReceipt(t.Context(), source, exported)
	require.NoError(t, err)
	require.Equal(t, planned, receipt.ExportedCommit)
	require.Equal(t, planned, receipt.Commit)
	require.Equal(t, head, receipt.PlannedHead)
	require.Equal(t, recoveryIntegrityIdentity, receipt.Integrity)

	localBefore := recoveryRefs(t, root)
	for _, scenario := range []struct {
		name      string
		record    *plan.Release
		wantError string
	}{
		{name: "unavailable export", record: pinnedRelease(rel, "refs/heads/unavailable"),
			wantError: "resolving the exported tag target"},
		{name: "different publication identity", record: rel, wantError: "already records a different publication identity"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			refused, err := workspace.writeReceipt(t.Context(), source, scenario.record)
			require.ErrorIs(t, err, release.ErrRecordNotPushed)
			require.ErrorContains(t, err, "repository "+recoverySourceRepository)
			require.ErrorContains(t, err, scenario.wantError)
			require.Empty(t, refused.Object)
			require.Equal(t, localBefore, recoveryRefs(t, root))
		})
	}
	require.Empty(t, recordGit(t, sourceRemote, "for-each-ref", "refs/dispat", "refs/tags"))
	require.Empty(t, recordGit(t, controlRemote, "for-each-ref", "refs/dispat", "refs/tags"))
}

func TestWorkspaceCheckpointOnlyPushesVerifiedSourceAndControlHeads(t *testing.T) {
	for _, scenario := range []struct {
		name      string
		wantError string
	}{
		{name: "source-head-moves", wantError: "HEAD moved from recorded source revision"},
		{name: "source-is-not-published", wantError: "is not available from"},
		{name: "control-head-moves", wantError: "HEAD moved from recorded source revision"},
		{name: "verified-record"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			workspace, releasePlan, sourceRemote, controlRemote := interruptedWorkspaceRecordFixture(t)
			source, control := workspace.byName[recoverySourceRepository], workspace.byName[config.ControlRepository]
			rel := releasePlan.Releases["lib"]
			root, controlRoot := source.repo.Root, control.repo.Root
			recordGit(t, root, "commit", "--allow-empty", "-qm", "fix: new source revision")
			sourcePin := recordGit(t, root, "rev-parse", "HEAD")
			recordGit(t, root, "tag", rel.TagName(), sourcePin)
			recordGit(t, controlRoot, "add", source.repo.GitlinkPath)
			recordGit(t, controlRoot, "commit", "-qm", "chore: record checkpoint")
			controlPin := recordGit(t, controlRoot, "rev-parse", "HEAD")
			if scenario.name != "source-is-not-published" {
				recordGit(t, root, "push", "-q", source.remote(), "HEAD:"+recoveryBranchRef, "refs/tags/"+rel.TagName())
			}
			switch scenario.name {
			case "source-head-moves":
				recordGit(t, root, "commit", "--allow-empty", "-qm", "fix: unrelated source revision")
			case "control-head-moves":
				recordGit(t, controlRoot, "commit", "--allow-empty", "-qm", "fix: unrelated control revision")
			}
			sourceBefore, controlBefore := recoveryRefs(t, sourceRemote), recoveryRefs(t, controlRemote)
			args := checkpointPush{source: source, control: control, rel: pinnedRelease(rel, sourcePin),
				tag: rel.TagName(), controlPin: controlPin}
			err := pushCheckpoint(t.Context(), args)
			if scenario.wantError != "" {
				require.ErrorContains(t, err, scenario.wantError)
				require.Equal(t, controlBefore, recoveryRefs(t, controlRemote))
			} else {
				require.NoError(t, err)
				require.Equal(t, controlPin, recordGit(t, controlRemote, "rev-parse", recoveryBranchRef))
				require.Equal(t, sourcePin, recordGit(t, controlRemote, "rev-parse",
					recoveryBranchRef+":"+filepath.ToSlash(source.repo.GitlinkPath)))
			}
			require.Equal(t, sourceBefore, recoveryRefs(t, sourceRemote))
		})
	}
}

func TestWorkspaceCheckpointOnlyRequiresPushBranchWhenItsGitlinkChanges(t *testing.T) {
	workspace, releasePlan, sourceRemote, controlRemote := interruptedWorkspaceRecordFixture(t)
	source, control := workspace.byName[recoverySourceRepository], workspace.byName[config.ControlRepository]
	rel := releasePlan.Releases["lib"]
	pinned := pinnedRelease(rel, source.expectedHead)
	remoteBefore := recoveryRefs(t, controlRemote)
	control.branch = ""
	recordGit(t, control.repo.Root, "checkout", "-q", "--detach")

	require.NoError(t, workspace.checkpoint(t.Context(), source, pinned, ""))
	require.Equal(t, control.expectedHead, recordGit(t, control.repo.Root, "rev-parse", "HEAD"))
	require.Equal(t, remoteBefore, recoveryRefs(t, controlRemote))

	recordGit(t, source.repo.Root, "commit", "--allow-empty", "-qm", "fix: new source revision")
	sourcePin := recordGit(t, source.repo.Root, "rev-parse", "HEAD")
	recordGit(t, source.repo.Root, "push", "-q", source.remote(), "HEAD:"+recoveryBranchRef)
	err := workspace.checkpoint(t.Context(), source, pinnedRelease(rel, sourcePin), "")
	require.ErrorContains(t, err, "preserve the source record")
	require.ErrorContains(t, err, "E337")
	require.Equal(t, control.expectedHead, recordGit(t, control.repo.Root, "rev-parse", "HEAD"))
	require.Equal(t, remoteBefore, recoveryRefs(t, controlRemote))
	require.Equal(t, sourcePin, recordGit(t, sourceRemote, "rev-parse", recoveryBranchRef))
}
