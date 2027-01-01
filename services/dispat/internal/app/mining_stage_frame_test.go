// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func TestMinedStageFrameSeparatesOnlyDifferentHookRuntimes(t *testing.T) {
	stage := release.BuildStage()
	image := "stage.invalid/test@sha256:" + strings.Repeat("a", 64)
	otherImage := "hook.invalid/test@sha256:" + strings.Repeat("b", 64)
	group := []model.ScriptSpan{{Settle: model.SettleRace, Members: []model.ScriptMember{
		{Name: "one", Commands: []string{"first"}}, {Name: "two", Commands: []string{"second"}},
	}}}
	for _, tc := range []struct {
		name     string
		frame    release.StageFrame
		runtimes map[string]public.Runtime
		want     *release.StageFrame
	}{
		{
			name:  "mixed host and distinct Docker hooks stay outside grouped main",
			frame: release.StageFrame{BeforeSpans: group, CommandSpans: group, AfterSpans: group},
			runtimes: map[string]public.Runtime{
				"beforeBuild": {Type: public.RuntimeOS},
				"postBuild":   {Type: public.RuntimeDocker, Image: otherImage},
			},
			want: &release.StageFrame{CommandSpans: group},
		},
		{
			name:  "explicit main stage and hook overrides resolve independently",
			frame: release.StageFrame{BeforeSpans: group, CommandSpans: group, AfterSpans: group},
			runtimes: map[string]public.Runtime{
				"BUILD":     {Type: public.RuntimeDocker, Image: otherImage},
				"POSTBUILD": {Type: public.RuntimeDocker, Image: otherImage},
			},
			want: &release.StageFrame{CommandSpans: group, AfterSpans: group},
		},
		{
			name:  "compatible grouped hook carries the neighboring plain main",
			frame: release.StageFrame{BeforeSpans: group, Commands: []string{"build"}, After: []string{"post"}},
			want:  &release.StageFrame{BeforeSpans: group, Commands: []string{"build"}, After: []string{"post"}},
		},
		{
			name:     "plain main with a host group retains the ordinary offer",
			frame:    release.StageFrame{BeforeSpans: group, Commands: []string{"build"}},
			runtimes: map[string]public.Runtime{"beforeBuild": {Type: public.RuntimeOS}},
		},
		{
			name:  "a compatible grouped post hook can be the only mined part",
			frame: release.StageFrame{AfterSpans: group},
			want:  &release.StageFrame{AfterSpans: group},
		},
		{
			name:     "a hook-only host group has no miner work",
			frame:    release.StageFrame{AfterSpans: group},
			runtimes: map[string]public.Runtime{"postBuild": {Type: public.RuntimeOS}},
		},
		{
			name:  "ordinary before main and after retain their release path",
			frame: release.StageFrame{Before: []string{"pre"}, Commands: []string{"build"}, After: []string{"post"}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			space := &model.Space{Runtime: &public.Runtime{Type: public.RuntimeDocker, Image: image},
				Runtimes: &public.Runtimes{Stages: tc.runtimes}}
			require.Equal(t, tc.want, selectGroupedMinedFrame(space, stage, tc.frame))
		})
	}
}
