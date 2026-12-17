// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// Captures beside the trusted writers of a package's own folder. A
// publication command is trusted to write its own package's folder (CCME
// §28.6), both files it removes again before it ends and files it leaves, and
// the restoration of a failed or skipped package's folder (§19.2a) rewrites
// that folder to the committed state. A capture taken while such a writer
// runs, for a build's dispatch, a preparation or a revalidation, would record
// whatever its files looked like at that instant, and a later check would find
// them gone or changed and withhold a dependent for a write the rules allow.
// So while a writer runs, every capture of the checkout reads that package's
// folder as it was when the writer started, and never walks it. When the
// writer ends its folder is captured once more, under the same exclusive
// guard, so a later check can tell the writer's own writes, which turn the
// state it started from into the state it left, from a write by anybody else,
// which does not. A sign or version frame holds the guard's shared side while
// it writes, so no capture runs beside it at all (see preparation_frames.go).

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	publicationCommandNoCheckedSnapshot = ""
	folderWriteNoSnapshot               = ""
	folderWriteSourceErrorFormat        = "execution: package %s has no source for repository %s to capture what the %s of its folder left"
	publicationCommandStartedLogText    = "the publication command's folder is read as its check accepted it while the command runs"
	folderWriteOutputLogText            = "the state the writer of a package's own folder left is captured"
	folderWriteFolderLogKey             = "folder"
	folderWritePackageLogKey            = "package"
	folderWriteRepositoryLogKey         = "repository"
	folderWriteWriterLogKey             = "writer"
	folderWriteAfterSnapshotLogKey      = "after"
)

// FolderWriter names a trusted writer of a package's own folder: its
// publication command, the restoration of its folder, or one of its sign and
// version frames, named after the frame's stage (see
// MarkPreparationFrameStarted).
type FolderWriter string

const (
	// FolderWriterPublicationCommand is the package's publication command.
	FolderWriterPublicationCommand FolderWriter = "publication command"
	// FolderWriterRestoration is the restoration of the package's folder
	// after the package failed or was skipped.
	FolderWriterRestoration FolderWriter = "restoration"
)

// PublicationCommand is one publication command run in this checkout: its
// package, the repository and the folder (relative to that repository's root)
// it may write, and Checked, the capture its own check accepted right before
// it.
type PublicationCommand struct {
	Package    string
	Repository string
	Folder     string
	Checked    string
}

// FolderTransition is what one ended writer did to its package's own folder:
// the folder as the writer found it (Before) and as it left it (After), both
// captures of the whole repository. A publication command's Before is the
// capture its own check accepted.
type FolderTransition struct {
	Package    string
	Repository string
	Folder     string
	Writer     FolderWriter
	Before     string
	After      string
}

// folderWrite is one writer running in its package's folder, which every
// capture reads as Before meanwhile.
type folderWrite struct {
	packageName string
	repository  string
	folder      string
	writer      FolderWriter
	before      string
}

// folderWriters is what the captures of one checkout know of the writers of
// package folders: those running, and what each ended one did, in the order
// they ended. Every change is made under the coordinator's exclusive snapshot
// guard as well, so a capture sees a writer either running for the whole
// capture or not at all.
type folderWriters struct {
	mu       sync.Mutex
	running  map[string]folderWrite
	ended    []FolderTransition
	captures uint64
}

// start registers write as running.
func (f *folderWriters) start(write folderWrite) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.running == nil {
		f.running = make(map[string]folderWrite)
	}
	f.running[write.packageName] = write
}

// stop takes packageName's writer out of the running ones and returns it.
func (f *folderWriters) stop(packageName string) (folderWrite, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	write, isRunning := f.running[packageName]
	delete(f.running, packageName)
	return write, isRunning
}

// keep records what an ended writer did. A writer of a package that ended
// before keeps its own transition, so a later check can follow the folder
// through both.
func (f *folderWriters) keep(transition FolderTransition) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ended = append(f.ended, transition)
	f.captures++
}

