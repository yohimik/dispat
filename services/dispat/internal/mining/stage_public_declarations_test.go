//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package mining

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func publicGroupedFixtureFrame() release.StageFrame {
	part := func(phase string) []model.ScriptSpan {
		spans := fixtureStageGroup(model.SettleAll, []string{"echo " + phase + "-first"},
			[]string{"echo " + phase + "-second", "echo " + phase + "-second-extra"})
		return append(spans, model.ScriptSpan{Commands: []string{"echo " + phase + "-ordinary-sibling"}})
	}
	return release.StageFrame{BeforeSpans: part("before"), CommandSpans: part("commands"), AfterSpans: part("after")}
}

func TestPublicGroupedMinedStageChecksEveryPublishedDeclaration(t *testing.T) {
	repo, _ := localMailbox(t)
	ctx := t.Context()
	image := "fixture.invalid/image@sha256:" + strings.Repeat("a", 64)
	manifest := "fixture.invalid/image@sha256:" + strings.Repeat("b", 64)
	unpublishedImage := "fixture.invalid/private@sha256:" + strings.Repeat("c", 64)
	frame := publicGroupedFixtureFrame()
	var config strings.Builder
	fmt.Fprintf(&config, "runtime: {type: docker, image: %s}\nscripts:\n", image)
	for _, phase := range [][]model.ScriptSpan{frame.BeforeSpans, frame.CommandSpans, frame.AfterSpans} {
		for _, span := range phase {
			for _, commands := range append([][]string{span.Commands}, fixtureMemberCommands(span.Members)...) {
				for _, command := range commands {
					fmt.Fprintf(&config, "  %s: %q\n", strings.TrimPrefix(command, "echo "), command)
				}
			}
		}
	}
	require.NoError(t, os.WriteFile(filepath.Join(repo.dir, "dispat.yaml"), []byte(config.String()), 0o600))
	// Neither an arbitrary committed file nor another configuration file
	// absent from the source commit proves a declaration public.
	require.NoError(t, os.WriteFile(filepath.Join(repo.dir, "notes.txt"), []byte("echo private-notes\n"), 0o600))
	for _, args := range [][]string{{"add", "dispat.yaml", "notes.txt"}, {"commit", "-qm", "published declarations"},
		{"remote", "add", "origin", repo.source}, {"push", "origin", "HEAD:refs/heads/main"}} {
		_, err := repo.git(ctx, nil, args...)
		require.NoError(t, err)
	}
	require.NoError(t, os.WriteFile(filepath.Join(repo.dir, "dispat.override.yaml"),
		[]byte("scripts: {private: echo private-untracked}\n"), 0o600))
	cfg := &models.ExecutionConfig{Decentralized: &models.MarketplaceConfig{
		Enabled: true, Releases: true, Visibility: "public", Sonic: &models.SonicConfig{},
		Verification: &models.Verification{RequiredMatches: 2, MaximumMiners: 2},
	}}
	session := NewSession(repo.dir, cfg, zerolog.Nop(), true)
	require.NotNil(t, session)
	session.images.Store(image, func() (imagePins, error) { return imagePins{image, manifest}, nil })
	session.images.Store(unpublishedImage, func() (imagePins, error) { return imagePins{unpublishedImage, manifest}, nil })
	task := Task{Name: "fixture:build", Dir: repo.dir, Frame: &frame,
		Runtime:  &models.Runtime{Type: models.RuntimeDocker, Image: image},
		Listings: []string{"DISPAT_STAGE=build"}, Outputs: []string{"dist"}}
	work, err := session.prepare(ctx, task)
	require.NoError(t, err)
	require.False(t, work.Terms.IsPrivate)
	require.False(t, work.Terms.IsBonded)
	require.Equal(t, image, work.Image)
	require.Equal(t, manifest, work.Manifest)
	require.NotEmpty(t, work.Source)

	for _, phase := range []struct {
		name  string
		spans func(*release.StageFrame) []model.ScriptSpan
	}{
		{name: "before", spans: func(f *release.StageFrame) []model.ScriptSpan { return f.BeforeSpans }},
		{name: "command", spans: func(f *release.StageFrame) []model.ScriptSpan { return f.CommandSpans }},
		{name: "after", spans: func(f *release.StageFrame) []model.ScriptSpan { return f.AfterSpans }},
	} {
		for _, edit := range []struct {
			name   string
			mutate func([]model.ScriptSpan)
			want   string
		}{
			{name: "first member", mutate: func(spans []model.ScriptSpan) {
				spans[0].Members[0].Commands[0] = "echo private-notes"
			}, want: unprovenPublicSourceError},
			{name: "later member command", mutate: func(spans []model.ScriptSpan) {
				spans[0].Members[1].Commands[1] = "echo private-untracked"
			}, want: unprovenPublicSourceError},
			{name: "ordinary sibling", mutate: func(spans []model.ScriptSpan) {
				spans[1].Commands[0] = "echo private-ordinary"
			}, want: unprovenPublicSourceError},
			{name: "line boundary", mutate: func(spans []model.ScriptSpan) {
				spans[0].Members[0].Commands[0] += "\necho private-command"
			}, want: uncommittedDeclarationError},
		} {
			t.Run(phase.name+"/"+edit.name, func(t *testing.T) {
				frame := publicGroupedFixtureFrame()
				changed := task
				changed.Frame = &frame
				edit.mutate(phase.spans(&frame))
				_, err := session.prepare(ctx, changed)
				require.ErrorContains(t, err, edit.want)
			})
		}
	}
	t.Run("image", func(t *testing.T) {
		task.Runtime = &models.Runtime{Type: models.RuntimeDocker, Image: unpublishedImage}
		_, err := session.prepare(ctx, task)
		require.ErrorContains(t, err, unprovenPublicSourceError)
	})
}

func fixtureMemberCommands(members []model.ScriptMember) [][]string {
	commands := make([][]string, len(members))
	for i, member := range members {
		commands[i] = member.Commands
	}
	return commands
}

type groupedV2IndexRunner struct {
	commands         []string
	withEmptyIndices []string
}

func (r *groupedV2IndexRunner) Run(_ context.Context, _, command string, env []string, _, _ io.Writer) error {
	r.commands = append(r.commands, command)
	if slices.Contains(env, "DISPAT_OUTPUTS=") && slices.Contains(env, "DISPAT_ARTIFACTS=") {
		r.withEmptyIndices = append(r.withEmptyIndices, command)
	}
	return nil
}

func TestGroupedMinedV2InitializesEmptyOutputIndicesInEveryPhase(t *testing.T) {
	root := filepath.Join(t.TempDir(), "source")
	require.NoError(t, os.Mkdir(root, 0o700))
	work := fixtureGroupedMineWork(model.SettleAll)
	work.Outputs = nil
	work.CommandSpans = fixtureStageGroup(model.SettleAll, []string{"build-one"}, []string{"build-two"})
	runner := &groupedV2IndexRunner{}
	frame := testPreparedGroupedMine(t, root, work, runner)
	result, err := frame.run(t.Context(), "one-approved-stage", func() error { return nil })
	require.NoError(t, err)
	require.True(t, result.Success)
	require.Equal(t, []string{"before-one", "before-two", "build-one", "build-two",
		"post-one", "post-two"}, runner.commands)
	require.Equal(t, runner.commands, runner.withEmptyIndices)
}
