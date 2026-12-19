package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/config"
)

func TestDockerPinReconciliation(t *testing.T) {
	digest := "@sha256:" + strings.Repeat("a", 64)
	stale := "@sha256:" + strings.Repeat("b", 64)
	dir := t.TempDir()
	input := filepath.Join(dir, "dispat.yaml")
	require.NoError(t, os.WriteFile(input, []byte("runtime: {image: registry.local:5000/base:1}"), 0o600))
	sources := []config.RuntimeSource{
		{Path: input, Keys: []string{"runtime", "image"}, Image: "registry.local:5000/base:1"},
		{Path: input, Keys: []string{"runtime", "image"}, Image: "registry.local:5000/base:1" + stale},
		{Path: input, Keys: []string{"runtime", "image"}, Image: "registry.local:5000/base" + stale},
		{Path: input, Keys: []string{"runtime", "image"}, Image: "base" + stale},
	}
	calls := 0
	resolve := func(ctx context.Context, image string) (string, error) {
		calls++
		require.Equal(t, "registry.local:5000/base:1", image)
		return image + digest, nil
	}
	changes, err := dockerChanges(context.Background(), sources, resolve)
	require.NoError(t, err)
	require.Len(t, changes, 1)
	require.Equal(t, 1, calls)
	require.Equal(t, sources[0].Image+digest, changes[0].pin)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = dockerChanges(ctx, sources, resolve)
	require.ErrorIs(t, err, context.Canceled)
	failure := errors.New("registry unavailable")
	_, err = dockerChanges(context.Background(), sources, func(context.Context, string) (string, error) { return "", failure })
	require.ErrorIs(t, err, failure)
}

func TestComputeDockerTOMLEditsPreserveUnrelatedSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.toml")
	const initial = "[runtime]\nimage = 'node:24' # keep this\n[runtimes.scripts]\nBuild = { build = {image = 'node:24'} }\n"
	require.NoError(t, os.WriteFile(path, []byte(initial), 0o600))
	pin := "node:24@sha256:" + strings.Repeat("a", 64)
	edits := []config.Edit{{KeyPath: []string{"runtime", "image"}, Value: pin}, {KeyPath: []string{"runtimes", "scripts", "build", "build", "image"}, Value: pin}}
	apply, err := prepareDockerEdits(path, edits)
	require.NoError(t, err)
	require.NoError(t, apply())
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, strings.ReplaceAll(initial, "'node:24'", `"`+pin+`"`), string(data))
	require.ErrorContains(t, apply(), dockerTOMLChanged)
	_, err = prepareDockerEdits(path, []config.Edit{{KeyPath: []string{"runtime", "unknown"}, Value: pin}})
	require.ErrorContains(t, err, "no TOML image")
}
