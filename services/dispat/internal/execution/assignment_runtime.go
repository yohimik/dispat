// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

const (
	assignmentRuntimeError   = "execution: assignment requires OS or an immutable Docker image"
	assignmentBuildError     = "execution: dispat:build requires a Docker build definition and no other command"
	assignmentSpanShapeError = "execution: signed frame part has invalid script spans"
	// A node of an earlier protocol would ignore the runtime and run the
	// frame on its host.
	assignmentRuntimeProtocolErrorFormat = "execution: task %s names a script runtime, which protocol %d predates; only a run signed with protocol %d or later can place it on another node"
)

// RuntimeForPart selects the script policy for a sweep and a separate stage
// policy for each release hook. A missing policy preserves the legacy wire form.
func RuntimeForPart(space *model.Space, stage, name string) *public.Runtime {
	if space.Runtimes != nil {
		if name != "" {
			if _, value, ok := public.FoldLookup(space.Runtimes.Scripts, name); ok {
				return &value
			}
		} else if _, value, ok := public.FoldLookup(space.Runtimes.Stages, stage); ok {
			return &value
		}
	}
	return space.Runtime
}

func cloneRuntime(r *public.Runtime) *public.Runtime {
	if r == nil {
		return nil
	}
	result := *r
	if r.Build != nil {
		build := *r.Build
		build.Args = maps.Clone(build.Args)
		build.Contexts = maps.Clone(build.Contexts)
		build.Secrets = maps.Clone(build.Secrets)
		build.Platforms = slices.Clone(build.Platforms)
		build.CacheFrom = slices.Clone(build.CacheFrom)
		build.CacheTo = slices.Clone(build.CacheTo)
		result.Build = &build
	}
	return &result
}

// Each part has an independent runtime. In particular a Buildx target for
// build must not change how a beforeBuild or postBuild script executes.
func assignmentFrame(request release.StageRequest, name string) *AssignmentFrame {
	space, stage := request.Release.Pkg.Space, request.Stage
	frame := &AssignmentFrame{
		Commands:     slices.Clone(request.Frame.Commands),
		CommandSpans: cloneScriptSpans(request.Frame.CommandSpans),
	}
	if len(frame.Commands) > 0 || len(frame.CommandSpans) > 0 {
		frame.Runtime = cloneRuntime(RuntimeForPart(space, stage, name))
	}
	if name != "" {
		return frame
	}
	if len(request.Frame.Before) > 0 || len(request.Frame.BeforeSpans) > 0 {
		frame.Before = slices.Clone(request.Frame.Before)
		frame.BeforeSpans = cloneScriptSpans(request.Frame.BeforeSpans)
		frame.BeforeRuntime = cloneRuntime(RuntimeForPart(space, "before"+formatStageTitle(stage), ""))
	}
	if len(request.Frame.After) > 0 || len(request.Frame.AfterSpans) > 0 {
		frame.After = slices.Clone(request.Frame.After)
		frame.AfterSpans = cloneScriptSpans(request.Frame.AfterSpans)
		frame.AfterRuntime = cloneRuntime(RuntimeForPart(space, "post"+formatStageTitle(stage), ""))
	}
	return frame
}

// cloneScriptSpans gives the signed template and every bound assignment its
// own copy of the complete executable frame.
func cloneScriptSpans(spans []model.ScriptSpan) []model.ScriptSpan {
	cloned := slices.Clone(spans)
	for i := range cloned {
		cloned[i].Commands = slices.Clone(cloned[i].Commands)
		cloned[i].Members = slices.Clone(cloned[i].Members)
		for j := range cloned[i].Members {
			member := &cloned[i].Members[j]
			member.Commands = slices.Clone(member.Commands)
		}
	}
	return cloned
}

func (f *AssignmentFrame) hasSpans() bool {
	return f != nil && (len(f.BeforeSpans) != 0 || len(f.CommandSpans) != 0 || len(f.AfterSpans) != 0)
}

