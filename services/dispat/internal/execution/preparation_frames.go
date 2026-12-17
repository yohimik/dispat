// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// The sign and version frames of a package write its own folder on the first
// node (CCME §19.2a, §28.6), and nothing orders them before the builds of the
// other members of the package's version group, which read that folder as
// members of one release. A frame that waits for a provider's record can
// write its folder after a sibling was built from it, and a check reading
// that write as a change would withhold the sibling and stop the run for a
// write the plan made. So such a frame is a writer of its own folder like a
// publication command: the folder as the frame found it and as it left it are
// both captured, while the frame holds its guard.

import (
	"context"
	"fmt"
)

const preparationFrameWriterFormat = "%s frame"

// PreparationFrame is one sign or version frame of a package: the package,
// its repository, the folder relative to that repository's root and the
// stage the frame runs.
type PreparationFrame struct {
	Package    string
	Repository string
	Folder     string
	Stage      string
}

// MarkPreparationFrameStarted captures the repository as the frame finds it.
// Call it holding the frame's Guard: its shared side keeps every capture out
// and the repository's native lane every other native writer, so nothing
// writes the folder between this capture and the frame.
func (c *Coordinator) MarkPreparationFrameStarted(ctx context.Context, frame PreparationFrame) error {
	if c == nil {
		return nil
	}
	write := folderWrite{packageName: frame.Package, repository: frame.Repository, folder: frame.Folder,
		writer: FolderWriter(fmt.Sprintf(preparationFrameWriterFormat, frame.Stage))}
	before, err := c.captureRepositoryHoldingGuard(ctx, write)
	if err != nil {
		return err
	}
	write.before = before
	c.folderWriters.start(write)
	return nil
}

// CapturePreparationFrameOutput captures the repository as the frame left
// it, still holding the frame's Guard, before the frame's own check reads
// it. A frame that marked nothing captures nothing.
func (c *Coordinator) CapturePreparationFrameOutput(ctx context.Context, frame PreparationFrame) error {
	if c == nil {
		return nil
	}
	return c.captureFolderWriteOutputHoldingGuard(ctx, frame.Package)
}
