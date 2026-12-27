// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

const (
	inputRecoveryRun              = "publication-input-recovery"
	inputRecoveryPlanDigest       = "publication-input-plan"
	inputRecoveryGeneration       = "publication-input-generation"
	inputRecoverySemanticDigest   = "publication-input-graph"
	inputRecoveryNode             = "first"
	inputRecoveryAuthority        = "0123456789abcdef0123456789abcdef"
	inputRecoverySecret           = "local-publication-input-fixture"
	inputRecoveryReturnEndpoint   = "https://localhost:8383"
	inputRecoveryMode             = "compilation"
	inputRecoveryVirtualTask      = "release-gate"
	inputRecoveryLimitBytes       = 1 << 20
	inputRecoveryPinLength        = 64
	inputRecoveryAdmissionSeconds = 60
	inputRecoveryCapacity         = 1
	inputRecoveryDirMode          = 0o755
	inputRecoveryFileMode         = 0o644
	inputRecoveryRoot             = "."
	inputRecoveryConsumer         = "ui"
	inputRecoveryProvider         = "core"
	inputRecoveryIntermediate     = "types"
	inputRecoveryUnrelated        = "examples"
	inputRecoveryConsumerFolder   = "packages/ui"
	inputRecoveryProviderFolder   = "packages/core"
	inputRecoveryTypesFolder      = "packages/types"
	inputRecoveryUnrelatedFolder  = "packages/core/examples"
	inputRecoveryProviderSource   = "packages/core/source.txt"
	inputRecoveryUnrelatedSource  = "packages/core/examples/example.txt"
	inputRecoveryRecordFile       = "NOTES.md"
	inputRecoveryProviderRecord   = "packages/core/NOTES.md"
	inputRecoverySharedInput      = "shared.lock"
	inputRecoveryOriginal         = "original\n"
	inputRecoveryChanged          = "changed\n"
	inputRecoveryOfflineSuffix    = ".offline"
	inputRecoveryUnbornHead       = "refs/heads/empty"
	inputRecoveryMissingCommit    = "0123456789abcdef0123456789abcdef01234567"
	inputRecoverySelection        = `{"command":"release"}`
	inputRecoveryOptions          = `{}`
	inputRecoveryPlanCommit       = "test: set up the planned provider inputs"
	inputRecoveryRecordCommit     = "test: record the provider and update its examples"
	inputRecoverySourceCommit     = "test: change the provider input"
)

type inputRecoveryFixture struct {
	app     *App
	plan    *plan.Plan
	release *plan.Release
	root    string
	planned string
	logs    *bytes.Buffer
}

func newInputRecoveryFixture(t *testing.T) inputRecoveryFixture {
	t.Helper()
	root, a := guardRepo(t, &config.File{Commit: &config.CommitConfig{Include: []string{inputRecoverySharedInput}}})
	logs := &bytes.Buffer{}
	a.log = zerolog.New(logs).Level(zerolog.TraceLevel)
	a.runID = inputRecoveryRun
	f := inputRecoveryFixture{app: a, root: root, logs: logs}
	for _, path := range []string{inputRecoveryProviderSource, inputRecoveryProviderRecord,
		inputRecoveryUnrelatedSource, inputRecoverySharedInput} {
		f.write(t, path, inputRecoveryOriginal)
	}
	settleGit(t, root, "add", "-A")
	settleGit(t, root, "commit", "-qm", inputRecoveryPlanCommit)
	f.planned = settleGit(t, root, "rev-parse", "HEAD")
	a.plannedHeads = map[string]string{"": f.planned}
	releaseAt := func(name, folder string) *plan.Release {
		return &plan.Release{Pkg: &model.Package{Name: name, Dir: filepath.Join(root, filepath.FromSlash(folder)),
			Space: &model.Space{}, Changelog: model.ChangelogSpec{Enabled: true, File: inputRecoveryRecordFile}}}
	}
	f.release = releaseAt(inputRecoveryConsumer, inputRecoveryConsumerFolder)
	f.plan = &plan.Plan{
		Releases: map[string]*plan.Release{
			inputRecoveryConsumer:     f.release,
			inputRecoveryProvider:     releaseAt(inputRecoveryProvider, inputRecoveryProviderFolder),
			inputRecoveryIntermediate: releaseAt(inputRecoveryIntermediate, inputRecoveryTypesFolder),
			inputRecoveryUnrelated:    releaseAt(inputRecoveryUnrelated, inputRecoveryUnrelatedFolder),
		},
		Providers: map[string][]string{
			inputRecoveryConsumer:     {inputRecoveryIntermediate},
			inputRecoveryIntermediate: {inputRecoveryProvider},
		},
	}
	return f
}