// IsRuntimeBearing answers whether any part of the frame names a runtime
// other than the host, which only a reader of ChoreographyRuntimeProtocolVersion
// or later honours. An explicit OS runtime means what an earlier reader does.
func (f *AssignmentFrame) IsRuntimeBearing() bool {
	return f != nil && (isOffHostRuntime(f.BeforeRuntime) || isOffHostRuntime(f.Runtime) || isOffHostRuntime(f.AfterRuntime))
}

func isOffHostRuntime(r *public.Runtime) bool {
	return r != nil && (r.Type != public.RuntimeOS || r.Image != "" || r.Build != nil)
}

// checkRuntimeProtocol refuses a runtime-bearing frame in a message whose
// protocol predates runtimes, before the frame reaches any node.
func (f *AssignmentFrame) checkRuntimeProtocol(task string, protocol int) error {
	if !f.IsRuntimeBearing() || IsRuntimeFrameProtocol(protocol) {
		return nil
	}
	return fmt.Errorf(assignmentRuntimeProtocolErrorFormat, task, protocol, ChoreographyRuntimeProtocolVersion)
}

func (f *AssignmentFrame) checkRuntimes() error {
	if f == nil {
		return nil
	}
	if err := checkAssignmentFramePart(f.BeforeRuntime, f.Before, f.BeforeSpans); err != nil {
		return err
	}
	if err := checkAssignmentFramePart(f.Runtime, f.Commands, f.CommandSpans); err != nil {
		return err
	}
	return checkAssignmentFramePart(f.AfterRuntime, f.After, f.AfterSpans)
}

func checkAssignmentFramePart(runtime *public.Runtime, commands []string, spans []model.ScriptSpan) error {
	if len(spans) == 0 {
		return checkAssignmentRuntime(runtime, commands)
	}
	if len(commands) != 0 {
		return errors.New(assignmentSpanShapeError)
	}
	hasGroup := false
	for _, span := range spans {
		if len(span.Members) == 0 {
			if span.Settle != "" {
				return errors.New(assignmentSpanShapeError)
			}
			if err := checkAssignmentRuntime(runtime, span.Commands); err != nil {
				return err
			}
			continue
		}
		hasGroup = true
		if len(span.Commands) != 0 || span.Settle != "" && !model.IsValidSettle(span.Settle) {
			return errors.New(assignmentSpanShapeError)
		}
		for _, member := range span.Members {
			if member.Name == "" {
				return errors.New(assignmentSpanShapeError)
			}
			if err := checkAssignmentRuntime(runtime, member.Commands); err != nil {
				return err
			}
		}
	}
	if !hasGroup {
		return errors.New(assignmentSpanShapeError)
	}
	return nil
}

func checkAssignmentRuntime(r *public.Runtime, commands []string) error {
	build := r != nil && r.Build != nil
	for _, command := range commands {
		if build && command != public.BuildCommand || !build && script.IsBuildCommand(command) {
			return errors.New(assignmentBuildError)
		}
	}
	if r == nil || r.Type == public.RuntimeOS && !build && r.Image == "" {
		return nil
	}
	if r.Type != public.RuntimeDocker || build == (r.Image != "") {
		return errors.New(assignmentRuntimeError)
	}
	image := r.Image
	if build {
		image = r.Build.Image
	}
	return script.ValidateDockerPin(image)
}

// FrameStages names the command-bearing parts that need runtime resolution.
func FrameStages(request release.StageRequest) []string {
	var stages []string
	if len(request.Frame.Before) > 0 || len(request.Frame.BeforeSpans) > 0 {
		stages = append(stages, "before"+formatStageTitle(request.Stage))
	}
	if len(request.Frame.Commands) > 0 || len(request.Frame.CommandSpans) > 0 {
		stages = append(stages, request.Stage)
	}
	if len(request.Frame.After) > 0 || len(request.Frame.AfterSpans) > 0 {
		stages = append(stages, "post"+formatStageTitle(request.Stage))
	}
	return stages
}
