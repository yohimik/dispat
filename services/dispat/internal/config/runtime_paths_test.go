package config

import (
	"github.com/stretchr/testify/require"
	public "github.com/yohimik/dispat/pkg/models"
	"testing"
)

const (
	sourceBaseImage  = "base:1"
	sourceBuildImage = "builder:2"
	sourceScript     = "check"
	sourceStage      = "build"
)

func TestRuntimeDecodingChecksBuildOutputAndPreservesEarlierSettings(t *testing.T) {
	const destination = "destination"
	const output = "output"
	const folder = "out"
	const upper = "CHECK"
	const required = "requires exactly one"
	const invalidOutput = "requires cacheonly"
	const invalidType = "must be docker or os"
	const invalidImage = "must name a Docker image"
	const osConflict = "cannot have image"
	const object = "an object"
	type settings = map[string]any
	var current *public.Runtime
	set := runtimeSetting(&current)
	build := settings{runtimeImageKey: sourceBuildImage}
	require.NoError(t, set(settings{runtimeBuildKey: build}, runtimeKey))
	require.Equal(t, cacheOutput, current.Build.Output.Type)
	build[output] = settings{runtimeTypeKey: localOutput, destination: folder}
	require.NoError(t, set(settings{runtimeBuildKey: build}, runtimeKey))
	require.Equal(t, public.BuildOutput{Type: localOutput, Destination: folder}, current.Build.Output)
	saved := current
	for _, tc := range []struct {
		value  settings
		reason string
	}{
		{settings{}, required},
		{settings{runtimeTypeKey: public.RuntimeOS, runtimeImageKey: sourceBaseImage}, osConflict},
		{settings{runtimeTypeKey: folder}, invalidType},
		{settings{runtimeImageKey: sourceBaseImage, runtimeBuildKey: build}, required},
		{settings{runtimeImageKey: "bad space"}, invalidImage},
		{settings{runtimeBuildKey: settings{runtimeImageKey: sourceBuildImage, output: settings{runtimeTypeKey: localOutput}}}, invalidOutput},
		{settings{runtimeBuildKey: settings{runtimeImageKey: sourceBuildImage, output: settings{runtimeTypeKey: cacheOutput, destination: folder}}}, invalidOutput},
		{settings{runtimeBuildKey: settings{output: folder}}, object},
	} {
		require.ErrorContains(t, set(tc.value, runtimeKey), tc.reason)
		require.Same(t, saved, current)
	}
	var base, override *public.Runtimes
	require.NoError(t, runtimeOverrides(&base)(settings{runtimeScriptsKey: settings{upper: settings{runtimeImageKey: sourceBaseImage}}}, runtimesKey))
	require.NoError(t, runtimeOverrides(&override)(settings{runtimeScriptsKey: settings{sourceScript: settings{runtimeTypeKey: public.RuntimeOS}}, runtimeStagesKey: settings{sourceStage: settings{runtimeImageKey: sourceBuildImage}}}, runtimesKey))
	merged := mergeRuntimes(base, override)
	require.Equal(t, public.RuntimeOS, merged.Scripts[sourceScript].Type)
	require.Equal(t, sourceBuildImage, merged.Stages[sourceStage].Image)
	require.Equal(t, sourceBaseImage, base.Scripts[sourceScript].Image)
	require.Same(t, base, mergeRuntimes(base, nil))
	require.Same(t, override, mergeRuntimes(nil, override))
	require.ErrorContains(t, namedRuntimes(&base.Scripts)(folder, runtimeScriptsKey), object)
	require.ErrorContains(t, namedRuntimes(&base.Scripts)(settings{upper: settings{}}, runtimeScriptsKey), upper)
}
