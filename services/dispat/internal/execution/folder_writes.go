// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// What the run's own writers of a package's folder did there, as the checks
// of relevant inputs read it (CCME §28.3, §28.6).
//
// Two kinds of writer are trusted there, and they are known in two different
// ways. A writer that registers states its writes itself: the restoration of
// a failed or blocked package's folder (§19.2a) and the native step of a sign
// or version frame of a member of a version group register, before they
// write, each path they will write and the content they will leave there, an
// absent file included. The registration is the writer's own statement, not
// two captures of the folder around it, which would take for the writer's
// whatever else landed in the folder meanwhile. A publication command is a
// script and registers nothing, so what it does is known from the capture
// its own revalidation took right before it and the capture taken once it
// has ended: its window.
//
// Every capture, registration and window event takes a number from one
// clock, so a check can tell what happened after the build it guards read
// the folder from what that build already read.

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	publicationCommandNoCheckedSnapshot = ""
	folderWriteNoSnapshot               = ""
	folderWriteNoSequence               = uint64(0)
	// folderWriteNoExceptedPackage keeps the folder of every running command.
	folderWriteNoExceptedPackage     = ""
	folderWriteSourceErrorFormat     = "execution: package %s has no source for repository %s to capture what the %s of its folder left"
	publicationCommandStartedLogText = "the publication command's window opens at the capture its check accepted"
	folderWriteOutputLogText         = "the state the publication command left is captured"
	folderRegistrationOpenedLogText  = "a writer of a package's own folder registered what it will write"
	folderRegistrationClosedLogText  = "a writer of a package's own folder ended"
	folderWriteFolderLogKey          = "folder"
	folderWritePackageLogKey         = "package"
	folderWriteRepositoryLogKey      = "repository"
	folderWriteWriterLogKey          = "writer"
	folderWritePathsLogKey           = "paths"
	folderWriteAfterSnapshotLogKey   = "after"
	preparationFrameWriterFormat     = "%s frame"
)

// FolderWriter names a trusted writer of a package's own folder: its
// publication command, the restoration of its folder, or the native step of
// one of its sign and version frames, named after the frame's stage.
type FolderWriter string

const (
	// FolderWriterPublicationCommand is the package's publication command.
	FolderWriterPublicationCommand FolderWriter = "publication command"
	// FolderWriterRestoration is the restoration of the package's folder
	// after the package failed or was skipped.
	FolderWriterRestoration FolderWriter = "restoration"
)

// FormatPreparationFrameWriter names the native step of a package's frame of
// one sign or version stage.
func FormatPreparationFrameWriter(stage string) FolderWriter {
	return FolderWriter(fmt.Sprintf(preparationFrameWriterFormat, stage))
}

// FolderContent is what one path holds, as git records it: the mode and the
// object id. The zero value is an absent path.
type FolderContent struct {
	Mode   string
	Object string
}

// IsAbsent reports whether the content is no file at all.
func (c FolderContent) IsAbsent() bool { return c.Object == "" }

// FolderRegistration is one registered writer of a package's own folder:
// the paths it writes, each with the content it leaves there and the clock
// reading taken once the writer wrote it (Written; a path not marked so is
// written by the end), and the clock readings of its registration and of its
// end, after its last write. Closed is zero while it has not ended.
type FolderRegistration struct {
	Package    string
	Repository string
	Folder     string
	Writer     FolderWriter
	Contents   map[string]FolderContent
	Written    map[string]uint64
	Opened     uint64
	Closed     uint64
}

// PublicationWindow is one publication command run in this checkout: its
// package, the folder it may write, the capture its own revalidation accepted
// right before it (Checked, taken at CheckedAt), and once it has ended the
// capture of what it left (Left, at Ended). Ended is zero while the command
// runs; Left is empty where the capture at its end failed, and the window
// then takes nothing.
type PublicationWindow struct {
	Package    string
	Repository string
	Folder     string
	// Nested is the folders of the packages nested in Folder, which the
	// command does not hold (see HeldFolder).
	Nested    []string
	Checked   string
	CheckedAt uint64
	Started   uint64
	Left      string
	Ended     uint64
}

