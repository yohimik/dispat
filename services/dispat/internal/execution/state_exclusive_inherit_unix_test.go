//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	nodeStateChildHelperRootEnv = "DISPAT_NODE_STATE_CHILD_ROOT"
	// nodeStateChildCommandSeconds outlives every step of the test, so the
	// task command is still running when the next node opens the folder.
	nodeStateChildCommandSeconds = "60"
	nodeStateChildHelperWait     = time.Minute
)

// TestNodeStateLockIsNotKeptByACommandTheNodeStarted: a node that dies while
// a task command it started is still running leaves its folder to the next
// node at once. The command knows nothing about the lock; it would keep it
// only by inheriting the descriptor, which the TinyGo build does unless the
// lock file is opened close-on-exec.
func TestNodeStateLockIsNotKeptByACommandTheNodeStarted(t *testing.T) {
	root := t.TempDir()
	node := exec.Command(os.Args[0], "-test.run=^TestNodeStateLockChildHelper$")
	node.Env = append(os.Environ(), nodeStateChildHelperRootEnv+"="+root)
	stdout, err := node.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, node.Start())
	t.Cleanup(func() { _ = node.Process.Kill(); _ = node.Wait() })
	scanner := bufio.NewScanner(stdout)
	require.True(t, scanner.Scan(), "the node reports the command it started")
	child, err := strconv.Atoi(scanner.Text())
	require.NoError(t, err, scanner.Text())
	t.Cleanup(func() { _ = syscall.Kill(child, syscall.SIGKILL) })

	require.NoError(t, node.Process.Kill())
	_ = node.Wait()
	require.NoError(t, syscall.Kill(child, syscall.Signal(0)), "the task command outlives its node")

	_, release, err := OpenNodeState(root, "build-a", nodeStateTestEndpoint)

	require.NoError(t, err, "a command the dead node started must not keep its folder")
	require.NoError(t, release())
}

// TestNodeStateLockChildHelper is the node of the test above: it owns the
// folder, starts a long-lived command, names it and waits to be killed.
func TestNodeStateLockChildHelper(t *testing.T) {
	root := os.Getenv(nodeStateChildHelperRootEnv)
	if root == "" {
		return
	}
	_, _, err := OpenNodeState(root, "build-a", nodeStateTestEndpoint)
	require.NoError(t, err)
	command := exec.Command("sleep", nodeStateChildCommandSeconds)
	require.NoError(t, command.Start())
	fmt.Println(command.Process.Pid)
	time.Sleep(nodeStateChildHelperWait)
}

// TestNodeStateWithoutAnAdvisoryLockFallsBackToTheSettledPidFile: a state
// folder whose filesystem answers flock with one of the errors of a missing
// lock is owned by its settled pid file, as before the lock existed; another
// failure still refuses the node.
func TestNodeStateWithoutAnAdvisoryLockFallsBackToTheSettledPidFile(t *testing.T) {
	for _, unsupported := range []syscall.Errno{syscall.ENOLCK, syscall.EOPNOTSUPP, syscall.ENOTSUP, syscall.EINVAL} {
		t.Run(unsupported.Error(), func(t *testing.T) {
			claimer := newNodeStateClaimer()
			settles := 0
			claimer.settle = func(time.Duration) { settles++ }
			claimer.holdExclusive = refusingNodeStateExclusive(t, unsupported)
			root := t.TempDir()

			state, release, err := claimer.open(root, "build-a", nodeStateTestEndpoint)

			require.NoError(t, err, "a filesystem without flock does not refuse the node")
			require.ErrorIs(t, state.LockFallback, errNodeStateLockUnavailable)
			require.ErrorIs(t, state.LockFallback, unsupported)
			assert.Equal(t, 1, settles, "the pid-file claim settles")
			held, err := os.ReadFile(filepath.Join(root, "build-a", stateLockFile))
			require.NoError(t, err)
			assert.Equal(t, strconv.Itoa(os.Getpid()), string(held))
			other, err := holdNodeStateExclusive(filepath.Join(root, "build-a", stateLockFile))
			require.NoError(t, err, "no lock file is held after the fallback")
			require.NoError(t, releaseNodeStateExclusive(other))
			require.NoError(t, release())
		})
	}
	t.Run("other failure", func(t *testing.T) {
		claimer := newNodeStateClaimer()
		claimer.holdExclusive = refusingNodeStateExclusive(t, syscall.EIO)

		_, _, err := claimer.open(t.TempDir(), "build-a", nodeStateTestEndpoint)

		require.ErrorIs(t, err, syscall.EIO)
		assert.NotErrorIs(t, err, errNodeStateLockUnavailable)
	})
}

// refusingNodeStateExclusive opens the lock file as the node does and answers
// the given flock failure, standing in for a filesystem that gives it.
func refusingNodeStateExclusive(t *testing.T, refusal error) func(string) (*os.File, error) {
	t.Helper()
	return func(path string) (*os.File, error) {
		file, err := os.OpenFile(path+stateExclusiveLockSuffix, os.O_CREATE|os.O_RDWR, stateLockFileMode)
		require.NoError(t, err)
		return settleNodeStateExclusive(path, file, refusal)
	}
}
