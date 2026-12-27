// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/kit/pkg/clock"
)

const (
	planningImportSource       = "source"
	planningImportConfig       = "dispat.json"
	planningImportPolicy       = "policy.json"
	planningImportAlias        = "policy-copy.json"
	planningImportControlAlias = "control-link.json"
	planningImportPackage      = "lib"
	planningImportControlPkg   = "control-pkg"
	planningImportCommand      = "echo pinned"
	planningImportMissing      = "missing.json"
	planningImportAlternate    = "alternate"
	planningImportRemote       = "upstream"
	planningImportRemoteURL    = "https://example.invalid/team/source.git"
	planningImportBytes        = 1 << 20
)

const planningImportPolicyDocument = `{
  "commit":{"enabled":false,"push":false,"remote":"upstream"},
  "scripts":{"publish":"echo pinned"},
  "packages":{"lib":{"path":"pkg","flow":{"publish":["publish"]}}}
}`

type planningImportFixture struct {
	app    *App
	pinned *execution.PinnedRunSources
	roots  map[string]string
}

func newPlanningImportFixture(t *testing.T) planningImportFixture {
	t.Helper()
	ctx := t.Context()
	control, source, controlConfig := compositionReleaseFixture(t)
	writePlanningClosureFile(t, controlConfig,
		`{"unsafeDisableLock":true,"commit":{"enabled":false,"push":false},"packages":{"control":{"path":"control-pkg"}}}`)
	controlPackage := filepath.Join(control, planningImportControlPkg)
	require.NoError(t, os.Mkdir(controlPackage, 0o700))
	writePlanningClosureFile(t, filepath.Join(controlPackage, "input"), "control source")
	sourceConfig := filepath.Join(source, planningImportConfig)
	writePlanningClosureRef(t, sourceConfig, planningImportPolicy)
	writePlanningClosureFile(t, filepath.Join(source, planningImportPolicy), planningImportPolicyDocument)
	writePlanningClosureFile(t, filepath.Join(source, planningImportAlias), planningImportPolicyDocument)
	require.NoError(t, os.Symlink(filepath.Join("..", planningImportConfig),
		filepath.Join(source, planningImportControlAlias)))
	recordGit(t, source, "remote", "add", planningImportRemote, planningImportRemoteURL)
	recordGit(t, source, "add", planningImportConfig, planningImportPolicy, planningImportAlias, planningImportControlAlias)
	recordGit(t, source, "commit", "-qm", "chore: own imported configuration")
	recordGit(t, control, "add", planningImportConfig, planningImportSource, planningImportControlPkg)
	recordGit(t, control, "commit", "-qm", "chore: pin imported repository input")

	loaded, err := config.LoadControl(controlConfig, nil, true)
	require.NoError(t, err)
	loaded.Parser.Quiet = true
	imports := []string{sourceConfig}
	workspace, err := config.ComposeWorkspaceWithPinResolver(ctx, loaded, controlConfig, control, imports, nil, nil)
	require.NoError(t, err)
	first := New(Settings{Clock: clock.System{}, Root: control, Config: loaded, Workspace: workspace, Log: zerolog.Nop()})
	first.SetPlanningConfigInvocation(PlanningConfigInvocation{
		PolyrepoSet: true, Polyrepo: false, QuietParserSet: true, QuietParser: true, ImportedConfigs: imports})
	sources, err := first.prePlanningSources(ctx)
	require.NoError(t, err)
	pinned, err := execution.CapturePinnedRunSources(ctx, execution.PinnedSourceCaptureOptions{
		Sources: sources, OpenRepository: first.openRepository, Store: first.git, Log: zerolog.Nop()})
	require.NoError(t, err)
	t.Cleanup(pinned.Close)
	return planningImportFixture{app: first, pinned: pinned, roots: first.planningRealRoots()}
}

