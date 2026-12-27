//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

func TestLocalPackageSourcesKeepWorkspaceOrderAndTheOwningShell(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	parent := filepath.Join(root, "packages")
	child := filepath.Join(parent, "tools")
	other := filepath.Join(root, "unrelated")
	for _, dir := range []string{child, other} {
		require.NoError(t, os.MkdirAll(dir, 0o755))
	}
	const (
		packageName      = "tools"
		parentRepository = "shared"
		childRepository  = "inner"
		absentRepository = "unloaded"
		otherRepository  = "other"
	)
	parentPolicy, childPolicy := &config.File{}, &config.File{}
	parentPolicy.Shell = []string{"parent-sh", "-c"}
	childPolicy.Shell = []string{"tools-sh", "-eu", "-c"}
	a := &App{cfg: &config.File{}, workspace: &config.Workspace{ControlRoot: root,
		Repositories: []config.Repository{
			{Name: parentRepository, Root: parent, Config: parentPolicy},
			{Name: childRepository, Root: child, Config: childPolicy},
			{Name: otherRepository, Root: other},
		}},
		plannedHeads: map[string]string{parentRepository: "shared-head", childRepository: "inner-head", otherRepository: "other-head"}}
	pl := &plan.Plan{
		Releases:             map[string]*plan.Release{packageName: {Pkg: &model.Package{Name: packageName, Repository: childRepository}}},
		RepositoryInputOrder: []string{childRepository, absentRepository, parentRepository, otherRepository},
		RepositoryInputs:     map[string][]uint64{packageName: {0b0111}},
	}
	require.Empty(t, a.composedInputSources(pl, "not-in-plan"))
	want := []execution.Source{
		{Name: parentRepository, Dir: parent, Path: "packages", Head: "shared-head"},
		{Name: childRepository, Dir: child, Path: "packages/tools", Head: "inner-head"},
	}
	require.Equal(t, want, a.composedInputSources(pl, packageName))
	require.Equal(t, child, relativeRepositoryPath(".", child))
	require.Equal(t, "tools", relativeRepositoryPath(parent, child))
	require.Equal(t, childPolicy.Shell, a.resolveShell(child))
	require.Equal(t, parentPolicy.Shell, a.resolveShell(parent))
	require.Equal(t, script.DefaultShell(), a.resolveShell(other))
}

func TestLocalReleaseEvidenceWaitsForACommitTargetAndReadsPreparedReceipt(t *testing.T) {
	a, selected, _ := choreographySpecsErrorsFixture(t, "")
	rel := selected.Releases["core"]
	require.NotNil(t, rel)
	a.cfg.Commit = &config.CommitConfig{}
	tag := rel.TagName()
	head := recordGit(t, a.root, "rev-parse", "HEAD")
	blob := recordGit(t, a.root, "rev-parse", "HEAD:packages/core/package.json")
	fixtureGit(t, a.root, "tag", "-a", "-m", "package manifest", tag, blob)
	ctx := t.Context()
	req := releaseEffectRequest{Coordinator: &execution.Coordinator{PlanDigest: "selected-plan"},
		Task: "core:record", Kind: choreographyRecordStageName, Release: rel, Succeeded: true,
		Outcome: release.OutcomePublished}

	evidence, err := a.releaseEffectEvidence(ctx, req)
	require.ErrorContains(t, err, fmt.Sprintf("local release target %s cannot be read", tag))
	require.Empty(t, evidence.TagObject)
	require.Empty(t, evidence.TagTarget)
	require.Equal(t, blob, recordGit(t, a.root, "rev-parse", tag+"^{}"))
	fixtureGit(t, a.root, "tag", "-d", tag)
	require.NoError(t, a.git.CreateTag(ctx, tag, "Release "+tag, head))

	evidence, err = a.releaseEffectEvidence(ctx, req)
	require.NoError(t, err)
	require.Equal(t, recordGit(t, a.root, "rev-parse", "refs/tags/"+tag), evidence.TagObject)
	require.Equal(t, head, evidence.TagTarget)

	receipt, err := a.git.WriteReceipt(ctx, gitx.Receipt{Tag: tag, Package: rel.Pkg.Name,
		Version: rel.Next.String(), Commit: head})
	require.NoError(t, err)
	require.NoError(t, a.git.PrepareRelease(ctx, receipt, head, head))
	prepared, found, err := a.git.ReadPreparedRelease(ctx, tag)
	require.NoError(t, err)
	require.True(t, found)
	a.receipts = &receiptLedger{held: map[string]gitx.Receipt{tag: receipt},
		prepared: map[string]gitx.PreparedRelease{tag: prepared}}
	evidence, err = a.releaseEffectEvidence(ctx, req)
	require.NoError(t, err)
	require.Equal(t, receipt.Object, evidence.ReceiptObject)
	require.Equal(t, receipt.Commit, evidence.ReceiptCommit)
	require.Equal(t, head, evidence.PreparedHead)
	require.Equal(t, head, evidence.PreparedTarget)
}

