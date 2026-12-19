// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

const assignmentTestImage = "localhost:5000/dispat/worker:rc@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func TestSignedFrameRuntimeIncludesHooksAndImmutableBuildDefinition(t *testing.T) {
	build := &public.RuntimeBuild{Image: assignmentTestImage, Args: map[string]string{"version": "rc"}, Contexts: map[string]string{"source": "."}, Secrets: map[string]string{"id": "TOKEN"}, Platforms: []string{"linux/amd64"}, CacheFrom: []string{"type=gha"}}
	space := &model.Space{
		Runtime:  &public.Runtime{Type: public.RuntimeOS},
		Runtimes: &public.Runtimes{Stages: map[string]public.Runtime{"BUILD": {Type: public.RuntimeDocker, Build: build}, "beforeBuild": {Type: public.RuntimeDocker, Image: assignmentTestImage}}}}
	request := release.StageRequest{Stage: StageBuild, Release: &plan.Release{Pkg: &model.Package{Space: space}},
		Frame: release.StageFrame{Before: []string{"true"}, Commands: []string{public.BuildCommand}, After: []string{"true"}}}
	require.Equal(t, []string{"beforeBuild", "build", "postBuild"}, FrameStages(request))
	template := ChoreographyCompiledTemplate{Task: compiledTemplateTestTask, Kind: KindBuild, Weight: 1, Frame: assignmentFrame(request, "")}
	require.Equal(t, assignmentTestImage, template.Frame.BeforeRuntime.Image)
	require.Equal(t, public.RuntimeOS, template.Frame.AfterRuntime.Type)
	build.Args["version"] = "wrong"
	require.Equal(t, "rc", template.Frame.Runtime.Build.Args["version"])
	bind := func(protocol int) (Assignment, error) {
		return BindChoreographyCompiledTemplate(ChoreographyTemplateBindingOptions{
			BootstrapProtocol: protocol, Template: template, Bindings: ChoreographyTaskBindings{Repositories: []AssignmentRepository{{Name: "source"}}},
			Header:       Header{Kind: KindBuild, Task: template.Task, Attempt: 1, Node: "worker", Branch: compiledTemplateTestBranch},
			BootstrapOID: "bootstrap", GraphDigest: "graph"})
	}
	for _, earlier := range []int{0, ChoreographyProtocolVersion, ChoreographyInterpretationProtocolVersion} {
		_, err := bind(earlier)
		require.ErrorContains(t, err, fmt.Sprintf("names a script runtime, which protocol %d predates", earlier))
	}
	assignment, err := bind(ChoreographyRuntimeProtocolVersion)
	require.NoError(t, err)
	require.NoError(t, VerifyChoreographyAssignmentTemplate(template, assignment))
	assignment.Frame.Runtime.Build.Args["version"] = "tampered"
	require.Error(t, VerifyChoreographyAssignmentTemplate(template, assignment))
	require.Equal(t, "rc", template.Frame.Runtime.Build.Args["version"])
	assignment.Frame.Runtime = cloneRuntime(template.Frame.Runtime)
	assignment.Frame.BeforeRuntime = nil
	require.Error(t, VerifyChoreographyAssignmentTemplate(template, assignment))
}

func TestSignedFrameRuntimeRejectsMutableTagsAndBuildxFallback(t *testing.T) {
	for _, frame := range []*AssignmentFrame{
		{Before: []string{"true"}, BeforeRuntime: &public.Runtime{Type: "other"}},
		{After: []string{"true"}, AfterRuntime: &public.Runtime{Type: public.RuntimeDocker, Image: "node:24"}},
		{Commands: []string{public.BuildCommand}},
		{Commands: []string{"true"}, Runtime: &public.Runtime{Type: public.RuntimeDocker, Build: &public.RuntimeBuild{Image: assignmentTestImage}}},
		{Commands: []string{public.BuildCommand}, Runtime: &public.Runtime{Type: public.RuntimeDocker, Build: &public.RuntimeBuild{Image: "moby/buildkit:latest"}}},
		{Commands: []string{"true"}, Runtime: &public.Runtime{Type: public.RuntimeOS, Image: assignmentTestImage}},
	} {
		_, err := DigestChoreographyCompiledTemplate(ChoreographyCompiledTemplate{Task: compiledTemplateTestTask, Kind: KindBuild, Weight: 1, Frame: frame})
		require.Error(t, err)
		outcome := (&Worker{}).runFrame(t.Context(), taskFrameOptions{Assignment: Assignment{Frame: frame}, Log: zerolog.Nop()})
		require.Equal(t, StatusFailed, outcome.status)
		require.Equal(t, release.PartInputs, outcome.failedPart)
	}
}

