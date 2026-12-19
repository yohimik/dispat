// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

// The native step of a sign or version frame registers each file it writes,
// with the bytes it leaves there, before it writes it (CCME §28.3). The
// manifest writers read a file, rewrite it and replace it in one call, so the
// step runs each of them on a private copy first, under the file's own name
// in a folder of its own in the system's temporary folder: what the copy
// holds afterwards is what the file will hold, which is registered, and only
// then written over the file itself through a temporary file beside it, as
// the writer would have written it. The copy is never in the checkout, so no
// capture reads it, and a process killed while it exists leaves no second
// manifest in the package's folder.

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/yohimik/dispat/services/dispat/internal/fsx"
)

const nativeWriteStagingPattern = "dispat-native-write-"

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
// the file itself. Inside one it runs on a private copy outside the checkout,
// registers what the copy then holds, and writes that over the file, its mode
// kept; a copy left as it was is no write at all. A path that is not a
// regular file is the writer's to refuse, so it is given the file itself.
func writeNative[R any](writes *nativeWrites, path string, apply func(string) (R, error)) (R, error) {
	info, err := os.Lstat(path)
	if writes == nil || err != nil || !info.Mode().IsRegular() {
		return apply(path)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		return apply(path)
	}
	staging, err := os.MkdirTemp("", nativeWriteStagingPattern)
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
	if err := fsx.WriteFileAtomic(path, written, info.Mode().Perm()); err != nil {
		return result, err
	}
	writes.registrar.NativeWriteDone(writes.ctx, path)
	return result, nil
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
