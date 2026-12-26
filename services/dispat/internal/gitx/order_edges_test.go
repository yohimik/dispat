// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func TestClosingRemovalKeepsItsTurnAtAnotherProcessesLock(t *testing.T) {
	const gitDir = ".git"
	const mode = 0o700
	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, gitDir), mode))
	path := filepath.Join(root, gitDir, worktreeAdmissionLockFileName)
	synctest.Test(t, func(t *testing.T) {
		admission := newTestWorktreeAdmission()
		setRemovalWindows(t, orderBound, orderWindow)
		other, _, err := lockWorktreeAdmissionFile(t.Context(), path, false)
		require.NoError(t, err)
		removal := admitRemovalInBackground(admission, root)
		synctest.Wait()
		<-time.After(orderBound - orderWindow + orderOffset)
		synctest.Wait()
		next := enterInBackground(admission, root, admissionFetch)
		synctest.Wait()
		require.Empty(t, next)
		require.NoError(t, unlockWorktreeAdmissionFile(other))
		select {
		case leave := <-removal.entered:
			require.Empty(t, next)
			leave()
		case err := <-removal.refused:
			t.Fatal(err)
		}
		synctest.Wait()
		leave, ok := isEnteredNow(next)
		require.True(t, ok)
		leave()
	})
}

func TestTwoPassableRemovalsCannotBlockEachOtherOrAnAdd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		admission := newTestWorktreeAdmission()
		dir := t.TempDir()
		leave, err := admission.admit(t.Context(), dir, admissionFetch, zerolog.Nop())
		require.NoError(t, err)
		first := admitRemovalInBackground(admission, dir)
		second := admitRemovalInBackground(admission, dir)
		synctest.Wait()
		add := enterInBackground(admission, dir, admissionAdd)
		synctest.Wait()
		leave()
		synctest.Wait()
		done, ok := isEnteredNow(add)
		require.True(t, ok)
		done()
		synctest.Wait()
		for range 2 {
			select {
			case release := <-first.entered:
				release()
			case release := <-second.entered:
				release()
			default:
				t.Fatal("two passable removals made no progress")
			}
			synctest.Wait()
		}
	})
}
