// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

// The native step of a sign or version frame registers each file it writes,
// with the bytes it leaves there, before it writes it (CCME §28.3). The
// manifest writers read a file, rewrite it and replace it in one call, so the
// step runs each of them on a private copy first, in a folder of its own
// beside the file: what the copy holds afterwards is what the file will hold,
// which is registered, and only then renamed over the file itself, as the
// writer would have renamed its own temporary file.

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/yohimik/dispat/services/dispat/internal/fsx"
)

const nativeWriteStagingPattern = ".dispat-native-write-"

// nativeWrites is the registrar of one native step while it runs, and the
// context its registrations are made under: the step's own, which ends with
// it.
type nativeWrites struct {
	ctx       context.Context
	registrar NativeWriteRegistrarx
}

// beginNativeStep opens the registration of this task's native step where
// the step's frame writes its own package's folder and the run registers it,
// and answers how to end it.
func (tc *taskCtx) beginNativeStep(ctx context.Context) func(context.Context) {
	if !tc.stage.isOwnFolderPreparation() || tc.PreparationFrames == nil {
		return func(context.Context) {}
	}
	registrar := tc.PreparationFrames.NativeStepStarted(ctx, tc.rel, tc.stage.Name)
	if registrar == nil {
		return func(context.Context) {}
	}
	tc.nativeWrites = &nativeWrites{ctx: ctx, registrar: registrar}
	return func(ctx context.Context) {
		tc.nativeWrites = nil
		registrar.EndNativeStep(ctx)
	}
}

// writeNative runs apply, a writer that rewrites the file at the path it is
// given, for the file at path. Outside a registered native step it runs on
// the file itself. Inside one it runs on a private copy, registers what the
// copy then holds, and writes that over the file; a copy left as it was is
// no write at all. A path that is not a regular file is the writer's to
// refuse, so it is given the file itself.
func writeNative[R any](writes *nativeWrites, path string, apply func(string) (R, error)) (R, error) {
	info, err := os.Lstat(path)
	if writes == nil || err != nil || !info.Mode().IsRegular() {
		return apply(path)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		return apply(path)
	}
	// Beside the file, so the copy the writer has already made durable is
	// renamed over it rather than written a second time.
	staging, err := os.MkdirTemp(filepath.Dir(path), nativeWriteStagingPattern)
	if err != nil {
		return apply(path)
	}
	defer os.RemoveAll(staging)
	staged := filepath.Join(staging, filepath.Base(path))
	if err := fsx.WriteFileComplete(staged, original, info.Mode().Perm()); err != nil {
		var none R
		return none, err
	}
	result, err := apply(staged)
	if err != nil {
		return result, &stagedWriteError{err: err, staged: staged, path: path}
	}
	written, err := os.ReadFile(staged)
	if err != nil {
		return result, err
	}
	if bytes.Equal(written, original) {
		return result, nil
	}
	writes.registrar.RegisterNativeWrite(writes.ctx, path, written, info.Mode())
	return result, os.Rename(staged, path)
}

// stagedWriteError is a writer's error about the private copy, told about
// the file it stood for.
type stagedWriteError struct {
	err    error
	staged string
	path   string
}

func (e *stagedWriteError) Error() string {
	return strings.ReplaceAll(e.err.Error(), e.staged, e.path)
}

func (e *stagedWriteError) Unwrap() error { return e.err }
