// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func TestDistributedSweepPinsOnceAndReplaysWithoutRegistry(t *testing.T) {
	const image = "golang:1.26"
	pin := image + "@sha256:" + strings.Repeat("a", 64)
	space := &model.Space{Runtime: &public.Runtime{Type: public.RuntimeDocker, Image: image},
		Scripts: map[string]public.Script{"test": {"true"}}}
	work := &scriptWork{name: "test", covered: map[string]*plan.Release{}}
	names := []string{"one", "two"}
	reset := func() {
		for _, name := range names {
			work.covered[name] = &plan.Release{Pkg: &model.Package{Name: name, Space: space}}
		}
	}
	reset()
	pins := (&App{log: zerolog.Nop()}).newRuntimePins()
	calls := 0
	pins.resolve = func(_ context.Context, selected string) (string, error) {
		calls++
		require.Equal(t, image, selected)
		return pin, nil
	}
	require.NoError(t, pins.sweep(t.Context(), work, names))
	require.Equal(t, 1, calls)
	require.Nil(t, space.Runtimes)
	for _, rel := range work.covered {
		require.Equal(t, pin, execution.RuntimeForPart(rel.Pkg.Space, "", work.name).Image)
	}
	peer := runtimePins{images: pins.images}
	reset()
	require.NoError(t, peer.sweep(t.Context(), work, names))
	peer.images[image] = "other" + pin
	reset()
	require.ErrorContains(t, peer.sweep(t.Context(), work, names), invalidRuntimePinError)
	work.runtime = public.RuntimeOS
	require.NoError(t, peer.sweep(t.Context(), work, names))
	require.Equal(t, public.RuntimeOS, execution.RuntimeForPart(work.covered["one"].Pkg.Space, "", work.name).Type)
	work.runtime = public.RuntimeDocker
	require.ErrorContains(t, peer.sweep(t.Context(), work, names), missingRuntimeImageError)
	work.runtime = "invalid"
	require.ErrorContains(t, peer.sweep(t.Context(), work, names), runtimeOverrideError)
	reset()
	work.runtime = public.RuntimeDocker
	pins.images = nil
	pins.resolve = func(context.Context, string) (string, error) { return "", context.Canceled }
	require.ErrorIs(t, pins.sweep(t.Context(), work, names), context.Canceled)
}

func TestDistributedReleasePinsOnlySelectedBuildStages(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "packages", "core"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "dispat.json"), []byte(`{
 "runtime":{"type":"os"},
 "runtimes":{"stages":{"build":{"type":"docker","build":{"image":"moby/buildkit:stable"}},
 "unused":{"type":"docker","image":"never:queried"}}},
 "scripts":{"build":"dispat:build"},
 "spaces":{"libs":{"path":["packages"],"flow":{"build":["build"]}}}
 }`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "packages", "core", "package.json"), []byte(`{"name":"core","version":"0.0.0"}`), 0o644))
	fixtureGit(t, root, "init", "-q")
	fixtureGit(t, root, "config", "user.name", "Test")
	fixtureGit(t, root, "config", "user.email", "test@example.com")
	fixtureGit(t, root, "add", "-A")
	fixtureGit(t, root, "commit", "-qm", "fix(core): first")
	loaded, err := config.Load(filepath.Join(root, "dispat.json"), nil)
	require.NoError(t, err)
	app := newTestApp(root, loaded, zerolog.Nop())
	selected, err := app.selectedPlan(t.Context(), ReleaseOptions{})
	require.NoError(t, err)
	compiled, err := (&release.Executor{}).CompileTaskGraph(selected)
	require.NoError(t, err)
	const image = "moby/buildkit:stable"
	pin := image + "@sha256:" + strings.Repeat("a", 64)
	pins := app.newRuntimePins()
	pins.resolve = func(_ context.Context, selected string) (string, error) {
		require.Equal(t, image, selected)
		return pin, nil
	}
	require.NoError(t, pins.release(t.Context(), compiled))
	require.Equal(t, image, loaded.Runtimes.Stages["build"].Build.Image)
	require.Equal(t, pin, selected.Releases["core"].Pkg.Space.Runtimes.Stages["build"].Build.Image)
	require.NoError(t, (runtimePins{}).release(t.Context(), compiled))
}