func (f inputRecoveryFixture) write(t *testing.T, path, content string) {
	t.Helper()
	file := filepath.Join(f.root, filepath.FromSlash(path))
	require.NoError(t, os.MkdirAll(filepath.Dir(file), inputRecoveryDirMode))
	require.NoError(t, os.WriteFile(file, []byte(content), inputRecoveryFileMode))
}

func requireInputRecoveryDiagnostic(t *testing.T, err error, code string) {
	t.Helper()
	var diagnostic *execution.Diagnostic
	require.ErrorAs(t, err, &diagnostic)
	require.Equal(t, code, diagnostic.DiagnosticCode())
	require.Equal(t, execution.CategoryIntegrity, diagnostic.DiagnosticCategory())
}

func TestRelevantInputCheckTracksTransitiveProviderBeyondItsReleaseRecord(t *testing.T) {
	f := newInputRecoveryFixture(t)
	inputs := f.app.newRelevantInputs(f.plan, nil, &execution.Coordinator{})
	check := f.app.composePrePublishCheck(nil, inputs)

	require.NoError(t, check(t.Context(), f.release, nil))
	require.Contains(t, f.logs.String(), "the repository is still at the planned head")

	f.write(t, inputRecoveryProviderRecord, inputRecoveryChanged)
	f.write(t, inputRecoveryUnrelatedSource, inputRecoveryChanged)
	settleGit(t, f.root, "add", "-A")
	settleGit(t, f.root, "commit", "-qm", inputRecoveryRecordCommit)
	require.NoError(t, check(t.Context(), f.release, nil))
	require.Contains(t, f.logs.String(), "nothing this package was built from moved")

	f.write(t, inputRecoveryProviderSource, inputRecoveryChanged)
	settleGit(t, f.root, "add", "-A")
	settleGit(t, f.root, "commit", "-qm", inputRecoverySourceCommit)
	err := check(t.Context(), f.release, nil)
	requireInputRecoveryDiagnostic(t, err, execution.CodeIntegrity)
	require.ErrorContains(t, err, inputRecoveryProviderSource)
	require.NotContains(t, err.Error(), inputRecoveryProviderRecord)
	require.NotContains(t, err.Error(), inputRecoveryUnrelatedSource)
	require.Contains(t, f.logs.String(), "publication withheld")
}

func TestRelevantInputCheckWithholdsWhenGitCannotReadTheComparison(t *testing.T) {
	f := newInputRecoveryFixture(t)
	inputs := f.app.newRelevantInputs(f.plan, nil, &execution.Coordinator{})
	check := f.app.composePrePublishCheck(nil, inputs)

	branch := settleGit(t, f.root, "symbolic-ref", "HEAD")
	settleGit(t, f.root, "symbolic-ref", "HEAD", inputRecoveryUnbornHead)
	err := check(t.Context(), f.release, nil)
	requireInputRecoveryDiagnostic(t, err, execution.CodeIntegrity)
	require.ErrorContains(t, err, "reading the head")
	require.NotContains(t, err.Error(), "the artefact does not describe the repository")

	settleGit(t, f.root, "symbolic-ref", "HEAD", branch)
	f.write(t, inputRecoveryProviderSource, inputRecoveryChanged)
	settleGit(t, f.root, "add", "-A")
	settleGit(t, f.root, "commit", "-qm", inputRecoverySourceCommit)
	f.app.plannedHeads[""] = inputRecoveryMissingCommit
	err = check(t.Context(), f.release, nil)
	requireInputRecoveryDiagnostic(t, err, execution.CodeIntegrity)
	require.ErrorContains(t, err, "gitx: comparing "+inputRecoveryMissingCommit)
	require.NotContains(t, err.Error(), "the artefact does not describe the repository")

	f.app.plannedHeads[""] = f.planned
	err = check(t.Context(), f.release, nil)
	requireInputRecoveryDiagnostic(t, err, execution.CodeIntegrity)
	require.ErrorContains(t, err, inputRecoveryProviderSource)
}

