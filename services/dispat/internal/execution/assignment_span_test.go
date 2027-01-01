// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package execution

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func frameSpanTestGroup(settle, first, second string) []model.ScriptSpan {
	return []model.ScriptSpan{{Settle: settle, Members: []model.ScriptMember{
		{Name: "first", Commands: []string{first}},
		{Name: "second", Commands: []string{second}},
	}}}
}

func TestSignedFrameSpansOmitFlatShadowsAndBindNestedBytes(t *testing.T) {
	space := &model.Space{
		BeforeBuildScript: []string{"echo before1", "echo before2"},
		BuildScript:       []string{"echo build1", "echo build2"},
		PostBuildScript:   []string{"echo after"},
		StageScriptGroups: map[string][]model.ScriptSpan{
			"beforeBuild": frameSpanTestGroup(model.SettleAll, "echo before1", "echo before2"),
			"build":       frameSpanTestGroup(model.SettleRace, "echo build1", "echo build2"),
		},
		Runtimes: &public.Runtimes{Stages: map[string]public.Runtime{
			"beforeBuild": {Type: public.RuntimeDocker, Image: assignmentTestImage},
		}},
	}
	request := release.StageRequest{Stage: StageBuild, Release: &plan.Release{Pkg: &model.Package{Space: space}},
		Frame: release.BuildStage().RenderFrame(space)}
	require.Equal(t, []string{"beforeBuild", "build", "postBuild"}, FrameStages(request))
	frame := assignmentFrame(request, "")
	document, err := json.Marshal(frame)
	require.NoError(t, err)
	require.JSONEq(t, `{"beforeRuntime":{"type":"docker","image":"`+assignmentTestImage+`"},"after":["echo after"],
		"beforeSpans":[{"members":[{"name":"first","commands":["echo before1"]},{"name":"second","commands":["echo before2"]}],"settle":"all"}],
		"commandSpans":[{"members":[{"name":"first","commands":["echo build1"]},{"name":"second","commands":["echo build2"]}],"settle":"race"}]}`, string(document))
	var decoded AssignmentFrame
	require.NoError(t, strictJSON(document, &decoded))
	require.Equal(t, *frame, decoded)
	for _, key := range []string{"beforeBuild", "build"} {
		space.StageScriptGroups[key][0].Members[0].Commands[0] = "mutated configuration"
	}
	require.Equal(t, "echo before1", frame.BeforeSpans[0].Members[0].Commands[0])
	require.Equal(t, "echo build1", frame.CommandSpans[0].Members[0].Commands[0])

	template := ChoreographyCompiledTemplate{Task: "core:build", Kind: KindBuild, Weight: 1, Frame: frame}
	assignment, err := BindChoreographyCompiledTemplate(ChoreographyTemplateBindingOptions{
		BootstrapProtocol: ChoreographyRuntimeProtocolVersion,
		Template:          template,
		Bindings:          ChoreographyTaskBindings{Repositories: []AssignmentRepository{{Name: "source"}}},
		Header: Header{Protocol: ChoreographyProtocolVersion, Kind: KindBuild, Task: template.Task,
			Attempt: 1, Node: "worker", Branch: compiledTemplateTestBranch},
		BootstrapOID: "bootstrap", GraphDigest: "graph",
	})
	require.NoError(t, err)
	require.NoError(t, VerifyChoreographyAssignmentTemplate(template, assignment))
	assignment.Frame.CommandSpans[0].Members[0].Commands[0] = "changed assignment"
	require.Error(t, VerifyChoreographyAssignmentTemplate(template, assignment))
	require.Equal(t, "echo build1", frame.CommandSpans[0].Members[0].Commands[0])
	assignment.Frame.CommandSpans[0].Members[0].Commands[0] = "echo build1"
	assignment.Frame.BeforeSpans[0].Settle = model.SettleAny
	require.Error(t, VerifyChoreographyAssignmentTemplate(template, assignment))
	require.Equal(t, model.SettleAll, frame.BeforeSpans[0].Settle)

	plain, err := json.Marshal(&AssignmentFrame{Before: []string{"pre"}, Commands: []string{"main"}, After: []string{"post"}})
	require.NoError(t, err)
	require.Equal(t, `{"before":["pre"],"commands":["main"],"after":["post"]}`, string(plain))
}

func TestSigningGroupedFrameValidatesBothRepresentationsAndMemberCommands(t *testing.T) {
	for _, tc := range []struct {
		name  string
		frame AssignmentFrame
		want  string
	}{
		{"flat shadow", AssignmentFrame{Commands: []string{"echo flat"}, CommandSpans: frameSpanTestGroup(model.SettleAll, "one", "two")}, assignmentSpanShapeError},
		{"unknown settle", AssignmentFrame{BeforeSpans: frameSpanTestGroup("first", "one", "two")}, assignmentSpanShapeError},
		{"plain spans only", AssignmentFrame{AfterSpans: []model.ScriptSpan{{Commands: []string{"true"}}}}, assignmentSpanShapeError},
		{"host Buildx marker in a late member", AssignmentFrame{CommandSpans: frameSpanTestGroup(model.SettleRace, "true", public.BuildCommand)}, assignmentBuildError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := DigestChoreographyCompiledTemplate(ChoreographyCompiledTemplate{
				Task: "core:build", Kind: KindBuild, Weight: 1, Frame: &tc.frame,
			})
			require.ErrorContains(t, err, tc.want)
		})
	}
}
