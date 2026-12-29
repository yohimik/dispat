// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	docsAnnounceSourcePath         = "../../packages/docs/dispat.yaml"
	docsAnnounceScriptName         = "announce"
	docsAnnounceFixtureConfigPath  = "announce/rc/crier.yaml"
	docsAnnounceFixturePublishPath = "announce/publish.yaml"
	docsAnnounceFixtureConfig      = "{}\n"
	docsAnnouncePublishCommand     = ": > published"
	docsAnnounceFakeCrier          = `#!/bin/sh
set -eu
test -f published
printf '%s\n' "$ANNOUNCE_NEW_VERSION" "$@" >> "$ANNOUNCE_TEST_RECORD"
`
	docsAnnounceCrierInvocation = `0.1.0-rc.0
publish
--config
announce/rc/crier.yaml
--render-seed
1583947811
--publish-instagram-enabled=false
`
)

func TestReleaseDocsAnnouncesThePublishedDispatVersion(t *testing.T) {
	repo := harness.New(t)
	cfg := libsConfig(echoBuild, 1)
	cfg.Scripts["publish"] = models.Script{docsAnnouncePublishCommand}
	cfg.Scripts[docsAnnounceScriptName] = models.Script{readDocsAnnounceScript(t)}
	cfg.Packages = map[string]models.PackageConfig{
		"docs": {Flow: &models.SpaceFlowConfig{Announce: []string{docsAnnounceScriptName}}},
	}
	cfg.Dependencies = []models.DependencyConfig{{Consumer: "docs", Provider: "dispat", Keep: true}}
	repo.WriteConfigModel(cfg)
	repo.SeedPackage("packages", "dispat")
	repo.SeedPackage("packages", "docs")
	repo.WriteFile(filepath.Join("packages", "docs", docsAnnounceFixtureConfigPath), docsAnnounceFixtureConfig)
	repo.WriteFile(filepath.Join("packages", "docs", docsAnnounceFixturePublishPath), docsAnnounceFixtureConfig)
	repo.Commit("chore: seed the local announcement fixture")
	repo.Git("tag", "docs@0.3.0")
	repo.CommitEmpty("feat(dispat,docs)%rc: prepare an announcement candidate")

	toolsPath := makeDocsAnnounceTools(t)
	recordPath := filepath.Join(t.TempDir(), "crier-arguments")
	result := repo.CommandEnv([]string{
		"ANNOUNCE=1",
		"ANNOUNCE_TEST_RECORD=" + recordPath,
		"PATH=" + toolsPath,
	}, "release")
	require.Zero(t, result.Code, "stdout:\n%s\nstderr:\n%s", result.Stdout, result.Stderr)
	require.True(t, repo.IsTagged("dispat@0.1.0-rc.0"), "tags: %v", repo.TagList())
	require.True(t, repo.IsTagged("docs@0.4.0-rc.0"), "tags: %v", repo.TagList())
	record, err := os.ReadFile(recordPath)
	require.NoError(t, err, "local crier was not called; stdout:\n%s\nstderr:\n%s", result.Stdout, result.Stderr)
	require.Equal(t, docsAnnounceCrierInvocation, string(record))
}

func readDocsAnnounceScript(t *testing.T) string {
	t.Helper()
	source, err := os.ReadFile(docsAnnounceSourcePath)
	require.NoError(t, err)
	var config struct {
		Scripts struct {
			Announce string `yaml:"announce"`
		} `yaml:"scripts"`
	}
	require.NoError(t, yaml.Unmarshal(source, &config))
	require.NotEmpty(t, config.Scripts.Announce)
	return config.Scripts.Announce
}

func makeDocsAnnounceTools(t *testing.T) string {
	t.Helper()
	toolsPath := t.TempDir()
	// The production script resolves crier on PATH. The recorder is the
	// only crier visible here, even on machines that have the real tool.
	for _, name := range []string{"git", "cksum", "cut", "mktemp", "rm", "awk"} {
		binary, err := exec.LookPath(name)
		require.NoError(t, err)
		require.NoError(t, os.Symlink(binary, filepath.Join(toolsPath, name)))
	}
	require.NoError(t, os.WriteFile(filepath.Join(toolsPath, "crier"), []byte(docsAnnounceFakeCrier), 0o755))
	return toolsPath
}