func TestSignedSweepRunsInsideDockerCheckout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX Docker fixture")
	}
	root := t.TempDir()
	t.Setenv("PATH", root+string(filepath.ListSeparator)+os.Getenv("PATH"))
	t.Setenv(script.DockerImageEnv, "")
	t.Setenv("CALLS", filepath.Join(root, "calls"))
	require.NoError(t, os.WriteFile(filepath.Join(root, "docker"), []byte("#!/bin/sh\necho \"$*\" >> \"$CALLS\"\n"), 0o755))
	space := &model.Space{Runtime: &public.Runtime{Type: public.RuntimeOS}, Runtimes: &public.Runtimes{Scripts: map[string]public.Runtime{"test": {Type: public.RuntimeDocker, Image: assignmentTestImage}}}}
	frame := assignmentFrame(release.StageRequest{Release: &plan.Release{Pkg: &model.Package{Space: space}},
		Frame: release.StageFrame{Commands: []string{"echo host > host"}}}, "Test")
	assignment := Assignment{Header: Header{Kind: KindRun}, Package: &AssignmentPackage{Name: "core"}, Script: "Test", Frame: frame}
	worker := Worker{Node: "test"}
	outcome := worker.runFrame(t.Context(), taskFrameOptions{Assignment: assignment, CheckoutRoot: root, Dir: root, Log: zerolog.Nop()})
	require.Equal(t, StatusSucceeded, outcome.status)
	require.NoFileExists(t, filepath.Join(root, "host"))
	calls, err := os.ReadFile(filepath.Join(root, "calls"))
	require.NoError(t, err)
	require.Contains(t, string(calls), "--workdir "+root)
	require.Contains(t, string(calls), strings.Replace(assignmentTestImage, ":rc@", "@", 1))
	require.NotContains(t, string(calls), "imagetools")
}

func TestRuntimeFramesNeedTheRuntimeProtocol(t *testing.T) {
	image := &public.Runtime{Type: public.RuntimeDocker, Image: assignmentTestImage}
	host := &public.Runtime{Type: public.RuntimeOS}
	for _, frame := range []*AssignmentFrame{nil, {Commands: []string{"true"}}, {Commands: []string{"true"}, Runtime: host, BeforeRuntime: host}} {
		require.False(t, frame.IsRuntimeBearing())
		require.NoError(t, frame.checkRuntimeProtocol("task", ProtocolVersion))
	}
	for _, frame := range []*AssignmentFrame{{Runtime: image}, {BeforeRuntime: image}, {AfterRuntime: image}, {Runtime: &public.Runtime{Type: public.RuntimeDocker, Build: &public.RuntimeBuild{Image: assignmentTestImage}}}} {
		require.True(t, frame.IsRuntimeBearing())
		require.ErrorContains(t, frame.checkRuntimeProtocol("task", ProtocolVersion), "task task names a script runtime, which protocol 2 predates; only a run signed with protocol 5 or later")
		require.NoError(t, frame.checkRuntimeProtocol("task", ChoreographyDependencyScopedProtocolVersion))
	}
	require.False(t, IsRuntimeFrameProtocol(ChoreographyInterpretationProtocolVersion))
	require.True(t, IsRuntimeFrameProtocol(ChoreographyBootstrapProtocol(DistributionCompilation)))
}

func TestAnAssignmentOfferRefusesARuntimeFrameUnderAnEarlierProtocol(t *testing.T) {
	pool := newTestPool(linuxNode(1))
	lease, err := pool.AcquireNear(t.Context(), nil, PlacementWorker, "")
	require.NoError(t, err)
	assignment := &Assignment{Header: Header{Protocol: ProtocolVersion, Kind: KindBuild, Task: "api:build", Attempt: 1},
		Frame: &AssignmentFrame{Commands: []string{"true"}, Runtime: &public.Runtime{Type: public.RuntimeDocker, Image: assignmentTestImage}}}
	_, err = (&Coordinator{}).offerAssignment(t.Context(), lease, "api:build", assignment)
	require.ErrorContains(t, err, "task api:build names a script runtime, which protocol 2 predates")
	again, err := pool.AcquireNear(t.Context(), nil, PlacementWorker, "")
	require.NoError(t, err, "the refused offer returned its slot")
	again.Release()
}
