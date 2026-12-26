// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
)

// hookTrace is a hook script that appends its stage, the directory it ran in
// and the tags on that directory's HEAD to one file.
func hookTrace(log string) models.Script {
	return models.Script{`echo "$DISPAT_STAGE $(basename "$PWD") $(git tag --points-at HEAD | tr '\n' ' ')" >> ` + shellQuote(log)}
}

// TestFleetCommitHooksBracketTheRecordTheyName (B3, F11): postCommit is the
// hook that runs once a repository's release is recorded, so in a fleet it
// sees the source's release tag on HEAD, as it does in a single repository;
// and the commit hooks run around a commit dispat attempts, never for a
// control checkpoint that no source release moved.
func TestFleetCommitHooksBracketTheRecordTheyName(t *testing.T) {
	t.Run("postCommit sees the source tag", func(t *testing.T) {
		fleet := newDetachedFleet(t, "sdk")
		trace := fleet.published + ".hooks"
		cfg := fleet.config("sdk")
		cfg.Scripts["trace"] = hookTrace(trace)
		cfg.Run = &models.RunConfig{PostCommit: []string{"trace"}}
		cfg.Commit = &models.CommitConfig{Enabled: models.Bool(true)}
		fleet.write(cfg)

		res := fleet.control.Release()
		require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
		lines := readAbs(t, trace)
		assert.Contains(t, lines, "postCommit sdk ", "postCommit ran in the source")
		for _, line := range strings.Split(strings.TrimSpace(lines), "\n") {
			if strings.HasPrefix(line, "postCommit sdk ") {
				assert.Contains(t, line, "sdk@", "and the source tag was already there")
			}
		}
	})

	t.Run("no commit hooks for a checkpoint nobody needs", func(t *testing.T) {
		fleet := newDetachedFleet(t, "sdk")
		trace := fleet.published + ".hooks"
		cfg := fleet.config("sdk")
		cfg.Changelog = &models.ChangelogConfig{Enabled: models.Bool(false)}
		cfg.Scripts["trace"] = hookTrace(trace)
		cfg.Run = &models.RunConfig{
			BeforeCommit: []string{"trace"}, AfterCommit: []string{"trace"}, PostCommit: []string{"trace"}}
		cfg.Commit = &models.CommitConfig{Enabled: models.Bool(true)}
		cfg.RepositoryOverrides = map[string]models.RepositoryOverrideConfig{
			"sdk-source": {Commit: &models.CommitConfig{Enabled: models.Bool(false)}},
		}
		fleet.write(cfg)
		controlBefore := fleet.control.Git("rev-parse", "HEAD")

		res := fleet.control.Release()
		require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
		assert.Contains(t, strings.Join(polyrepoTags(fleet.control, "sources/sdk"), " "), "sdk@")
		assert.Equal(t, controlBefore, fleet.control.Git("rev-parse", "HEAD"), "no checkpoint was needed")
		assert.NoFileExists(t, trace, "no commit was attempted anywhere, so no commit hook ran")
	})
}
