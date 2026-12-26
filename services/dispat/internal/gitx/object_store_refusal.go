// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"syscall"
)

// gitDieExitCode is the exit code of a git command that died on a fatal
// error, as `git unpack-objects` does when it cannot write an object.
const gitDieExitCode = 128

// gitObjectStoreRefusalPhrases are the words with which git, in the C locale
// every invocation asks for, says that it could not write an object into its
// store: a temporary object file or fan-out folder it could not create, an
// object file it could not write, close, sync or move into place.
var gitObjectStoreRefusalPhrases = []string{
	"unable to create temporary file",
	"insufficient permission for adding an object to repository database",
	"unable to write loose object file",
	"error when closing loose object file",
	"unable to write file",
	"fsync error on",
	"failed to write object",
}

// gitProcessResourcePhrases are the reasons of a write that ran out of the
// process's own resources rather than of room in the store: another process
// can write the same object at once.
var gitProcessResourcePhrases = []string{
	"Too many open files",
	"Cannot allocate memory",
	"Out of memory",
	"Resource temporarily unavailable",
}

// ObjectStoreRefusalError is a write of a transport message that this
// process's own object store refused: a loose object file or folder that
// could not be written or synced, or a `git unpack-objects` that exited
// saying that it could not write an object. Nothing of the message reached a
// remote, since every push of it comes after the write. A write that the
// caller's context ended, a git killed by a signal, a write that ran out of
// the process's own resources, a write declined before it started and every
// read are not refusals.
//
// Its text is the refused write's own, so a caller that reports it names the
// object and the store as before.
type ObjectStoreRefusalError struct {
	// Store is the Git folder whose object store refused the write.
	Store string
	// Object is the id of the commit of the message the write was to store.
	Object string
	Err    error
}

func (e *ObjectStoreRefusalError) Error() string { return e.Err.Error() }

func (e *ObjectStoreRefusalError) Unwrap() error { return e.Err }

// IsObjectStoreRefusal reports whether err is, or wraps, a write that this
// process's own object store refused.
func IsObjectStoreRefusal(err error) bool {
	var refusal *ObjectStoreRefusalError
	return errors.As(err, &refusal)
}

// looseObjectWriteError is a loose object file or folder the loose object
// writer could not write or sync. It marks a refusal only for the store of
// the writer that reports it: a copy into another store, such as a local
// remote, reports the same type and is never made an ObjectStoreRefusalError.
type looseObjectWriteError struct {
	err error
}

func (e *looseObjectWriteError) Error() string { return e.err.Error() }

func (e *looseObjectWriteError) Unwrap() error { return e.err }

// classifyMessageWrite answers err, of the write of the message whose commit
// is object, as an ObjectStoreRefusalError of this store when it positively
// is one, and as it is otherwise. A context that ended while the write ran
// can kill git or stop the writer without its error saying so, so no write of
// an ended context is a refusal.
func (c *LocalGitx) classifyMessageWrite(ctx context.Context, err error, object string) error {
	if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if !isLooseObjectStoreRefusal(err) && !isGitObjectStoreRefusal(err) {
		return err
	}
	return &ObjectStoreRefusalError{Store: c.Dir, Object: object, Err: err}
}

// isLooseObjectStoreRefusal reports whether err is a loose object write that
// failed for the store's sake: not for want of the process's own file
// descriptors or memory.
func isLooseObjectStoreRefusal(err error) bool {
	var looseFailure *looseObjectWriteError
	if !errors.As(err, &looseFailure) {
		return false
	}
	return !errors.Is(err, syscall.EMFILE) && !errors.Is(err, syscall.ENFILE) && !errors.Is(err, syscall.ENOMEM)
}

// isGitObjectStoreRefusal reports whether err is a git that exited by itself
// with its fatal exit code, saying that it could not write an object for a
// reason of the store. A git killed by a signal, such as the kernel's OOM
// killer, did not answer at all; a git that could not read its configuration
// or ran out of its own resources says nothing of the store.
func isGitObjectStoreRefusal(err error) bool {
	var gitExit *exec.ExitError
	if !errors.As(err, &gitExit) || gitExit.ProcessState == nil || !gitExit.Exited() ||
		gitExit.ExitCode() != gitDieExitCode {
		return false
	}
	text := err.Error()
	return containsAnyPhrase(text, gitObjectStoreRefusalPhrases) && !containsAnyPhrase(text, gitProcessResourcePhrases)
}

// containsAnyPhrase reports whether text contains one of phrases.
func containsAnyPhrase(text string, phrases []string) bool {
	for _, phrase := range phrases {
		if strings.Contains(text, phrase) {
			return true
		}
	}
	return false
}
