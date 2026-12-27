// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/kit/pkg/clock"
)

const (
	planningPeerEdgeImage = "golang:planning-test"
	planningPeerEdgeBuild = "build"
	planningPeerEdgeCore  = "core"
)

func capturePlanningPeerEdgeSnapshot(t *testing.T, f peerSweepFixture) []execution.AssignmentRepository {
	t.Helper()
	loaded, err := config.Load(filepath.Join(f.root, planningValidationConfigFile), nil)
	require.NoError(t, err)
	node := newTestApp(f.root, loaded, zerolog.Nop())
	sources, err := node.prePlanningSources(t.Context())
	require.NoError(t, err)
	pin, err := execution.CapturePinnedRunSources(t.Context(), execution.PinnedSourceCaptureOptions{
		Sources: sources, OpenRepository: node.openRepository, Store: node.git, Log: zerolog.Nop()})
	require.NoError(t, err)
	t.Cleanup(pin.Close)
	return pin.Repositories
}

func TestPeerPlanningReportsPinnedManifestDiscoveryAndGraphFailures(t *testing.T) {
	f := newPeerSweepFixture(t)
	for _, tc := range []struct {
		name, diagnostic string
		edit             func(*testing.T)
	}{
		{name: "package configuration would read the peer host", diagnostic: "escapes captured sources",
			edit: func(t *testing.T) {
				ambient := filepath.Join(t.TempDir(), planningValidationConfigFile)
				writePlanningClosureFile(t, ambient, `{"scripts":{"test":"echo outside"}}`)
				packageConfig := filepath.Join(f.root, planningProvenanceEntry, planningValidationConfigFile)
				writePlanningClosureRef(t, packageConfig, ambient)
				t.Cleanup(func() { require.NoError(t, os.Remove(packageConfig)) })
			}},
		{name: "package dependency cycle", diagnostic: pinnedPlanningSweepPlanFatalErrorText,
			edit: func(t *testing.T) {
				control := filepath.Join(f.root, planningValidationConfigFile)
				original, err := os.ReadFile(control)
				require.NoError(t, err)
				helper := filepath.Join(f.root, "packages", "helper")
				require.NoError(t, os.Mkdir(helper, 0o700))
				writePlanningClosureFile(t, filepath.Join(helper, "package.json"), `{"name":"helper","version":"0.0.0"}`)
				writePlanningClosureFile(t, control, `{"spaces":{"libs":{"path":["packages"]}},
					"scripts":{"test":"echo checked"},"dependencies":{"core":"helper","helper":"core"}}`)
				t.Cleanup(func() {
					writePlanningClosureFile(t, control, string(original))
					require.NoError(t, os.RemoveAll(helper))
				})
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.edit(t)
			parent := t.TempDir()
			options := planningValidationPeerOptions(f, parent)
			options.Inputs.Repositories = capturePlanningPeerEdgeSnapshot(t, f)
			peer, err := recomputePeerSweep(t.Context(), options)
			require.ErrorContains(t, err, tc.diagnostic)
			require.Nil(t, peer)
			requirePlanningValidationEmptyCheckout(t, parent)

			if tc.diagnostic == pinnedPlanningSweepPlanFatalErrorText {
				return
			}
			loaded, err := config.Load(filepath.Join(f.root, planningValidationConfigFile), nil)
			require.NoError(t, err)
			a := newTestApp(f.root, loaded, zerolog.Nop())
			private, err := materializePlanningInputs(t.Context(), planningMaterializationOptions{
				repositories: options.Inputs.Repositories, sourceDirs: options.SourceDirs, parentDir: parent,
			})
			require.NoError(t, err)
			defer func() { require.NoError(t, private.close()) }()
			planned, err := a.planFromMaterialization(t.Context(), private, nil)
			require.ErrorContains(t, err, tc.diagnostic)
			require.Nil(t, planned)
			require.Empty(t, a.plannedHeads)
		})
	}
	parent := t.TempDir()
	options := planningValidationPeerOptions(f, parent)
	// A sweep can derive ahead of its graph carrier, but admission still
	// requires that graph and the exact run identity before exposing a plan.
	withoutGraph := options
	withoutGraph.SemanticGraphDigest = ""
	peer, err := recomputePeerSweep(t.Context(), withoutGraph)
	require.EqualError(t, err, pinnedPlanningPeerSweepIdentityIncompleteErrorText)
	require.Nil(t, peer)
	requirePlanningValidationEmptyCheckout(t, parent)
	withoutRun := options
	withoutRun.Binding.Generation = ""
	peer, _, err = derivePeerSweep(t.Context(), withoutRun)
	require.EqualError(t, err, pinnedPlanningPeerSweepIdentityIncompleteErrorText)
	require.Nil(t, peer)
	requirePlanningValidationEmptyCheckout(t, parent)

	var selection pinnedPlanningSelection
	require.NoError(t, json.Unmarshal(options.Inputs.Selection, &selection))
	original := selection.Packages
	selection.Packages = []string{"not-a-package"}
	document, err := json.Marshal(selection)
	require.NoError(t, err)
	options.Inputs.Selection = document
	peer, err = recomputePeerSweep(t.Context(), options)
	require.ErrorContains(t, err, "not-a-package")
	require.Nil(t, peer)
	requirePlanningValidationEmptyCheckout(t, parent)

	selection.Packages = original
	options.Inputs.Selection, err = json.Marshal(selection)
	require.NoError(t, err)
	peer, err = recomputePeerSweep(t.Context(), options)
	require.NoError(t, err)
	require.Equal(t, []string{planningPeerEdgeCore}, peer.covered)
	require.NoError(t, peer.close())
	requirePlanningValidationEmptyCheckout(t, parent)
}

