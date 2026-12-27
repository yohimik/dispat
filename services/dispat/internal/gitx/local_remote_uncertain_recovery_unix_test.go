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

func TestLocalRemoteCannotSettleRefTransactionsWithoutReadback(t *testing.T) {
	const left, right = "dispat-left", "dispat-right"
	for _, operation := range []string{"advance", "delete"} {
		t.Run(operation, func(t *testing.T) {
			f := newWriteFixture(t)
			ctx := t.Context()
			before := map[string]string{"refs/heads/" + left: f.first, "refs/heads/" + right: f.second}
			f.seed(t, before)
			git, log := newLoggedGitx(f.root)
			t.Cleanup(git.CloseLocalRemotes)
			local := localRemoteOf(t, git, f.bare)
			config := filepath.Join(f.bare, "config")
			contents, err := os.ReadFile(config)
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, os.WriteFile(config, contents, 0o644)) })
			lock := filepath.Join(f.bare, "refs", "heads", right+".lock")
			require.NoError(t, os.WriteFile(lock, nil, 0o600))
			paused := false
			local.session.onStep = func(step string, _ *os.Process) {
				if step == refTransactionPrepareStep && !paused {
					paused = true
					// The separate readback process cannot open the changed
					// repository. The already-running transaction hits the lock.
					require.NoError(t, os.WriteFile(config, []byte("[incomplete-section"), 0o644))
				}
			}
			updates := []BranchAdvance{
				{Branch: left, OID: f.third, ExpectedOld: f.first},
				{Branch: right, OID: f.third, ExpectedOld: f.second},
			}
			leases := []BranchLease{{Branch: left, ExpectedOld: f.first}, {Branch: right, ExpectedOld: f.second}}
			if operation == "advance" {
				err = git.PushAtomicAdvances(ctx, f.bare, updates)
				require.ErrorIs(t, err, ErrPushUnknown)
				require.NotErrorIs(t, err, ErrLeaseRejected)
			} else {
				outcomes, err := git.DeleteRemoteBranchesLease(ctx, f.bare, leases)
				require.NoError(t, err)
				require.Equal(t, []BranchOutcome{{Branch: left, Result: BranchUnknown}, {Branch: right, Result: BranchUnknown}}, outcomes)
			}
			require.True(t, paused)
			require.FileExists(t, lock)
			require.NoFileExists(t, filepath.Join(f.bare, "refs", "heads", left+".lock"))
			require.NoError(t, os.WriteFile(config, contents, 0o644))
			require.Equal(t, before, f.refs(t))
			require.NoError(t, os.Remove(lock))

			if operation == "advance" {
				require.NoError(t, git.PushAtomicAdvances(ctx, f.bare, updates))
				require.Equal(t, map[string]string{"refs/heads/" + left: f.third, "refs/heads/" + right: f.third}, f.refs(t))
			} else {
				cancelled, cancel := context.WithCancel(ctx)
				cancel()
				outcomes, err := local.deleteLeased(cancelled, leases, []string{"refs/heads/" + left, "refs/heads/" + right})
				require.NoError(t, err)
				require.Equal(t, []BranchOutcome{{Branch: left, Result: BranchUnknown}, {Branch: right, Result: BranchUnknown}}, outcomes)
				require.Equal(t, before, f.refs(t))
				outcomes, err = git.DeleteRemoteBranchesLease(ctx, f.bare, leases)
				require.NoError(t, err)
				require.Equal(t, []BranchOutcome{{Branch: left, Result: BranchDeleted}, {Branch: right, Result: BranchDeleted}}, outcomes)
				require.Empty(t, f.refs(t))
			}
			log.requireNoTransport(t)
		})
	}
}
