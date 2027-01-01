// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

//go:build linux || darwin

package execution

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

func TestWorkerGroupedFramePreservesUnsettledEffectsThroughDrain(t *testing.T) {
	for _, tc := range []struct {
		name       string
		before     bool
		badCleanup string
		builds     string
		mainRan    bool
		wantPart   string
	}{
		{name: "late command failure with cleanup", builds: "2\n", mainRan: true},
		{name: "late cleanup failure masks successful race", badCleanup: "2", builds: "2\n", mainRan: true, wantPart: release.PartAfter},
		{name: "before hook uncertainty stops the entire frame", before: true, badCleanup: "1", builds: "1\n", wantPart: release.PartBefore},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			count := filepath.Join(root, "build-count")
			t.Setenv("PATH", root+string(filepath.ListSeparator)+os.Getenv("PATH"))
			t.Setenv(script.DockerImageEnv, "")
			t.Setenv("F1_BUILD_COUNT", count)
			t.Setenv("F1_BAD_CLEANUP", tc.badCleanup)
			require.NoError(t, os.WriteFile(filepath.Join(root, "docker"), []byte(`#!/bin/sh
case "$1/$2" in
buildx/build)
  n=0
  if test -f "$F1_BUILD_COUNT"; then read n < "$F1_BUILD_COUNT"; fi
  n=$((n+1))
  printf '%s\n' "$n" > "$F1_BUILD_COUNT"
  if test "$n" = 2; then exit 7; fi
  ;;
buildx/rm)
  read n < "$F1_BUILD_COUNT"
  if test "$n" = "$F1_BAD_CLEANUP"; then exit 8; fi
  ;;
esac
exit 0
`), 0o700))
			runtime := &public.Runtime{Type: public.RuntimeDocker, Build: &public.RuntimeBuild{
				Image: assignmentTestImage, Context: ".",
			}}
			group := frameSpanTestGroup(model.SettleRace, public.BuildCommand, public.BuildCommand)
			frame := &AssignmentFrame{Commands: []string{"touch main"}}
			if tc.before {
				frame.BeforeRuntime, frame.BeforeSpans = runtime, group
				frame.After = []string{"touch post"}
			} else {
				frame.AfterRuntime, frame.AfterSpans = runtime, group
			}
			task := &claimedTask{commandEnd: make(chan struct{})}
			assignment := Assignment{Header: Header{Kind: KindBuild}, Package: &AssignmentPackage{Name: "core"}, Frame: frame}
			worker := Worker{Node: "test"}
			outcome := worker.runFrame(t.Context(), taskFrameOptions{Task: task, Assignment: assignment,
				CheckoutRoot: root, Dir: root, Log: zerolog.Nop()})
			builds, err := os.ReadFile(count)
			require.NoError(t, err)
			require.Equal(t, tc.builds, string(builds))
			if tc.mainRan {
				require.FileExists(t, filepath.Join(root, "main"))
			} else {
				require.NoFileExists(t, filepath.Join(root, "main"))
				require.NoFileExists(t, filepath.Join(root, "post"))
			}
			ended, unsettled := task.commandEndState()
			if tc.wantPart == "" {
				require.Equal(t, StatusSucceeded, outcome.status)
				require.False(t, outcome.unsettledEffects)
				require.False(t, ended, "the frame can hand off command completion to task capture")
				return
			}
			require.Equal(t, StatusFailed, outcome.status)
			require.Equal(t, tc.wantPart, outcome.failedPart)
			require.True(t, outcome.unsettledEffects)
			require.True(t, ended)
			require.True(t, unsettled, "a held successor cannot treat this as a clean command end")
		})
	}
}