// IsHolding reports whether a repository path lies in the folder the command
// holds: its package's folder less the nested package folders.
func (w PublicationWindow) IsHolding(repositoryPath string) bool {
	return HeldFolder{Folder: w.Folder, Nested: w.Nested}.IsHolding(repositoryPath)
}

// IsEndUncaptured reports whether the command has ended and what it left
// could not be captured.
func (w PublicationWindow) IsEndUncaptured() bool {
	return w.Ended != folderWriteNoSequence && w.Left == folderWriteNoSnapshot
}

// FolderWriteHistory is what the writers of the package folders of one
// repository did, in the order they began.
type FolderWriteHistory struct {
	Registrations []FolderRegistration
	Windows       []PublicationWindow
}

// FolderRegistrationID names one registration of a writer.
type FolderRegistrationID uint64

// FolderRegistrationRequest is a writer about to write a package's own
// folder: the package, its repository, the folder relative to that
// repository's root, and the writer.
type FolderRegistrationRequest struct {
	Package    string
	Repository string
	Folder     string
	Writer     FolderWriter
}

// PublicationCommand is one publication command about to run in this
// checkout: its package, the repository and the folder (relative to that
// repository's root) it may write, and Checked, the capture its own check
// accepted right before it. Nested is the folders of the packages nested in
// Folder, which the command does not hold (see HeldFolder).
type PublicationCommand struct {
	Package    string
	Repository string
	Folder     string
	Nested     []string
	Checked    string
}

// folderWrites is the record of the writers of this checkout's package
// folders.
type folderWrites struct {
	mu            sync.Mutex
	registrations []FolderRegistration
	windows       []PublicationWindow
	running       map[string]int
	// starting orders the commands' starts against the captures: a capture
	// holds it shared from reading which commands run until it has hashed
	// the tree, and a window opens under it exclusively, so a folder a
	// capture walked was no running command's while it did.
	starting sync.RWMutex
}

// open records a registration and answers its id.
func (f *folderWrites) open(request FolderRegistrationRequest, at uint64) FolderRegistrationID {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.registrations = append(f.registrations, FolderRegistration{Package: request.Package,
		Repository: request.Repository, Folder: request.Folder, Writer: request.Writer,
		Contents: make(map[string]FolderContent), Written: make(map[string]uint64), Opened: at})
	return FolderRegistrationID(len(f.registrations))
}

// register adds paths to an open registration, before they are written.
func (f *folderWrites) register(id FolderRegistrationID, contents map[string]FolderContent) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	registration := f.find(id)
	if registration == nil || registration.Closed != folderWriteNoSequence {
		return false
	}
	maps.Copy(registration.Contents, contents)
	for path := range contents {
		// Registered again, so written again: the earlier mark is gone.
		delete(registration.Written, path)
	}
	return true
}

// markWritten records that a registration's writer has written path.
func (f *folderWrites) markWritten(id FolderRegistrationID, path string, at uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if registration := f.find(id); registration != nil && registration.Closed == folderWriteNoSequence {
		if _, isRegistered := registration.Contents[path]; isRegistered {
			registration.Written[path] = at
		}
	}
}

// markAllWritten records that a registration's writer has written every
// path it registered that no write was marked for yet.
func (f *folderWrites) markAllWritten(id FolderRegistrationID, at uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if registration := f.find(id); registration != nil && registration.Closed == folderWriteNoSequence {
		for path := range registration.Contents {
			if _, isMarked := registration.Written[path]; !isMarked {
				registration.Written[path] = at
			}
		}
	}
}

// close ends a registration, every path no write was marked for written by
// its end.
func (f *folderWrites) close(id FolderRegistrationID, at uint64) (FolderRegistration, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	registration := f.find(id)
	if registration == nil || registration.Closed != folderWriteNoSequence {
		return FolderRegistration{}, false
	}
	for path := range registration.Contents {
		if _, isMarked := registration.Written[path]; !isMarked {
			registration.Written[path] = at
		}
	}
	registration.Closed = at
	return *registration, true
}