func (f inputRecoveryFixture) startCompiled(t *testing.T) (*execution.Coordinator, func(bool)) {
	t.Helper()
	ctx := t.Context()
	log := zerolog.Nop()
	endpoint := t.TempDir()
	settleGit(t, endpoint, "init", "--bare", "-q")
	signer, err := execution.NewSigner(inputRecoverySecret)
	require.NoError(t, err)
	local := execution.LocalNode{Name: inputRecoveryNode, Capacity: inputRecoveryCapacity,
		AuthorityID: inputRecoveryAuthority}
	limits := execution.TransferLimits{MaxManifestBytes: inputRecoveryLimitBytes, MaxPackBytes: inputRecoveryLimitBytes}
	c := execution.NewCoordinator(inputRecoveryRun, inputRecoveryPlanDigest, inputRecoveryGeneration,
		local, nil, nil, signer, execution.Timeouts{}, limits, log)
	c.Pool = execution.NewPool(nil, nil, local, log)
	c.AlgorithmVersion, c.Mode = execution.ChoreographyGraphAlgorithmVersion, inputRecoveryMode
	c.ReturnEndpoint, c.ReturnCertSHA256 = inputRecoveryReturnEndpoint, strings.Repeat("0", inputRecoveryPinLength)
	c.JoinPolicy = execution.ChoreographyJoinPolicy{AdmissionDurationSeconds: inputRecoveryAdmissionSeconds,
		Authorized: []execution.ChoreographyAuthorizedNode{{Name: local.Name, CoordinationEndpoint: endpoint}}}
	sources := []execution.Source{{Dir: f.root, Path: inputRecoveryRoot, Head: f.planned}}
	open := func(string) *gitx.LocalGitx { return f.app.git }
	c.PinnedSources, err = execution.CapturePinnedRunSources(ctx, execution.PinnedSourceCaptureOptions{
		Sources: sources, OpenRepository: open, Store: f.app.git, Log: log})
	require.NoError(t, err)
	t.Cleanup(c.PinnedSources.Close)
	c.PinnedInputs = &execution.PinnedRunInputs{Repositories: c.PinnedSources.Repositories,
		Selection: []byte(inputRecoverySelection), Options: []byte(inputRecoveryOptions)}
	mailbox := execution.NewGitMailbox(endpoint, f.app.git, signer, log)
	require.NoError(t, c.SetCanonicalChoreographyMailbox(endpoint, mailbox))
	// A virtual gate retains the signed run without creating an accepted build.
	tasks := []execution.ChoreographyTaskSpec{{Task: inputRecoveryVirtualTask, Virtual: true}}
	binding := execution.ChoreographyRunBinding{Run: c.Run, Generation: c.Generation, PlanDigest: c.PlanDigest}
	binding.GraphDigest, err = execution.DigestChoreographyLogicalGraph(execution.ChoreographyLogicalGraphInventory{
		Binding: binding, AlgorithmVersion: c.AlgorithmVersion, SemanticGraphDigest: inputRecoverySemanticDigest, Tasks: tasks})
	require.NoError(t, err)
	c.GraphDigest = binding.GraphDigest
	require.NoError(t, c.PrepareChoreographyBootstrap(ctx, execution.CoordinatorBootstrapSources{}))
	budgets := []execution.ChoreographyRuntimeBudget{{Name: execution.ChoreographyBudgetBuild, Capacity: inputRecoveryCapacity}}
	initialized, err := c.InitializeChoreographyTasks(ctx, execution.ChoreographyInitialization{
		BootstrapOID: c.BootstrapOID, Tasks: tasks, SemanticGraphDigest: inputRecoverySemanticDigest, Budgets: budgets})
	require.NoError(t, err)
	persist, err := execution.NewGitChoreographyPersist(execution.GitChoreographyOptions{
		Binding: binding, Mailbox: mailbox, GraphRootOID: c.GraphRootOID, BootstrapOID: c.BootstrapOID,
		Ledger: initialized.Ledger, InitializationCompleteOID: initialized.InitializationCompleteOID,
		Tasks: initialized.Tasks, VerifyFirst: func(context.Context) error { return nil },
		VerifyResult: func(context.Context, execution.ChoreographyResultProposal, execution.Result, *gitx.LocalGitx) error {
			return nil
		},
		JoinPolicy: c.JoinPolicy, AlgorithmVersion: c.AlgorithmVersion, MaxPackBytes: limits.MaxPackBytes,
		BootstrapProtocol: c.BootstrapProtocol()})
	require.NoError(t, err)
	broker, err := execution.NewFirstNodeBroker(execution.FirstNodeBrokerOptions{
		Binding: binding, GraphRootOID: c.GraphRootOID, InitialMembershipEpochOID: initialized.InitializationCompleteOID,
		FirstNode: local.Name, Members: c.ChoreographyNodes(), NodeCapacity: map[string]int{local.Name: local.Capacity},
		Tasks: initialized.Tasks, Budgets: map[string]int{execution.ChoreographyBudgetBuild: inputRecoveryCapacity},
		JoinPolicy: c.JoinPolicy, Persist: persist})
	require.NoError(t, err)
	require.NoError(t, c.AttachChoreography(ctx, persist, broker))
	isSourceAvailable := true
	require.NoError(t, c.Start(ctx, execution.Dispatch{
		Sources: func(string) []execution.Source {
			if !isSourceAvailable {
				return nil
			}
			return sources
		},
		OpenRepository: open,
	}))
	t.Cleanup(func() { require.NoError(t, c.Close(context.WithoutCancel(ctx))) })
	return c, func(isAvailable bool) { isSourceAvailable = isAvailable }
}

