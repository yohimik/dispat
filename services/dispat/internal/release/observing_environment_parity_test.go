// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"

	"github.com/yohimik/dispat/pkg/ccme"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

func TestRunObservingStageAndHooksReceivePublishEnvironment(t *testing.T) {
	p := mkPlan(planSpec{
		Names:   []string{"provider", "consumer"},
		Deps:    map[string][]string{"consumer": {"provider"}},
		OwnBump: map[string]ccme.Bump{"consumer": ccme.BumpPatch},
	})

	root := t.TempDir()
	for _, name := range p.Order {
		rel := p.Releases[name]
		rel.Pkg.Dir = filepath.Join(root, name)
		require.NoError(t, os.Mkdir(rel.Pkg.Dir, 0o755))
		rel.Channel, rel.BaselineChannel = "stable", "stable"
		space := *rel.Pkg.Space
		space.BuildScript = []string{":"}
		space.PublishScript = []string{":"}
		rel.Pkg.Space = &space
	}

	consumer := p.Releases["consumer"]
	space := consumer.Pkg.Space
	space.BuildScript = []string{`printf '%s\n' FX16_RESULT=build >> "$DISPAT_OUTPUT"`}
	space.PublishScript = []string{`env -0 > publish.env && printf '%s\n' FX16_RESULT=publish >> "$DISPAT_OUTPUT"`}
	space.UserStages = []model.UserStage{{
		Name:       "report",
		BeforeHook: []string{`env -0 > before.env && printf '%s\n' FX16_RESULT=before >> "$DISPAT_OUTPUT"`},
		Commands:   []string{`env -0 > report.env && printf '%s\n' FX16_RESULT=report >> "$DISPAT_OUTPUT"`},
		PostHook:   []string{`env -0 > post.env`},
	}}
	space.StageGraph = graphOf(t, spec("version"), spec("build"), spec("publish", after("build")),
		spec("report", after("publish")))

	exec := NewExecutor(clock.System{}, Executor{
		Runner:             &script.ShellRunner{},
		Tagger:             &fakeTagger{},
		BuildConcurrency:   1,
		PublishConcurrency: 1,
		Log:                zerolog.Nop(),
	})
	results := exec.Run(t.Context(), p)
	require.Equal(t, StatusPublished, results["provider"].Status, "%v", results["provider"].Err)
	require.Equal(t, StatusPublished, results["consumer"].Status, "%v", results["consumer"].Err)

	readEnv := func(t *testing.T, name string) map[string]string {
		t.Helper()
		dump, err := os.ReadFile(filepath.Join(consumer.Pkg.Dir, name))
		require.NoError(t, err)
		env := make(map[string]string)
		for _, variable := range strings.Split(string(dump), "\x00") {
			key, value, found := strings.Cut(variable, "=")
			if found && strings.HasPrefix(key, "DISPAT_") {
				env[key] = value
			}
		}
		return env
	}
	publish := readEnv(t, "publish.env")
	for key, value := range map[string]string{
		"DISPAT_STAGE":                        "publish",
		"DISPAT_PACKAGE":                      "consumer",
		"DISPAT_CHANNEL":                      "stable",
		"DISPAT_OLD_VERSION":                  "1.0.0",
		"DISPAT_NEW_VERSION":                  "1.0.1",
		"DISPAT_WORKSPACE_PACKAGES":           "PROVIDER CONSUMER",
		"DISPAT_WORKSPACE_PROVIDER_NAME":      "provider",
		"DISPAT_WORKSPACE_PROVIDER_VERSION":   "1.0.1",
		"DISPAT_WORKSPACE_PROVIDER_CHANNEL":   "stable",
		"DISPAT_WORKSPACE_PROVIDER_RELEASING": "true",
		"DISPAT_WORKSPACE_CONSUMER_NAME":      "consumer",
		"DISPAT_WORKSPACE_CONSUMER_VERSION":   "1.0.1",
		"DISPAT_WORKSPACE_CONSUMER_CHANNEL":   "stable",
		"DISPAT_WORKSPACE_CONSUMER_RELEASING": "true",
		"DISPAT_UPDATED_PACKAGES":             "PROVIDER",
		"DISPAT_UPDATED_PROVIDER_NAME":        "provider",
		"DISPAT_UPDATED_PROVIDER_SPACE":       "libs",
		"DISPAT_UPDATED_PROVIDER_OLD_VERSION": "1.0.0",
		"DISPAT_UPDATED_PROVIDER_NEW_VERSION": "1.0.1",
		"DISPAT_UPDATED_PROVIDER_CHANNEL":     "stable",
		"DISPAT_UPDATED_PROVIDER_TAG":         "provider@1.0.1",
		"DISPAT_DEPENDENCIES":                 "provider: 1.0.0 -> 1.0.1",
		"DISPAT_BREAKING_CHANGES":             "",
		"DISPAT_FEATURES":                     "",
		"DISPAT_FIXES":                        "own change",
		"DISPAT_OUTPUTS":                      "FX16_RESULT",
		"DISPAT_OUTPUT_FX16_RESULT":           "build",
		"DISPAT_OUTPUT_SOURCE_FX16_RESULT":    "consumer:build",
	} {
		require.Contains(t, publish, key)
		require.Equal(t, value, publish[key], key)
	}

	outputFiles := map[string]bool{}
	for _, capture := range []struct {
		file, stage, value, source string
	}{
		{"publish.env", "publish", "build", "consumer:build"},
		{"before.env", "beforeReport", "publish", "consumer:publish"},
		{"report.env", "report", "before", "consumer:beforeReport"},
		{"post.env", "postReport", "report", "consumer:report"},
	} {
		t.Run(capture.stage, func(t *testing.T) {
			env := readEnv(t, capture.file)
			require.NotEmpty(t, env[OutputEnvVar], "each sequence gets its own output file")
			for _, key := range []string{"DISPAT_ARTIFACT", "DISPAT_ARTIFACTS", "DISPAT_ARTIFACT_FX16_RESULT", "DISPAT_ARTIFACT_SOURCE_FX16_RESULT"} {
				require.Contains(t, env, key)
			}
			require.Equal(t, env[OutputEnvVar], env["DISPAT_ARTIFACT"], "both names identify this sequence's capture file")
			require.Equal(t, env["DISPAT_OUTPUTS"], env["DISPAT_ARTIFACTS"])
			require.Equal(t, capture.value, env["DISPAT_ARTIFACT_FX16_RESULT"])
			require.Equal(t, capture.source, env["DISPAT_ARTIFACT_SOURCE_FX16_RESULT"])
			require.False(t, outputFiles[env[OutputEnvVar]], "output files must be distinct")
			outputFiles[env[OutputEnvVar]] = true
			require.Len(t, env, len(publish), "same set of DISPAT_* names")
			for key, value := range publish {
				switch key {
				case OutputEnvVar, "DISPAT_ARTIFACT":
					// The output file is per sequence and was checked above.
					continue
				case "DISPAT_STAGE":
					value = capture.stage
				case "DISPAT_OUTPUT_FX16_RESULT", "DISPAT_ARTIFACT_FX16_RESULT":
					value = capture.value
				case "DISPAT_OUTPUT_SOURCE_FX16_RESULT", "DISPAT_ARTIFACT_SOURCE_FX16_RESULT":
					value = capture.source
				}
				require.Contains(t, env, key)
				require.Equal(t, value, env[key], key)
			}
		})
	}
}