func TestLocalPickerLeavesExistingAnswerStateIntactWhenStartupCannotContinue(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	run := execution.FormatRunID()
	slots, err := execution.OpenNodeSlotAuthority(ctx, filepath.Join(t.TempDir(), "local-slots"), "first", 1)
	require.NoError(t, err)
	signer, err := execution.NewSigner("local-picker-fixture")
	require.NoError(t, err)
	a := &App{localNodeSlots: slots}
	options := compiledLocalPickerOptions{
		Coordinator: &execution.Coordinator{Run: run, Signer: signer, CanonicalEndpoint: filepath.Join(root, "unopened")},
		Broker:      new(execution.FirstNodeBroker),
	}
	picker, stop, err := a.startCompiledLocalPicker(ctx, options)
	require.EqualError(t, err, compiledLocalPickerStateError)
	require.Nil(t, picker)
	require.Nil(t, stop)
	state := filepath.Join(root, compiledLocalPickerStateFolder)
	require.NoDirExists(t, state)

	a.returnJournal = &firstRunJournal{dir: root}
	require.NoError(t, os.Mkdir(state, 0o700))
	key := sha256.Sum256([]byte(run))
	answer := filepath.Join(state, fmt.Sprintf("%s%x%s", compiledLocalPickerSeenPrefix, key, compiledLocalPickerSeenFileSuffix))
	const incomplete = "operator's unreadable answer record"
	require.NoError(t, os.WriteFile(answer, []byte(incomplete), 0o600))
	picker, stop, err = a.startCompiledLocalPicker(ctx, options)
	require.ErrorContains(t, err, "reading the answered-work record")
	require.Nil(t, picker)
	require.Nil(t, stop)
	data, err := os.ReadFile(answer)
	require.NoError(t, err)
	require.Equal(t, incomplete, string(data))

	require.NoError(t, os.WriteFile(answer, []byte("{}"), 0o600))
	picker, stop, err = a.startCompiledLocalPicker(ctx, options)
	require.ErrorContains(t, err, "choreography refs are not initialized")
	require.Nil(t, picker)
	require.Nil(t, stop)
	data, err = os.ReadFile(answer)
	require.NoError(t, err)
	require.Equal(t, "{}", string(data))
}

func TestSweepReservationDraftsRequireAnExplicitPackageSelection(t *testing.T) {
	a, selected, _ := choreographySpecsErrorsFixture(t, "")
	work := &scriptWork{pl: selected, name: "build", tasks: []execution.ReservationTask{{
		Task: "core:run", Kind: execution.KindRun, Placement: execution.PlacementAnyNode,
	}}}
	coordinator := &execution.Coordinator{Local: execution.LocalNode{Name: "first", Capacity: 1}}
	require.Empty(t, a.sweepReservationDrafts(coordinator, work, nil))
	drafts := a.sweepReservationDrafts(coordinator, work, []string{"core"})
	require.Equal(t, []execution.ChoreographyReservationDraft{{
		Task: "core:run", Kind: execution.KindRun,
		MaxAttempts: (execution.ChoreographyTaskSpec{Kind: execution.KindRun}).EffectiveMaxAttempts(),
	}}, drafts)
}