func (f *folderWrites) find(id FolderRegistrationID) *FolderRegistration {
	index := int(id) - 1
	if index < 0 || index >= len(f.registrations) {
		return nil
	}
	return &f.registrations[index]
}

// startWindow records a publication command that starts.
func (f *folderWrites) startWindow(window PublicationWindow) {
	f.starting.Lock()
	defer f.starting.Unlock()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.running == nil {
		f.running = make(map[string]int)
	}
	f.running[window.Package] = len(f.windows)
	f.windows = append(f.windows, window)
}

// runningWindow answers the window of packageName's running command.
func (f *folderWrites) runningWindow(packageName string) (PublicationWindow, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	index, isRunning := f.running[packageName]
	if !isRunning {
		return PublicationWindow{}, false
	}
	return f.windows[index], true
}

// endWindow records what packageName's command left.
func (f *folderWrites) endWindow(packageName, left string, at uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	index, isRunning := f.running[packageName]
	if !isRunning {
		return
	}
	delete(f.running, packageName)
	f.windows[index].Left, f.windows[index].Ended = left, at
}

// holdRunningKeeps is what a capture of repository takes from the windows of
// the publication commands running there, other than except's: each such
// held folder as the command's check read it. The folder is the command's
// while it runs (see the window rule in the checks), and a command creates
// and removes files there as it works, which a capture walking it could not
// read. A package folder nested in it is not the command's and is read as
// it is, so a nested package versioned meanwhile is built from its own
// version. No command starts until the capture calls release.
func (f *folderWrites) holdRunningKeeps(repository, except string) ([]gitx.TreeKeep, func()) {
	f.starting.RLock()
	return f.resolveRunningKeeps(repository, except), f.starting.RUnlock
}

