// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	refusalTestFanOutFolders = 256
	refusalTestFolderMode    = 0o600
	refusalTestHeldRef       = "refs/heads/held"
	refusalTestMessageObject = "0123456789abcdef0123456789abcdef01234567"
	// gitLookupMissExitCode is the exit code of `git config --get` that
	// finds no value.
	gitLookupMissExitCode = 1
)

// blockLooseObjects has the store refuse every object it does not hold yet: a
// file where a fan-out folder belongs. The objects held commits reach move
// into a pack first, so no fan-out folder is left in the way.
func blockLooseObjects(t *testing.T, root string, held string) {
	t.Helper()
	runGit(t, root, "update-ref", refusalTestHeldRef, held)
	runGit(t, root, "repack", "-a", "-d", "-q")
	objects := filepath.Join(root, ".git", "objects")
	for index := range refusalTestFanOutFolders {
		path := filepath.Join(objects, fmt.Sprintf("%02x", index))
		if entries, err := os.ReadDir(path); err == nil {
			require.Empty(t, entries, "a fan-out folder the pack did not empty")
			require.NoError(t, os.Remove(path))
		}
		require.NoError(t, os.WriteFile(path, nil, refusalTestFolderMode))
	}
}

// TestObjectStoreRefusalIsOnlyTheStoreRefusingAWrite: a message write that
// the store's own files refuse, written by this process or left to git, is
// an ObjectStoreRefusalError of that store whose text is the write's own. A
// write whose context ended, a message refused before anything is written
// and the loose object writer's own failure, which a copy into another store
// reports too, are not.
func TestObjectStoreRefusalIsOnlyTheStoreRefusingAWrite(t *testing.T) {
	for name, row := range map[string]struct {
		setting     []string
		isBlocked   bool
		isEnded     bool
		isDuplicate bool
		isRefusal   bool
	}{
		"loose objects the store does not take": {isBlocked: true, isRefusal: true},
		"objects left to git the store does not take": {isBlocked: true, isRefusal: true,
			setting: []string{"core.fsync", "loose-object"}},
		"a write whose context ended":        {isBlocked: true, isEnded: true},
		"a message refused before its write": {isBlocked: true, isDuplicate: true},
		"a store that takes the objects":     {},
	} {
		t.Run(name, func(t *testing.T) {
			fixture := newLooseObjectFixture(t, "sha1")
			if row.setting != nil {
				runGit(t, fixture.root, append([]string{"config"}, row.setting...)...)
			}
			if row.isBlocked {
				blockLooseObjects(t, fixture.root, fixture.second)
			}
			message := fixture.message()
			if row.isDuplicate {
				message.Parents = []string{fixture.first, fixture.first}
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if row.isEnded {
				cancel()
			}

			_, err := fixture.git.WriteTransportMessage(ctx, message)

			assert.Equal(t, row.isRefusal, IsObjectStoreRefusal(err), "%v", err)
			if !row.isBlocked {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			var refusal *ObjectStoreRefusalError
			if !errors.As(err, &refusal) {
				return
			}
			assert.Equal(t, fixture.root, refusal.Store)
			assert.True(t, transportOID(refusal.Object), "the refusal names the message's commit: %q", refusal.Object)
			assert.Equal(t, refusal.Err.Error(), err.Error(), "the refusal says what the write said")
		})
	}
}

// TestALooseObjectWriteFailureIsNoRefusalOfItself: the loose object writer
// marks the object it could not write, and only a message write of this
// store makes that a refusal: the same writer also copies objects into other
// stores.
func TestALooseObjectWriteFailureIsNoRefusalOfItself(t *testing.T) {
	fixture := newLooseObjectFixture(t, "sha1")
	blockLooseObjects(t, fixture.root, fixture.second)
	writer := fixture.writer(t)
	request := oneBlobWrite("blocked")

	err := writer.writeObjects(t.Context(), request)

	var failure *looseObjectWriteError
	require.ErrorAs(t, err, &failure)
	assert.False(t, IsObjectStoreRefusal(err))
	assert.True(t, strings.Contains(err.Error(), request.objects[0].oid), "the failure names the object")
}

// newGitExit is the exit of a git that ran and exited by itself with code:
// git's fatal exit code, or the code a lookup that found nothing exits with.
func newGitExit(t *testing.T, code int) *exec.ExitError {
	t.Helper()
	command := exec.Command("git", "-C", filepath.Join(t.TempDir(), "absent"), "status")
	if code != gitDieExitCode {
		empty := filepath.Join(t.TempDir(), "config")
		require.NoError(t, os.WriteFile(empty, nil, refusalTestFolderMode))
		command = exec.Command("git", "config", "--file", empty, "--get", "absent.key")
	}
	var gitExit *exec.ExitError
	require.ErrorAs(t, command.Run(), &gitExit)
	require.True(t, gitExit.Exited())
	require.Equal(t, code, gitExit.ExitCode())
	return gitExit
}

// formatUnpackFailure is a failed `git unpack-objects` as runStream reports
// it: the exit, then what git wrote to its standard error.
func formatUnpackFailure(gitExit *exec.ExitError, stderr string) error {
	return fmt.Errorf("git unpack-objects -q --strict: %w: %s", gitExit, stderr)
}

// TestClassifyMessageWriteMarksOnlyAWriteRefusal: of a failed message write,
// only a loose object write that failed for the store's sake, or a git that
// exited by itself with its fatal code saying that it could not write an
// object for the store's sake, with the context live, is the store's refusal.
// A loose write or a git that ran out of the process's own descriptors or
// memory, a git that could not read its configuration, refused an object by
// its checks, exited with another code or could not start, any other error
// and a write whose context ended or was cancelled are answered as they are.
func TestClassifyMessageWriteMarksOnlyAWriteRefusal(t *testing.T) {
	store := &LocalGitx{Dir: t.TempDir()}
	looseFailure := &looseObjectWriteError{err: errors.New("writing the blob object: not a directory")}
	looseFull := &looseObjectWriteError{err: &os.PathError{Op: "open", Path: "objects/5f", Err: syscall.ENOSPC}}
	died := newGitExit(t, gitDieExitCode)
	unwritten := formatUnpackFailure(died,
		"error: unable to create temporary file: No space left on device\nfatal: failed to write object")
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	for name, row := range map[string]struct {
		ctx       context.Context
		err       error
		isRefusal bool
	}{
		"a loose object write":         {ctx: t.Context(), err: looseFailure, isRefusal: true},
		"a loose write on a full disk": {ctx: t.Context(), err: looseFull, isRefusal: true},
		"a loose write out of descriptors": {ctx: t.Context(),
			err: &looseObjectWriteError{err: &os.PathError{Op: "open", Path: "objects/5f", Err: syscall.EMFILE}}},
		"a loose write out of system descriptors": {ctx: t.Context(),
			err: &looseObjectWriteError{err: &os.PathError{Op: "open", Path: "objects/5f", Err: syscall.ENFILE}}},
		"a loose write out of memory":          {ctx: t.Context(), err: &looseObjectWriteError{err: syscall.ENOMEM}},
		"a git that could not write an object": {ctx: t.Context(), err: unwritten, isRefusal: true},
		"a git without permission to add an object": {ctx: t.Context(), isRefusal: true, err: formatUnpackFailure(died,
			"error: insufficient permission for adding an object to repository database .git/objects\n"+
				"fatal: failed to write object")},
		"a git that could not sync an object": {ctx: t.Context(), isRefusal: true,
			err: formatUnpackFailure(died, "fatal: fsync error on '.git/objects/5f/tmp_obj_a1b2c3': Input/output error")},
		"a git out of descriptors": {ctx: t.Context(),
			err: formatUnpackFailure(died, "fatal: unable to create temporary file: Too many open files")},
		"a git out of memory": {ctx: t.Context(),
			err: formatUnpackFailure(died, "fatal: Out of memory, malloc failed (tried to allocate 1048576 bytes)")},
		"a git that cannot read its configuration": {ctx: t.Context(),
			err: formatUnpackFailure(died, "fatal: unable to access '.git/config': Input/output error")},
		"a git that refused an object by its checks": {ctx: t.Context(),
			err: formatUnpackFailure(died, "fatal: object of unexpected type")},
		"a git that exited with another code": {ctx: t.Context(),
			err: formatUnpackFailure(newGitExit(t, gitLookupMissExitCode), "fatal: failed to write object")},
		"a git that could not start":   {ctx: t.Context(), err: &exec.Error{Name: "git", Err: exec.ErrNotFound}},
		"any other error":              {ctx: t.Context(), err: errors.New("hashing the tree failed")},
		"a loose write after the end":  {ctx: ended, err: looseFailure},
		"a git killed by the end":      {ctx: ended, err: unwritten},
		"a write cancelled on its own": {ctx: t.Context(), err: &looseObjectWriteError{err: context.Canceled}},
		"a write that ran out":         {ctx: t.Context(), err: &looseObjectWriteError{err: context.DeadlineExceeded}},
	} {
		t.Run(name, func(t *testing.T) {
			got := store.classifyMessageWrite(row.ctx, row.err, refusalTestMessageObject)

			require.ErrorIs(t, got, row.err)
			assert.Equal(t, row.err.Error(), got.Error(), "the text is the write's own")
			assert.Equal(t, row.isRefusal, IsObjectStoreRefusal(got))
			var refusal *ObjectStoreRefusalError
			if errors.As(got, &refusal) {
				assert.Equal(t, store.Dir, refusal.Store)
				assert.Equal(t, refusalTestMessageObject, refusal.Object, "the refusal names the message's commit")
			}
		})
	}
}

// TestEachGitWritePhraseMarksARefusal: each phrase with which git says that
// it could not write an object for the store's sake, alone in what git
// printed, marks the store's refusal; and each reason of a write that ran out
// of the process's own resources, after a phrase that would mark one, marks
// none. Every text carries one phrase of each list only, so that a phrase
// left out of its list fails its row.
func TestEachGitWritePhraseMarksARefusal(t *testing.T) {
	store := &LocalGitx{Dir: t.TempDir()}
	died := newGitExit(t, gitDieExitCode)
	for stderr, isRefusal := range map[string]bool{
		"fatal: unable to create temporary file: No space left on device":                         true,
		"error: insufficient permission for adding an object to repository database .git/objects": true,
		"fatal: unable to write loose object file: No space left on device":                       true,
		"fatal: error when closing loose object file: No space left on device":                    true,
		"fatal: unable to write file .git/objects/5f/tmp_obj_a1b2c3: Disk quota exceeded":         true,
		"fatal: fsync error on '.git/objects/5f/tmp_obj_a1b2c3': Input/output error":              true,
		"fatal: failed to write object":                                                           true,
		"fatal: unable to write loose object file: Too many open files":                           false,
		"fatal: unable to write loose object file: Cannot allocate memory":                        false,
		"fatal: unable to write loose object file: Out of memory":                                 false,
		"fatal: unable to write loose object file: Resource temporarily unavailable":              false,
	} {
		t.Run(stderr, func(t *testing.T) {
			err := formatUnpackFailure(died, stderr)

			got := store.classifyMessageWrite(t.Context(), err, refusalTestMessageObject)

			assert.Equal(t, isRefusal, IsObjectStoreRefusal(got))
		})
	}
}
