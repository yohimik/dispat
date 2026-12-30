// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const sharedFleetReceiptTag = "v0.1.0"

func fleetSharedTagFixture(t *testing.T, tagFormat string) (*choreographyFleet, string) {
	t.Helper()
	fleet, published := countingFleet(t, countingFleetOptions{})
	sdk := fleet.peer("sdk")
	sdk.SeedPackage("packages", "sdk-extra")
	fleet.writeConfig("sdk", func(cfg *models.File) {
		cfg.TagFormat = tagFormat
		cfg.Commit = &models.CommitConfig{Enabled: models.Bool(true), Push: true, Branch: harness.DefaultBranch}
		cfg.Scripts["publish"] = models.Script{publishCountScript(published)}
	})
	sdk.Commit("feat(sdk-extra): add independent package")
	fleet.push("sdk")
	fleet.follow("api", "sdk")
	return fleet, published
}

func observeFleetReceiptRefusals(t *testing.T, remote string) string {
	t.Helper()
	attempts := filepath.Join(t.TempDir(), "receipt-attempts")
	hook := fmt.Sprintf(`#!/bin/sh
while read -r old new ref; do
    case "$ref" in
        refs/dispat/receipts/*)
            printf '%%s\n' "$ref" >> %q
            exit 1
            ;;
    esac
done
`, attempts)
	require.NoError(t, os.WriteFile(filepath.Join(remote, "hooks", "pre-receive"), []byte(hook), 0o755))
	return attempts
}

func TestFleetSameRepositoryReceiptTagCollisionStopsBeforePublishing(t *testing.T) {
	fleet, published := fleetSharedTagFixture(t, "v{version}")
	sdk := fleet.peer("sdk")
	attempts := observeFleetReceiptRefusals(t, sdk.remote)
	branch := "refs/heads/" + harness.DefaultBranch
	before := sdk.Git("-C", sdk.remote, "rev-parse", branch)

	result := fleet.enter("api").CommandEnv(append(fileProtocolEnv(), harness.LockEnabled...), "--package", "*")
	require.NotZero(t, result.Code, "stdout:\n%s\nstderr:\n%s", result.Stdout, result.Stderr)
	requireDiagnostic(t, result, "E335")
	assert.Zero(t, publishCount(t, published, "sdk-pkg", "0.1.0"))
	assert.Zero(t, publishCount(t, published, "sdk-extra", "0.1.0"))
	assert.Zero(t, publishCount(t, published, "api-pkg", "0.1.0"))
	assert.NoFileExists(t, attempts, "the planned collision is refused before a receipt push")
	assert.Equal(t, before, sdk.Git("-C", sdk.remote, "rev-parse", branch))
	assert.Empty(t, remoteRefsUnder(sdk.Repo, sdk.remote, "refs/dispat/receipts"))
	assert.Empty(t, remoteRefsUnder(sdk.Repo, sdk.remote, "refs/tags/"+sharedFleetReceiptTag))
	output := result.Stdout + result.Stderr
	assert.Contains(t, output, "both plan release tag")
	assert.Contains(t, output, "sdk-pkg")
	assert.Contains(t, output, "sdk-extra")
	assert.Contains(t, output, sharedFleetReceiptTag)
}

func TestFleetDistinctReceiptTagsEachReachTheirRemote(t *testing.T) {
	fleet, published := fleetSharedTagFixture(t, "{name}@{version}")
	sdk := fleet.peer("sdk")
	attempts := observeFleetReceiptRefusals(t, sdk.remote)
	result := fleet.enter("api").CommandEnv(append(fileProtocolEnv(), harness.LockEnabled...), "--package", "*")
	require.NotZero(t, result.Code, "stdout:\n%s\nstderr:\n%s", result.Stdout, result.Stderr)
	requireDiagnostic(t, result, "E335")
	entries, err := os.ReadFile(attempts)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"refs/dispat/receipts/sdk-pkg@0.1.0", "refs/dispat/receipts/sdk-extra@0.1.0"},
		strings.Split(strings.TrimSpace(string(entries)), "\n"))
	require.Equal(t, 1, publishCount(t, published, "sdk-pkg", "0.1.0"))
	require.Equal(t, 1, publishCount(t, published, "sdk-extra", "0.1.0"))
	assert.Zero(t, publishCount(t, published, "api-pkg", "0.1.0"))
	assert.Empty(t, remoteRefsUnder(sdk.Repo, sdk.remote, "refs/dispat/receipts"))
}

func TestFleetSameReceiptTagInSeparateRepositoriesRecordsBoth(t *testing.T) {
	fleet, published := countingFleet(t, countingFleetOptions{})
	for _, name := range []string{"api", "sdk"} {
		fleet.writeConfig(name, func(cfg *models.File) {
			cfg.TagFormat = "v{version}"
			cfg.Commit = &models.CommitConfig{Enabled: models.Bool(true), Push: true, Branch: harness.DefaultBranch}
			cfg.Scripts["publish"] = models.Script{publishCountScript(published)}
			if name == "api" {
				cfg.Dependencies = models.Dependencies{{Consumer: "api-pkg", Provider: "sdk-pkg"}}
			}
		})
		fleet.peer(name).Commit("chore: use the shared tag format")
		fleet.push(name)
	}
	fleet.follow("api", "sdk")
	result := fleet.enter("api").CommandEnv(append(fileProtocolEnv(), harness.LockEnabled...), "--package", "*")
	require.Equal(t, 0, result.Code, "stdout:\n%s\nstderr:\n%s", result.Stdout, result.Stderr)
	for _, name := range []string{"api", "sdk"} {
		peer := fleet.peer(name)
		assert.Equal(t, 1, publishCount(t, published, name+"-pkg", "0.1.0"))
		tag := peer.Git("-C", peer.remote, "rev-parse", "refs/tags/"+sharedFleetReceiptTag+"^{commit}")
		assert.Equal(t, tag, peer.Git("-C", peer.remote, "rev-parse", "refs/heads/"+harness.DefaultBranch))
		assert.Empty(t, remoteRefsUnder(peer.Repo, peer.remote, "refs/dispat/receipts"))
	}
}
