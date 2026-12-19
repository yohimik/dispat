// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"context"
	"os"

	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

// PublicationCommandObserverx is told about every publication command a node
// runs in its checkout: right before the command starts and once it has
// ended, whatever it ended with. Both calls come from the task's own
// goroutine; Ended reports its own failures, because the command they follow
// has already run and nothing the executor could do would undo it.
type PublicationCommandObserverx interface {
	PublicationCommandStarted(rel *plan.Release)
	PublicationCommandEnded(ctx context.Context, rel *plan.Release)
}

// PreparationFrameObserverx is told about the native step of every sign or
// version frame the orchestrator runs in its checkout, while the frame holds
// its guard: NativeStepStarted answers the registrar of the step's writes,
// or nil where nothing the step writes is registered. stage is the frame's
// stage name as its configuration spells it.
type PreparationFrameObserverx interface {
	NativeStepStarted(ctx context.Context, rel *plan.Release, stage string) NativeWriteRegistrarx
}

// NativeWriteRegistrarx registers what one native step writes (CCME §28.3):
// RegisterNativeWrite each file with the bytes and mode it will hold, before
// it is written, NativeWriteDone once it has been written, and EndNativeStep
// once the step has ended, whatever it ended with. All report their own
// failures: a write that could not be registered is still made, and the
// checks read it as anybody else's.
type NativeWriteRegistrarx interface {
	RegisterNativeWrite(ctx context.Context, path string, data []byte, mode os.FileMode)
	NativeWriteDone(ctx context.Context, path string)
	EndNativeStep(ctx context.Context)
}

// FolderRestorationObserverx is told about every restoration of a package's
// folder after the package failed or was skipped, while the restoration holds
// its guard: right before the folder is restored, when the restoration
// registers what it will write, once the folder has been restored, and at
// its end, whatever the restoration ended with. All report their own
// failures, because the restoration runs either way.
type FolderRestorationObserverx interface {
	FolderRestorationStarted(ctx context.Context, rel *plan.Release)
	FolderRestored(ctx context.Context, rel *plan.Release)
	FolderRestorationEnded(ctx context.Context, rel *plan.Release)
}

// notePublicationCommandStarted tells the observer that this task's
// publication command starts. Other stages tell nothing.
func (tc *taskCtx) notePublicationCommandStarted(label Stage) {
	if !label.IsAuthorized || tc.PublicationCommands == nil {
		return
	}
	tc.PublicationCommands.PublicationCommandStarted(tc.rel)
}

// notePublicationCommandEnded tells the observer that this task's
// publication command has ended.
func (tc *taskCtx) notePublicationCommandEnded(ctx context.Context, label Stage) {
	if !label.IsAuthorized || tc.PublicationCommands == nil {
		return
	}
	tc.PublicationCommands.PublicationCommandEnded(ctx, tc.rel)
}
