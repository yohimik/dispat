// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/kit/pkg/logger"
)

const publicationOutputUncapturedLogText = "what the publication command left in its folder could not be " +
	"captured, so later checks read its writes there as changes"

// PublicationCommandStarted tells the coordinator that rel's publication
// command starts here, with the folder it may write and the capture its check
// accepted right before it, so every capture taken meanwhile reads that folder
// as that check did. A package whose check captured nothing tells nothing.
func (r *relevantInputs) PublicationCommandStarted(rel *plan.Release) {
	command, isChecked := r.resolvePublicationCommand(rel)
	if !isChecked {
		return
	}
	r.coordinator.MarkPublicationCommandStarted(command)
}

// PublicationCommandEnded captures what rel's publication command left in
// its folder. A failed capture is a warning, not a failure of the package:
// the command has run, and its window closes taking nothing, so every later
// check compares the folder as anybody's and reads the command's own writes
// there as changes, which is the stricter answer.
func (r *relevantInputs) PublicationCommandEnded(ctx context.Context, rel *plan.Release) {
	command, isChecked := r.resolvePublicationCommand(rel)
	if !isChecked {
		return
	}
	if err := r.coordinator.CapturePublicationCommandOutput(ctx, command); err != nil {
		logbridge.FromZerolog(r.app.log).Warn(publicationOutputUncapturedLogText,
			logger.Err(err),
			logger.Str("package", rel.Pkg.Name),
		)
	}
}

// resolvePublicationCommand is rel's publication command as the coordinator
// tracks it, and false where its check accepted no capture.
func (r *relevantInputs) resolvePublicationCommand(rel *plan.Release) (execution.PublicationCommand, bool) {
	if r.coordinator == nil || rel == nil || rel.Pkg == nil {
		return execution.PublicationCommand{}, false
	}
	git, root := r.resolveOwner(rel)
	if git == nil {
		return execution.PublicationCommand{}, false
	}
	r.mu.Lock()
	checked, isChecked := r.checked[rel.Pkg.Name]
	r.mu.Unlock()
	if !isChecked {
		return execution.PublicationCommand{}, false
	}
	held, isPlanned := r.resolveHeldFolders(root, rel.Pkg.Repository)[rel.Pkg.Name]
	if !isPlanned {
		held = execution.HeldFolder{Folder: relativeRepositoryPath(root, rel.Pkg.Dir)}
	}
	return execution.PublicationCommand{Package: rel.Pkg.Name, Repository: rel.Pkg.Repository,
		Folder: held.Folder, Nested: held.Nested, Checked: checked}, true
}