func TestPinnedImportedPlanningRejectsUnreadableAndDriftingConfiguration(t *testing.T) {
	f := newPlanningImportFixture(t)
	ctx := t.Context()
	private, err := f.app.openPinnedPlanning(ctx, f.pinned, nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, private.close()) })
	baseline, err := f.app.planFromMaterialization(ctx, private, nil)
	require.NoError(t, err)
	require.Equal(t, []string{planningImportCommand}, baseline.Releases[planningImportPackage].Pkg.Space.PublishScript)
	require.Equal(t, "team", f.app.planningRemotes[planningImportSource].owner)
	baselineHead := f.app.plannedHeads[planningImportSource]
	capturedSourcePath := filepath.Join(private.repositories[planningImportSource], planningImportConfig)
	liveSourcePath := filepath.Join(f.roots[planningImportSource], planningImportConfig)
	ambient := filepath.Join(t.TempDir(), planningImportPolicy)
	writePlanningClosureFile(t, ambient, planningImportPolicyDocument)

	for _, tc := range []struct {
		name, want string
		edit       func(*testing.T)
	}{
		{name: "missing provenance", want: fmt.Sprintf(pinnedPlanningImportedConfigProvenanceAbsentErrorFormat, planningImportSource),
			edit: func(t *testing.T) {
				for i := range f.app.workspace.Repositories {
					repository := &f.app.workspace.Repositories[i]
					if repository.Name != planningImportSource {
						continue
					}
					old := repository.Config
					copy := *repository.Config
					copy.SourceFiles = nil
					repository.Config = &copy
					t.Cleanup(func() { repository.Config = old })
					return
				}
				t.Fatal("imported repository is absent")
			}},
		{name: "missing captured config", want: fmt.Sprintf("captured config of %q", planningImportSource), edit: func(t *testing.T) {
			require.NoError(t, os.Remove(capturedSourcePath))
		}},
		{name: "ambient imported reference", want: "escapes captured sources", edit: func(t *testing.T) {
			writePlanningClosureRef(t, capturedSourcePath, ambient)
		}},
		{name: "changed imported config", want: fmt.Sprintf("imported config of %q changed before capture", planningImportSource), edit: func(t *testing.T) {
			writePlanningClosureFile(t, capturedSourcePath, `{"packages":{"lib":{"path":"pkg"}}}`)
		}},
		{name: "equivalent imported reference has another identity", want: "captured config reference", edit: func(t *testing.T) {
			writePlanningClosureRef(t, capturedSourcePath, planningImportAlias)
		}},
		{name: "lost live config mapping", want: fmt.Sprintf("resolving planning configuration of %q", planningImportSource), edit: func(t *testing.T) {
			temporary := liveSourcePath + ".backup"
			require.NoError(t, os.Rename(liveSourcePath, temporary))
			t.Cleanup(func() { require.NoError(t, os.Rename(temporary, liveSourcePath)) })
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(func() { writePlanningClosureRef(t, capturedSourcePath, planningImportPolicy) })
			tc.edit(t)
			planned, err := f.app.planFromMaterialization(ctx, private, nil)
			require.ErrorContains(t, err, tc.want)
			require.Nil(t, planned)
			require.Equal(t, baselineHead, f.app.plannedHeads[planningImportSource])
		})
	}
	planned, err := f.app.planFromMaterialization(ctx, private, nil)
	require.NoError(t, err)
	require.Equal(t, baseline.Releases[planningImportPackage].Pkg.Dir, planned.Releases[planningImportPackage].Pkg.Dir)
	require.Equal(t, []string{planningImportCommand}, planned.Releases[planningImportPackage].Pkg.Space.PublishScript)
}