func TestPeerPlanningRuntimeRequiresThePinnedImageForSweepAndRelease(t *testing.T) {
	f := newPeerSweepFixture(t)
	ctx := t.Context()
	configPath := filepath.Join(f.root, planningValidationConfigFile)
	writePlanningClosureFile(t, configPath, `{
	  "runtime":{"type":"docker","image":"golang:planning-test"},
	  "scripts":{"test":"echo checked","build":"echo built"},
	  "spaces":{"libs":{"path":["packages"],"flow":{"build":["build"]}}}
	}`)
	loaded, err := config.Load(configPath, nil)
	require.NoError(t, err)
	a := newTestApp(f.root, loaded, zerolog.Nop())
	planned, err := a.selectedPlan(ctx, ReleaseOptions{})
	require.NoError(t, err)
	digest, err := a.calculatePlanDigest(ctx, planned, ReleaseOptions{})
	require.NoError(t, err)
	files, err := a.pinnedConfigFiles()
	require.NoError(t, err)
	invocation, err := a.pinnedInvocation()
	require.NoError(t, err)

	pin := planningPeerEdgeImage + "@sha256:" + strings.Repeat("a", 64)
	images := map[string]string{planningPeerEdgeImage: pin}
	compiled, err := (&release.Executor{PublishGroup: publishByRepository}).CompileTaskGraph(planned)
	require.NoError(t, err)
	require.NoError(t, (runtimePins{images: images}).release(ctx, compiled))
	releaseSelection, releasePolicy, err := a.pinnedReleaseDocuments(ReleaseOptions{})
	require.NoError(t, err)
	sweepSelection, sweepPolicy, err := a.pinnedSweepDocuments("test",
		RunOptions{Window: WindowOptions{Since: f.inputs.SinceAnchor.OID}, Args: []string{"--check"}},
		[]string{planningPeerEdgeCore})
	require.NoError(t, err)
	tasks := []execution.ReservationTask{{Task: planningPeerEdgeCore + ":" + execution.KindRun, Kind: execution.KindRun,
		Placement: execution.ResolveStagePlacement(execution.StageBuild,
			planned.Releases[planningPeerEdgeCore].Pkg.Space.RunOnly.ResolveBuild(), false)}}
	sweepGraph, err := execution.DigestSweepTasks(digest, "test", tasks)
	require.NoError(t, err)

	options := peerReleasePlanningOptions{
		Inputs: execution.PinnedRunInputs{Repositories: capturePlanningPeerEdgeSnapshot(t, f), ConfigFiles: files,
			Invocation: invocation, Selection: releaseSelection, Options: releasePolicy},
		Binding:    execution.ChoreographyRunBinding{Run: "runtime", Generation: "one", PlanDigest: digest, GraphDigest: compiled.Digest()},
		SourceDirs: map[string]string{"": f.root}, MaxPackBytes: planningValidationPackBytes,
		SemanticGraphDigest: compiled.Digest(), CheckoutDir: t.TempDir(), Clock: clock.System{}, Log: zerolog.Nop(),
	}
	releasePlan, err := recomputePeerReleasePlan(ctx, options)
	require.ErrorContains(t, err, invalidRuntimePinError)
	require.Nil(t, releasePlan)
	requirePlanningValidationEmptyCheckout(t, options.CheckoutDir)

	options.Inputs.DockerImages = images
	releasePlan, err = recomputePeerReleasePlan(ctx, options)
	require.NoError(t, err)
	require.Equal(t, compiled.Digest(), releasePlan.compiled.Digest())
	space := releasePlan.plan.Releases[planningPeerEdgeCore].Pkg.Space
	require.Equal(t, pin, execution.RuntimeForPart(space, planningPeerEdgeBuild, "").Image)
	require.NoError(t, releasePlan.close())

	options.Inputs.Selection, options.Inputs.Options = sweepSelection, sweepPolicy
	options.Inputs.SinceAnchor = f.inputs.SinceAnchor
	options.SemanticGraphDigest = sweepGraph
	options.Inputs.DockerImages = map[string]string{planningPeerEdgeImage: "other:" + pin}
	peer, err := recomputePeerSweep(ctx, options)
	require.ErrorContains(t, err, invalidRuntimePinError)
	require.Nil(t, peer)
	requirePlanningValidationEmptyCheckout(t, options.CheckoutDir)

	options.Inputs.DockerImages = images
	peer, err = recomputePeerSweep(ctx, options)
	require.NoError(t, err)
	require.Equal(t, tasks, peer.tasks)
	space = peer.plan.Releases[planningPeerEdgeCore].Pkg.Space
	require.Equal(t, pin, execution.RuntimeForPart(space, "", "test").Image)
	require.NoError(t, peer.close())
	requirePlanningValidationEmptyCheckout(t, options.CheckoutDir)
}
