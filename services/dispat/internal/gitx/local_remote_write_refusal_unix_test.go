// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build unix

package gitx

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLocalRemoteAtomicWritePreservesEveryRefOnLockedLease(t *testing.T) {
	f := newWriteFixture(t)
	const left, right = "dispat-left", "dispat-right"
	before := map[string]string{"refs/heads/" + left: f.first, "refs/heads/" + right: f.second}
	f.seed(t, before)
	git, log := newLoggedGitx(f.root)
	t.Cleanup(git.CloseLocalRemotes)
	localRemoteOf(t, git, f.bare)
	updates := []BranchAdvance{
		{Branch: left, OID: f.third, ExpectedOld: f.first},
		{Branch: right, OID: f.third, ExpectedOld: f.second},
	}

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	err := git.PushAtomicAdvances(cancelled, f.bare, updates)
	require.ErrorIs(t, err, ErrPushUnknown)
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, before, f.refs(t))

	lock := filepath.Join(f.bare, "refs", "heads", right+".lock")
	require.NoError(t, os.WriteFile(lock, nil, 0o600))
	err = git.PushAtomicAdvances(t.Context(), f.bare, updates)
	require.ErrorIs(t, err, ErrRemoteRefused)
	require.NotErrorIs(t, err, ErrLeaseRejected)
	require.Equal(t, before, f.refs(t))
	require.FileExists(t, lock, "a refused transaction must leave another writer's lock in place")
	require.NoFileExists(t, filepath.Join(f.bare, "refs", "heads", left+".lock"))
	require.NoError(t, os.Remove(lock))

	require.NoError(t, git.PushAtomicAdvances(t.Context(), f.bare, updates))
	require.Equal(t, map[string]string{"refs/heads/" + left: f.third, "refs/heads/" + right: f.third}, f.refs(t))
	log.requireNoTransport(t)
}

func TestLocalRemoteDeleteKeepsTheRefMovedDuringPreparation(t *testing.T) {
	f := newWriteFixture(t)
	const left, right = "dispat-left", "dispat-right"
	f.seed(t, map[string]string{"refs/heads/" + left: f.first, "refs/heads/" + right: f.second})
	git, log := newLoggedGitx(f.root)
	t.Cleanup(git.CloseLocalRemotes)
	local := localRemoteOf(t, git, f.bare)
	moved := false
	local.session.onStep = func(step string, _ *os.Process) {
		if step == refTransactionPrepareStep && !moved {
			runGit(t, f.bare, "update-ref", "refs/heads/"+left, f.second, f.first)
			moved = true
		}
	}
	outcomes, err := git.DeleteRemoteBranchesLease(t.Context(), f.bare, []BranchLease{
		{Branch: left, ExpectedOld: f.first}, {Branch: right, ExpectedOld: f.second},
	})
	require.NoError(t, err)
	require.True(t, moved)
	require.Equal(t, []BranchOutcome{
		{Branch: left, Result: BranchStale}, {Branch: right, Result: BranchDeleted},
	}, outcomes)
	require.Equal(t, map[string]string{"refs/heads/" + left: f.second}, f.refs(t))
	log.requireNoTransport(t)
}

func TestLocalRemoteAtomicWriteHonorsHomeRelativeReceiveHook(t *testing.T) {
	f := newWriteFixture(t)
	const branch = "dispat-release"
	f.seed(t, map[string]string{"refs/heads/" + branch: f.first})
	hookHome := t.TempDir()
	t.Setenv("HOME", hookHome)
	hooks := filepath.Join(hookHome, "receive-hooks")
	require.NoError(t, os.Mkdir(hooks, 0o700))
	hook := filepath.Join(hooks, "pre-receive")
	require.NoError(t, os.WriteFile(hook, []byte("#!/bin/sh\necho 'home hook declined update' >&2\nexit 1\n"), 0o700))
	runGit(t, f.bare, "config", "core.hooksPath", "~/receive-hooks")
	git, log := newLoggedGitx(f.root)
	t.Cleanup(git.CloseLocalRemotes)
	updates := []BranchAdvance{{Branch: branch, OID: f.third, ExpectedOld: f.first}}

	err := git.PushAtomicAdvances(t.Context(), f.bare, updates)
	require.ErrorIs(t, err, ErrRemoteRefused)
	require.Equal(t, map[string]string{"refs/heads/" + branch: f.first}, f.refs(t))
	require.Contains(t, log.String(), localRemoteFallbackMessage)
	require.Equal(t, 1, log.countVerb("push"))

	require.NoError(t, os.Remove(hook))
	log.Reset()
	require.NoError(t, git.PushAtomicAdvances(t.Context(), f.bare, updates))
	require.Equal(t, map[string]string{"refs/heads/" + branch: f.third}, f.refs(t))
	log.requireNoTransport(t)
}
