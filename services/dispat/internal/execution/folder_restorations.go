// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// The restoration of a failed or skipped package's folder (CCME §19.2a) is a
// writer of that folder like the package's publication command. A consumer
// that proceeds past the package (§19.3) may have been built while the folder
// held the package's version edit; the restoration takes back a version that
// never shipped, and a check that read it as a change would withhold the
// consumer for a write the run itself made, where a run on one machine
// publishes it.

import "context"

const folderRestorationStartedLogText = "the restored folder is read as the restoration found it while it is restored"

// FolderRestoration is the restoration of one package's folder: the package,
// its repository and the folder, relative to that repository's root.
type FolderRestoration struct {
	Package    string
	Repository string
	Folder     string
}

// MarkFolderRestorationStarted captures the repository as the restoration
// finds it and, under the same exclusive guard, starts reading the folder as
// that capture holds it, so no capture sees the folder half restored. A
// capture that fails marks nothing: the restoration still runs, and later
// checks read what it rewrote as changes.
func (c *Coordinator) MarkFolderRestorationStarted(ctx context.Context, restoration FolderRestoration) error {
	if c == nil {
		return nil
	}
	write := folderWrite{packageName: restoration.Package, repository: restoration.Repository,
		folder: restoration.Folder, writer: FolderWriterRestoration}
	c.guard.Lock()
	defer c.guard.Unlock()
	before, err := c.captureRepositoryHoldingGuard(ctx, write)
	if err != nil {
		return err
	}
	write.before = before
	c.folderWriters.start(write)
	c.Log.Trace().Str(folderWritePackageLogKey, restoration.Package).
		Str(folderWriteFolderLogKey, restoration.Folder).Msg(folderRestorationStartedLogText)
	return nil
}

// CaptureFolderRestorationOutput is called once the restoration has ended:
// under the exclusive guard it stops reading the folder as the restoration
// found it and captures the repository as the restoration left it. A
// restoration that marked nothing captures nothing.
func (c *Coordinator) CaptureFolderRestorationOutput(ctx context.Context, restoration FolderRestoration) error {
	if c == nil {
		return nil
	}
	return c.captureFolderWriteOutput(ctx, restoration.Package)
}
