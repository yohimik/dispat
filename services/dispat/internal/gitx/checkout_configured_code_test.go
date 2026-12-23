// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// checkoutCodeTestGit runs git in dir and fails the test when it fails.
func checkoutCodeTestGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	require.NoError(t, err, "%s", out)
	return strings.TrimSpace(string(out))
}

// TestCheckoutSettingsDeclineEveryWayToRunConfiguredCode: each setting under
// which a new worktree could run a configured program declines, and the
// settings that cannot do not.
func TestCheckoutSettingsDeclineEveryWayToRunConfiguredCode(t *testing.T) {
	home, err := os.UserHomeDir()
	require.NoError(t, err)
	absolute := filepath.Join(home, "hooks")
	for listed, isDeclined := range map[string]bool{
		"": false,
		"filter.lfs.process\ngit-lfs filter-process\x00":    true,
		"filter.crypt.smudge\ncat\x00":                      true,
		"hook.audit.command\n/bin/audit\x00":                true,
		"hook.audit.event\npost-checkout\x00":               true,
		"core.fsmonitor\ntrue\x00":                          true,
		"core.fsmonitor\n/usr/bin/watch\x00":                true,
		"core.fsmonitor\nfalse\x00":                         false,
		"core.fsmonitor\nOff\x00":                           false,
		"core.fsmonitor\n\x00":                              false,
		"core.fsmonitor\nfalse\x00core.fsmonitor\ntrue\x00": true,
		"core.fsmonitor\ntrue\x00core.fsmonitor\nfalse\x00": false,
		"core.hookspath\n.githooks\x00":                     true,
		"core.hookspath\n" + absolute + "\x00":              false,
		"core.hookspath\n~/hooks\x00":                       false,
		"includeif.gitdir:/work/.path\n/etc/extra\x00":      true,
		"includeif.gitdir/i:/work/.path\n/etc/extra\x00":    true,
		"includeif.onbranch:main.path\n/etc/extra\x00":      true,
		"includeif.hasconfig:remote.*.url:x.path\n/e\x00":   false,
	} {
		reason, _ := judgeCheckoutSettings(listed, "/default/hooks")
		require.Equal(t, isDeclined, reason != "", "%q: %q", listed, reason)
	}
	reason, _ := judgeCheckoutSettings("filter.lfs.process\ngit-lfs filter-process\x00", "/default/hooks")
	require.Equal(t, "filter.lfs.process is configured, a filter driver git could run while it checks files out "+
		"(git lfs install states it)", reason, "the lfs filter's reason says what states it")
	reason, _ = judgeCheckoutSettings("filter.crypt.smudge\ncat\x00", "/default/hooks")
	require.Equal(t, "filter.crypt.smudge is configured, a filter driver git could run while it checks files out",
		reason, "another filter's reason names no lfs")
	_, hooks := judgeCheckoutSettings("core.hookspath\n~/hooks\x00", "/default/hooks")
	require.Equal(t, absolute, hooks, "a hooks path under the home folder is the folder listed")
	_, hooks = judgeCheckoutSettings("", "/default/hooks")
	require.Equal(t, "/default/hooks", hooks)
}

// TestTheHooksFolderDeclinesForAnyFileGitCouldRun: any executable file that is
// not a sample declines, whatever its name; samples, plain files and folders
// do not.
func TestTheHooksFolderDeclinesForAnyFileGitCouldRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no executable bit; every file declines there")
	}
	dir := t.TempDir()
	reason, err := judgeHooksFolder(filepath.Join(dir, "absent"))
	require.NoError(t, err)
	require.Empty(t, reason, "a missing hooks folder holds nothing to run")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "post-checkout.sample"), []byte("#!/bin/sh\n"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "post-checkout"), []byte("#!/bin/sh\n"), 0o644))
	require.NoError(t, os.Mkdir(filepath.Join(dir, "post-index-change"), 0o755))
	reason, err = judgeHooksFolder(dir)
	require.NoError(t, err)
	require.Empty(t, reason)
	for _, name := range []string{"post-index-change.d", "some-future-hook", "post-checkout.exe"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), 0o755))
		reason, err = judgeHooksFolder(dir)
		require.NoError(t, err)
		require.Contains(t, reason, name)
		require.NoError(t, os.Remove(filepath.Join(dir, name)))
	}
}

// TestACheckoutJudgementIsRememberedUntilTheConfigurationChanges: a second
// judgement starts no git process, and a change of the store's configuration
// file is seen by the next one.
func TestACheckoutJudgementIsRememberedUntilTheConfigurationChanges(t *testing.T) {
	root, git := initRepo(t)
	var logged strings.Builder
	git.Log = zerolog.New(zerolog.SyncWriter(&logged)).Level(zerolog.TraceLevel)
	var judge CheckoutCodeJudge
	reason, err := judge.Judge(t.Context(), git)
	require.NoError(t, err)
	require.Empty(t, reason)
	require.NotZero(t, strings.Count(logged.String(), `"args"`), "the first judgement reads the configuration")

	logged.Reset()
	reason, err = judge.Judge(t.Context(), git)
	require.NoError(t, err)
	require.Empty(t, reason)
	require.Zero(t, strings.Count(logged.String(), `"args"`), "a remembered judgement starts no git process")

	checkoutCodeTestGit(t, root, "config", "filter.crypt.smudge", "cat")
	reason, err = judge.Judge(t.Context(), git)
	require.NoError(t, err)
	require.Contains(t, reason, "filter.crypt.smudge")

	checkoutCodeTestGit(t, root, "config", "--unset", "filter.crypt.smudge")
	checkoutCodeTestGit(t, root, "config", "core.fsmonitor", "false")
	reason, err = judge.Judge(t.Context(), git)
	require.NoError(t, err)
	require.Empty(t, reason, "core.fsmonitor=false configures no monitor")
}