func TestRelevantInputCheckCapturesUncommittedSharedInputWithoutAnAcceptedBuild(t *testing.T) {
	f := newInputRecoveryFixture(t)
	c, setSourceAvailable := f.startCompiled(t)
	inputs := f.app.newRelevantInputs(f.plan, nil, c)
	check := f.app.composePrePublishCheck(nil, inputs)

	offline := c.CanonicalEndpoint + inputRecoveryOfflineSuffix
	require.NoError(t, os.Rename(c.CanonicalEndpoint, offline))
	err := check(t.Context(), f.release, nil)
	require.NoError(t, os.Rename(offline, c.CanonicalEndpoint))
	requireInputRecoveryDiagnostic(t, err, execution.CodeIntegrity)
	require.ErrorContains(t, err, "does not appear to be a git repository")
	require.NotContains(t, inputs.checked, f.release.Pkg.Name)

	setSourceAvailable(false)
	err = check(t.Context(), f.release, nil)
	requireInputRecoveryDiagnostic(t, err, execution.CodeIntegrity)
	require.ErrorContains(t, err, "input closure names no repository")
	require.NotContains(t, inputs.checked, f.release.Pkg.Name)

	setSourceAvailable(true)
	f.write(t, inputRecoveryUnrelatedSource, inputRecoveryChanged)
	require.NoError(t, check(t.Context(), f.release, nil))
	before := inputs.checked[f.release.Pkg.Name]
	require.NotEmpty(t, before)

	f.write(t, inputRecoverySharedInput, inputRecoveryChanged)
	err = check(t.Context(), f.release, nil)
	requireInputRecoveryDiagnostic(t, err, execution.CodeIntegrity)
	require.ErrorContains(t, err, inputRecoverySharedInput)
	require.NotContains(t, err.Error(), inputRecoveryUnrelatedSource)
	require.Equal(t, f.planned, settleGit(t, f.root, "rev-parse", "HEAD"))
	require.Equal(t, before, inputs.checked[f.release.Pkg.Name])
}

func TestRelevantInputRecheckDistinguishesReadFailureAfterPublication(t *testing.T) {
	f := newInputRecoveryFixture(t)
	c, setSourceAvailable := f.startCompiled(t)
	inputs := f.app.newRelevantInputs(f.plan, nil, c)
	overlapped := []string{inputRecoveryProvider}
	require.NoError(t, inputs.recheckAfterCommand(t.Context(), f.release, overlapped))
	require.Contains(t, f.logs.String(), overlappedNoCheckLogText)
	require.NoError(t, f.app.composePrePublishCheck(nil, inputs)(t.Context(), f.release, nil))
	before := inputs.checked[f.release.Pkg.Name]
	require.NotEmpty(t, before)

	setSourceAvailable(false)
	err := inputs.recheckAfterCommand(t.Context(), f.release, overlapped)
	requireInputRecoveryDiagnostic(t, err, execution.CodePublicationInputChanged)
	require.ErrorContains(t, err, "the relevant inputs could not be read again")
	require.ErrorContains(t, err, "input closure names no repository")
	require.Equal(t, before, inputs.checked[f.release.Pkg.Name])

	setSourceAvailable(true)
	inputs.checked[f.release.Pkg.Name] = inputRecoveryMissingCommit
	err = inputs.recheckAfterCommand(t.Context(), f.release, overlapped)
	requireInputRecoveryDiagnostic(t, err, execution.CodePublicationInputChanged)
	require.ErrorContains(t, err, "gitx: comparing "+inputRecoveryMissingCommit)

	inputs.checked[f.release.Pkg.Name] = before
	f.write(t, inputRecoveryProviderRecord, inputRecoveryChanged)
	err = inputs.recheckAfterCommand(t.Context(), f.release, overlapped)
	requireInputRecoveryDiagnostic(t, err, execution.CodePublicationInputChanged)
	require.ErrorContains(t, err, inputRecoveryProviderRecord)
	require.ErrorContains(t, err, "the package is published and recorded")

	command := execution.PublicationCommand{Package: inputRecoveryProvider, Folder: inputRecoveryProviderFolder,
		Checked: inputRecoveryMissingCommit}
	c.MarkPublicationCommandStarted(command)
	require.NoError(t, c.CapturePublicationCommandOutput(t.Context(), command))
	err = inputs.recheckAfterCommand(t.Context(), f.release, overlapped)
	requireInputRecoveryDiagnostic(t, err, execution.CodePublicationInputChanged)
	require.ErrorContains(t, err, "reading what the writers of the package folders")
	require.ErrorContains(t, err, inputRecoveryMissingCommit)
}