// resolveKeeps is what a capture of repository takes from the writers
// running in it, in package order.
func (f *folderWriters) resolveKeeps(repository string) []gitx.TreeKeep {
	f.mu.Lock()
	defer f.mu.Unlock()
	names := make([]string, 0, len(f.running))
	for name, write := range f.running {
		if write.repository == repository {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	keeps := make([]gitx.TreeKeep, 0, len(names))
	for _, name := range names {
		write := f.running[name]
		keeps = append(keeps, gitx.TreeKeep{Tree: write.before, Paths: []string{write.folder}})
	}
	return keeps
}

// resolveTransitions is what every ended writer of repository did, in the
// order the writers ended.
func (f *folderWriters) resolveTransitions(repository string) []FolderTransition {
	f.mu.Lock()
	defer f.mu.Unlock()
	transitions := make([]FolderTransition, 0, len(f.ended))
	for _, transition := range f.ended {
		if transition.Repository == repository {
			transitions = append(transitions, transition)
		}
	}
	return transitions
}

// capturedTransitions is how many captures of what a writer left were taken.
func (f *folderWriters) capturedTransitions() uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.captures
}

// MarkPublicationCommandStarted records that a publication command starts in
// this checkout. It waits for any capture in progress, so every capture
// either ended before the command started or reads the command's folder as
// its check accepted it. A command whose check captured nothing marks
// nothing: there is no accepted state to read its folder as.
func (c *Coordinator) MarkPublicationCommandStarted(command PublicationCommand) {
	if c == nil || command.Checked == publicationCommandNoCheckedSnapshot {
		return
	}
	c.guard.Lock()
	defer c.guard.Unlock()
	c.folderWriters.start(folderWrite{packageName: command.Package, repository: command.Repository,
		folder: command.Folder, writer: FolderWriterPublicationCommand, before: command.Checked})
	c.Log.Trace().Str(folderWritePackageLogKey, command.Package).
		Str(folderWriteFolderLogKey, command.Folder).Msg(publicationCommandStartedLogText)
}

// CapturePublicationCommandOutput is called once command has ended: under
// the exclusive guard it stops reading the command's folder as checked and
// captures the repository as the command left it. A capture that fails leaves
// no transition behind, so every later check reads the command's writes as
// changes, which can withhold a dependent but never admits a stray write.
func (c *Coordinator) CapturePublicationCommandOutput(ctx context.Context, command PublicationCommand) error {
	if c == nil || command.Checked == publicationCommandNoCheckedSnapshot {
		return nil
	}
	return c.captureFolderWriteOutput(ctx, command.Package)
}

// FolderTransitions is what every ended writer of a package folder of
// repository did to it, in the order the writers ended.
func (c *Coordinator) FolderTransitions(repository string) []FolderTransition {
	if c == nil {
		return nil
	}
	return c.folderWriters.resolveTransitions(repository)
}

// captureFolderWriteOutput stops reading packageName's folder as its running
// writer found it and records the transition to what the writer left.
func (c *Coordinator) captureFolderWriteOutput(ctx context.Context, packageName string) error {
	c.guard.Lock()
	defer c.guard.Unlock()
	return c.captureFolderWriteOutputHoldingGuard(ctx, packageName)
}

// captureFolderWriteOutputHoldingGuard is captureFolderWriteOutput for a
// caller that holds the guard, as captureRepositoryHoldingGuard requires.
func (c *Coordinator) captureFolderWriteOutputHoldingGuard(ctx context.Context, packageName string) error {
	write, isRunning := c.folderWriters.stop(packageName)
	if !isRunning {
		return nil
	}
	after, err := c.captureRepositoryHoldingGuard(ctx, write)
	if err != nil {
		return err
	}
	c.folderWriters.keep(FolderTransition{Package: write.packageName, Repository: write.repository,
		Folder: write.folder, Writer: write.writer, Before: write.before, After: after})
	c.Log.Debug().Str(folderWritePackageLogKey, write.packageName).
		Str(folderWriteRepositoryLogKey, write.repository).Str(folderWriteWriterLogKey, string(write.writer)).
		Str(folderWriteAfterSnapshotLogKey, after).Msg(folderWriteOutputLogText)
	return nil
}

// captureRepositoryHoldingGuard captures write's repository, reading the
// folders of the writers still running as they found them. Call with the
// guard held exclusively, or shared by a native frame whose repository lane
// keeps every other native writer of the repository out.
func (c *Coordinator) captureRepositoryHoldingGuard(ctx context.Context, write folderWrite) (string, error) {
	if c.dispatch.Sources == nil || c.dispatch.OpenRepository == nil || c.snapshots == nil {
		return folderWriteNoSnapshot, fmt.Errorf(folderWriteSourceErrorFormat, write.packageName,
			write.repository, write.writer)
	}
	for _, source := range c.dispatch.Sources(write.packageName) {
		if source.Name != write.repository {
			continue
		}
		return c.snapshots.captureState(ctx, stateRequest{git: c.dispatch.OpenRepository(source.Dir),
			source: source, log: c.Log, kept: c.folderWriters.resolveKeeps(source.Name)})
	}
	return folderWriteNoSnapshot, fmt.Errorf(folderWriteSourceErrorFormat, write.packageName,
		write.repository, write.writer)
}

// resolveRunningFolderWriteKeeps is what a capture of repository keeps from
// the writers running in its package folders. Call with the guard held.
func (c *Coordinator) resolveRunningFolderWriteKeeps(repository string) []gitx.TreeKeep {
	return c.folderWriters.resolveKeeps(repository)
}
