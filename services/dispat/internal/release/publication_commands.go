// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"context"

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

// FolderRestorationObserverx is told about every restoration of a package's
// folder after the package failed or was skipped: right before the folder is
// restored and once it has been, whatever the restoration ended with. Ended
// reports its own failures, because the restoration has already run.
type FolderRestorationObserverx interface {
	FolderRestorationStarted(ctx context.Context, rel *plan.Release)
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