// resolveRunningKeeps reads the keeps holdRunningKeeps answers.
func (f *folderWrites) resolveRunningKeeps(repository, except string) []gitx.TreeKeep {
	f.mu.Lock()
	defer f.mu.Unlock()
	names := make([]string, 0, len(f.running))
	for name, index := range f.running {
		if name != except && f.windows[index].Repository == repository {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	keeps := make([]gitx.TreeKeep, 0, len(names))
	for _, name := range names {
		window := f.windows[f.running[name]]
		keeps = append(keeps, gitx.TreeKeep{Tree: window.Checked, Paths: []string{window.Folder},
			Except: window.Nested})
	}
	return keeps
}

// history is what the writers of repository's folders did, copied.
func (f *folderWrites) history(repository string) FolderWriteHistory {
	f.mu.Lock()
	defer f.mu.Unlock()
	var history FolderWriteHistory
	for _, registration := range f.registrations {
		if registration.Repository == repository {
			registration.Contents = maps.Clone(registration.Contents)
			registration.Written = maps.Clone(registration.Written)
			history.Registrations = append(history.Registrations, registration)
		}
	}
	for _, window := range f.windows {
		if window.Repository == repository {
			history.Windows = append(history.Windows, window)
		}
	}
	return history
}

// OpenFolderRegistration opens the registration of a writer of a package's
// own folder, before its first write, and answers its id. Its paths follow
// with RegisterFolderContents, each before it is written.
func (c *Coordinator) OpenFolderRegistration(request FolderRegistrationRequest) FolderRegistrationID {
	if c == nil {
		return 0
	}
	id := c.folderWrites.open(request, c.nextFolderWriteSequence())
	if outputLog := executionLogger(c.Log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
		outputLog.Trace(folderRegistrationOpenedLogText,
			logger.Str(folderWritePackageLogKey, request.Package),
			logger.Str(folderWriteWriterLogKey, string(request.Writer)))
	}
	return id
}

// ErrFolderRegistrationClosed is a registration that takes no more paths:
// it has ended, or it was never opened.
var ErrFolderRegistrationClosed = errors.New("execution: the folder registration is not open")

// RegisterFolderContents adds paths, each with the content the writer will
// leave there, to an open registration. A registration that is not open
// takes nothing.
func (c *Coordinator) RegisterFolderContents(id FolderRegistrationID, contents map[string]FolderContent) error {
	if c == nil || !c.folderWrites.register(id, contents) {
		return ErrFolderRegistrationClosed
	}
	return nil
}

// MarkFolderContentWritten records that a registered writer has written
// path, which is the moment a check takes for the write: a capture taken
// between its registration and the write still read what the path held
// before. A path never marked is taken as written at the writer's end.
func (c *Coordinator) MarkFolderContentWritten(id FolderRegistrationID, path string) {
	if c == nil {
		return
	}
	c.folderWrites.markWritten(id, path, c.nextFolderWriteSequence())
}

// MarkFolderRegistrationWritten records that a registered writer has written
// every path it registered and no write was marked for, such as a
// restoration once its checkout has run: a write after this is not its own.
func (c *Coordinator) MarkFolderRegistrationWritten(id FolderRegistrationID) {
	if c == nil {
		return
	}
	c.folderWrites.markAllWritten(id, c.nextFolderWriteSequence())
}

// CloseFolderRegistration ends a registered writer. Until then a check
// accepts, at each registered path, either the content it expected before
// the writer or the registered one; afterwards, for a build that read the
// folder before the writes, the registered one alone.
func (c *Coordinator) CloseFolderRegistration(id FolderRegistrationID) {
	if c == nil {
		return
	}
	registration, isClosed := c.folderWrites.close(id, c.nextFolderWriteSequence())
	if !isClosed {
		return
	}
	paths := slices.Sorted(maps.Keys(registration.Contents))
	if outputLog := executionLogger(c.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(folderRegistrationClosedLogText,
			logger.Str(folderWritePackageLogKey, registration.Package),
			logger.Str(folderWriteWriterLogKey, string(registration.Writer)),
			logger.Strs(folderWritePathsLogKey, paths))
	}
}

// MarkPublicationCommandStarted records that a publication command starts in
// this checkout: its window opens at the capture its own check accepted, and
// every capture until it ends keeps the command's folder as that capture
// holds it. A command whose check captured nothing marks nothing, and its
// writes are read as anybody's.
func (c *Coordinator) MarkPublicationCommandStarted(command PublicationCommand) {
	if c == nil || command.Checked == publicationCommandNoCheckedSnapshot {
		return
	}
	// The window opens between captures, never during one, so a capture
	// either ended before the command started or keeps its folder. It waits
	// for no frame: the guard is not taken.
	c.folderWrites.startWindow(PublicationWindow{Package: command.Package, Repository: command.Repository,
		Folder: command.Folder, Nested: command.Nested, Checked: command.Checked,
		CheckedAt: c.CaptureSequence(command.Checked),
		Started:   c.nextFolderWriteSequence()})
	if outputLog := executionLogger(c.Log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
		outputLog.Trace(publicationCommandStartedLogText,
			logger.Str(folderWritePackageLogKey, command.Package),
			logger.Str(folderWriteFolderLogKey, command.Folder))
	}
}

// CapturePublicationCommandOutput is called once command has ended: under
// the exclusive guard it captures the repository as the command left it, the
// folders of the commands still running kept from their windows, and closes
// the window. A capture that fails closes the window with nothing left, which
// takes no path of the folder for the command's: every later check compares
// that folder as anybody's, the command's own writes included, which is the
// stricter answer, rather than leaving the folder to a command that no
// longer runs.
func (c *Coordinator) CapturePublicationCommandOutput(ctx context.Context, command PublicationCommand) error {
	if c == nil || command.Checked == publicationCommandNoCheckedSnapshot {
		return nil
	}
	if _, isRunning := c.folderWrites.runningWindow(command.Package); !isRunning {
		return nil
	}
	c.guard.Lock()
	defer c.guard.Unlock()
	left, err := c.capturePublicationCommandLeft(ctx, command)
	c.folderWrites.endWindow(command.Package, left, c.nextFolderWriteSequence())
	if err != nil {
		return err
	}
	if outputLog := executionLogger(c.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(folderWriteOutputLogText,
			logger.Str(folderWritePackageLogKey, command.Package),
			logger.Str(folderWriteRepositoryLogKey, command.Repository),
			logger.Str(folderWriteAfterSnapshotLogKey, left))
	}
	return nil
}

// capturePublicationCommandLeft captures command's repository as the command
// left it, and answers no capture where it cannot.
func (c *Coordinator) capturePublicationCommandLeft(ctx context.Context, command PublicationCommand) (string, error) {
	if c.dispatch.Sources == nil || c.dispatch.OpenRepository == nil || c.snapshots == nil {
		return folderWriteNoSnapshot, fmt.Errorf(folderWriteSourceErrorFormat, command.Package, command.Repository,
			FolderWriterPublicationCommand)
	}
	for _, source := range c.dispatch.Sources(command.Package) {
		if source.Name == command.Repository {
			left, err := c.captureKeepingRunningFolders(ctx, source, command.Package)
			if err != nil {
				return folderWriteNoSnapshot, err
			}
			return left, nil
		}
	}
	return folderWriteNoSnapshot, fmt.Errorf(folderWriteSourceErrorFormat, command.Package, command.Repository,
		FolderWriterPublicationCommand)
}

// FolderWriteHistory is what the writers of the package folders of
// repository did, in the order they began.
func (c *Coordinator) FolderWriteHistory(repository string) FolderWriteHistory {
	if c == nil {
		return FolderWriteHistory{}
	}
	return c.folderWrites.history(repository)
}

// captureKeepingRunningFolders captures source's working state with the
// folder of every publication command running there, other than except's,
// kept as that command's check read it. Every capture of a run's checkout
// after its commands may have started is taken here.
//
// A kept folder is never an input state a build did not read. Every capture
// a build is recorded against is also what it runs on: a node's task, the
// first node's own included, materializes that commit as a detached worktree
// (Checkout.Materialize). So the remembered snapshot a publication is
// revalidated against, the input identity a signed result carries and the
// outputs a later task reuses all hold the folder as the command's check read
// it, which is what the build read. After a command whose end was not
// captured its check compares that folder strictly, as a read of the
// command's revalidation capture would be (§28.3).
func (c *Coordinator) captureKeepingRunningFolders(ctx context.Context, source Source, except string) (string, error) {
	kept, release := c.folderWrites.holdRunningKeeps(source.Name, except)
	defer release()
	return c.snapshots.captureState(ctx, stateRequest{git: c.dispatch.OpenRepository(source.Dir),
		source: source, log: c.Log, kept: kept})
}

// nextFolderWriteSequence reads the clock every capture, registration and
// window event of this run is ordered by.
func (c *Coordinator) nextFolderWriteSequence() uint64 {
	if c.snapshots == nil {
		return folderWriteNoSequence
	}
	return c.snapshots.tick()
}

// CaptureSequence is the clock reading of the first capture this run took
// that produced commit, and zero for a state this run did not capture, such
// as a pinned source or a state a run before a restart captured: such a
// state was read before anything this run's writers did.
//
// The first capture, because consecutive captures of an unchanged
// repository produce the same commit: the state a build read was the same at
// every one of them, so the earliest reading can only take a later write for
// one made after the read. Where a writer's write was then put back to the
// state the build read before the next capture, that can report the
// put-back write, never miss a change.
//
// The rule has one known gap. A snapshot commit carries a one-second time,
// so a repository that goes from a state to another and back within one
// second gets the first commit back, and a build that read the state on its
// return is given the reading of its first capture, before the change. A
// registered writer or a command window between the two readings is then
// taken as one the build did not read, so a foreign write that leaves
// exactly the content that writer registered or left is taken for the
// writer's and not reported. It needs a round trip of the tree within one
// second and a foreign write of those very bytes; keying the reading by
// capture rather than by commit would close it.
func (c *Coordinator) CaptureSequence(commit string) uint64 {
	if c == nil || c.snapshots == nil {
		return folderWriteNoSequence
	}
	return c.snapshots.capturedSequence(commit)
}