func TestPeerReleaseReconcilesTheSignedImportAndRepositoryRoster(t *testing.T) {
	f := newPlanningImportFixture(t)
	a := f.app
	ctx := t.Context()
	options := ReleaseOptions{}
	options.Filter.Dir = filepath.Join(f.roots[planningImportSource], "pkg")
	planned, err := a.selectedPlan(ctx, options)
	require.NoError(t, err)
	require.NotNil(t, planned.Releases[planningImportPackage])
	digest, err := a.calculatePlanDigest(ctx, planned, options)
	require.NoError(t, err)
	graph, err := (&release.Executor{PublishGroup: publishByRepository, PublishLanes: a.resolvePublishLanes(nil)}).CompileTaskGraph(planned)
	require.NoError(t, err)
	require.NoError(t, a.includePreparedReleaseGraph(planned, graph))
	selection, policy, err := a.pinnedReleaseDocuments(options)
	require.NoError(t, err)
	files, err := a.pinnedConfigFiles()
	require.NoError(t, err)
	invocation, err := a.pinnedReleaseInvocation()
	require.NoError(t, err)
	a.planningRemotes, err = a.capturePlanningRemotes(ctx)
	require.NoError(t, err)
	base := peerReleasePlanningOptions{
		Inputs: execution.PinnedRunInputs{Repositories: f.pinned.Repositories, RootRepository: config.ControlRepository,
			ConfigFiles: files, RepositoryCoordinates: a.pinnedRepositoryCoordinates(), Invocation: invocation,
			Selection: selection, Options: policy},
		Binding:    execution.ChoreographyRunBinding{Run: "import-recovery", Generation: "one", PlanDigest: digest, GraphDigest: graph.Digest()},
		SourceDirs: f.roots, SemanticGraphDigest: graph.Digest(), MaxPackBytes: planningImportBytes,
		Clock: clock.System{}, Log: zerolog.Nop(),
	}
	for _, tc := range []struct {
		name, want string
		cause      error
		edit       func(*testing.T, *peerReleasePlanningOptions)
	}{
		{name: "control config is inside another repository", want: pinnedPlanningControlConfigRepositoryMismatchErrorText,
			edit: func(_ *testing.T, o *peerReleasePlanningOptions) { o.Inputs.ConfigFiles[0] = o.Inputs.ConfigFiles[1] }},
		{name: "imported config link resolves into the control checkout", want: pinnedPlanningConfigResolutionEscapeErrorText,
			edit: func(t *testing.T, o *peerReleasePlanningOptions) {
				i, err := parsePinnedInvocation(o.Inputs.Invocation)
				require.NoError(t, err)
				i.Imports[0].Path = planningImportControlAlias
				o.Inputs.Invocation, err = json.Marshal(i)
				require.NoError(t, err)
			}},
		{name: "control config is absent", cause: fs.ErrNotExist,
			edit: func(_ *testing.T, o *peerReleasePlanningOptions) {
				o.Inputs.ConfigFiles[0].Path = planningImportMissing
			}},
		{name: "two imports conflict for one repository", want: "has conflicting imported configs",
			edit: func(t *testing.T, o *peerReleasePlanningOptions) {
				i, err := parsePinnedInvocation(o.Inputs.Invocation)
				require.NoError(t, err)
				i.Imports = append(i.Imports, execution.PinnedConfigFile{Repository: planningImportSource, Path: planningImportAlias})
				o.Inputs.Invocation, err = json.Marshal(i)
				require.NoError(t, err)
			}},
		{name: "signed roster adds an uncomposed repository", want: pinnedPlanningRepositoryRosterMismatchErrorText,
			edit: func(_ *testing.T, o *peerReleasePlanningOptions) {
				const extraRepository = "extra1"
				extra := o.Inputs.Repositories[1]
				extra.Name, extra.Path = extraRepository, extraRepository
				o.Inputs.Repositories = append(o.Inputs.Repositories, extra)
				o.SourceDirs = maps.Clone(o.SourceDirs)
				o.SourceDirs[extraRepository] = o.SourceDirs[planningImportSource]
			}},
		{name: "fleet control policy omits required composition", want: pinnedPlanningFleetCompositionAbsentErrorText,
			edit: func(_ *testing.T, o *peerReleasePlanningOptions) {
				o.Inputs.Invocation = []byte(`{"polyrepoSet":true}`)
			}},
		{name: "selection directory absent from captured source", cause: fs.ErrNotExist,
			edit: func(_ *testing.T, o *peerReleasePlanningOptions) {
				o.Inputs.Selection = []byte(`{"command":"release","dir":"source/missing"}`)
			}},
		{name: "release envelope cannot carry a sweep anchor", want: pinnedPlanningReleaseSinceAnchorUnexpectedErrorText,
			edit: func(_ *testing.T, o *peerReleasePlanningOptions) {
				o.Inputs.SinceAnchor = &execution.PinnedSinceAnchor{Repository: config.ControlRepository, OID: o.Inputs.Repositories[0].PlannedHead}
			}},
		{name: "release selection cannot escape the workspace", want: pinnedPlanningReleaseSelectionEscapeErrorText,
			edit: func(_ *testing.T, o *peerReleasePlanningOptions) {
				o.Inputs.Selection = []byte(`{"command":"release","dir":"../source"}`)
			}},
		{name: "trailing invocation data", want: pinnedPlanningInvocationTrailingDataErrorText,
			edit: func(_ *testing.T, o *peerReleasePlanningOptions) {
				o.Inputs.Invocation = append(slices.Clone(o.Inputs.Invocation), []byte(" {}")...)
			}},
		{name: "trailing release selection", want: pinnedPlanningReleaseSelectionInvalidErrorText,
			edit: func(_ *testing.T, o *peerReleasePlanningOptions) {
				o.Inputs.Selection = append(slices.Clone(o.Inputs.Selection), []byte(" {}")...)
			}},
		{name: "semantic graph identity absent", want: pinnedPlanningPeerIdentityIncompleteErrorText,
			edit: func(_ *testing.T, o *peerReleasePlanningOptions) { o.SemanticGraphDigest = "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := base
			o.CheckoutDir = t.TempDir()
			o.Inputs.ConfigFiles = slices.Clone(base.Inputs.ConfigFiles)
			o.Inputs.Repositories = slices.Clone(base.Inputs.Repositories)
			tc.edit(t, &o)
			peer, err := recomputePeerReleasePlan(t.Context(), o)
			if tc.cause != nil {
				require.ErrorIs(t, err, tc.cause)
			} else {
				require.ErrorContains(t, err, tc.want)
			}
			require.Nil(t, peer)
			requirePlanningValidationEmptyCheckout(t, o.CheckoutDir)
		})
	}
	base.CheckoutDir = t.TempDir()
	peer, err := recomputePeerReleasePlan(ctx, base)
	require.NoError(t, err)
	require.Equal(t, graph.Digest(), peer.compiled.Digest())
	require.Equal(t, planned.Releases[planningImportPackage].Next, peer.plan.Releases[planningImportPackage].Next)
	require.True(t, peer.app.cfg.Polyrepo)
	require.True(t, peer.app.cfg.Parser.Quiet)
	require.Len(t, peer.app.planningInvocation.ImportedConfigs, 1)
	require.NoError(t, peer.close())
	requirePlanningValidationEmptyCheckout(t, base.CheckoutDir)
	var replayed pinnedSemanticInvocation
	require.NoError(t, json.Unmarshal(invocation, &replayed))
	require.Equal(t, []execution.PinnedConfigFile{{Repository: planningImportSource, Path: planningImportConfig}}, replayed.Imports)
}
