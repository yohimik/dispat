// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

// What a check of relevant inputs takes for the writes of the run's own
// writers of a package's folder (CCME §28.3, §28.6): the registered writes
// of the restoration of a failed or blocked package's folder and of the
// native step of a sign or version frame of a member of a version group, and
// a publication command's writes in its own package's folder.
//
// For a path the check's reader read, the content expected starts as what
// the reader read. A registration that was open when the reader read, or
// opened afterwards, adds the content it registered while it is open; once it
// has ended, where it wrote the path after the read, the registered content
// is the only one expected, and where it wrote it before the read, the
// registered content is expected no more unless it is what was read. A
// publication command is a script and registers nothing: while it runs, a path of its folder that differs from what its
// revalidation read is taken for the command's, and every path of it is where
// the reader read the folder after that revalidation; once it has ended, the
// paths it so took are expected to hold what it left. Any other content is a
// change by something else, wherever and whenever it landed, while a writer
// ran included; a change a registered writer then overwrote leaves nothing.

import (
	"context"
	"fmt"
	"os"
	"slices"
	"sort"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	trustedFolderWritePathsLogKey   = "paths"
	trustedFolderWriteWritersLogKey = "writers"
	trustedFolderWriteFormat        = "%s of %s"
	trustedFolderWriteAdmittedText  = "changed paths that the run's own writers of a package folder wrote " +
		"there are no change to what this package was built from"
	trustedFolderWriteCompareFormat = "reading what the writers of the package folders of %s left: %w"
	folderRestorationUnregistered   = "what the restoration of the package's folder writes could not be " +
		"registered, so later checks read it as anybody's write"
	nativeWriteUnregisteredLogText = "what the frame's native step writes in its package's folder could not be " +
		"registered, so the checks of its version group's other members read it as anybody's write"
	nativeWriteOutsideFolderLogText = "the native step wrote outside its package's folder, which no check takes " +
		"for its own"
	folderWriteNoClock             = uint64(0)
	trustedFolderWriteLiteralPath  = ":(top,literal)"
	trustedFolderWriteExcludedPath = ":(exclude,top,literal)"
	trustedFolderWriteKeySeparator = "\x00"
)

// FolderRestorationStarted registers what the restoration of rel's folder
// will write before it writes anything: every path it takes back, with the
// content it restores, and every untracked file it removes, as absent. A
// registration that fails is a warning: the folder is still restored, and
// later checks read the restoration as anybody's write, which is the stricter
// answer.
func (r *relevantInputs) FolderRestorationStarted(ctx context.Context, rel *plan.Release) {
	if r.coordinator == nil || rel == nil || rel.Pkg == nil {
		return
	}
	git, root := r.resolveOwner(rel)
	if git == nil {
		return
	}
	restored, err := git.RevertDirContents(ctx, rel.Pkg.Dir)
	if err != nil {
		logbridge.FromZerolog(r.app.log).Warn(folderRestorationUnregistered,
			logger.Err(err),
			logger.Str("package", rel.Pkg.Name),
		)
		return
	}
	id := r.coordinator.OpenFolderRegistration(execution.FolderRegistrationRequest{Package: rel.Pkg.Name,
		Repository: rel.Pkg.Repository, Folder: relativeRepositoryPath(root, rel.Pkg.Dir),
		Writer: execution.FolderWriterRestoration})
	contents := make(map[string]execution.FolderContent, len(restored))
	for path, content := range restored {
		contents[path] = execution.FolderContent{Mode: content.Mode, Object: content.Object}
	}
	if err := r.coordinator.RegisterFolderContents(id, contents); err != nil {
		logbridge.FromZerolog(r.app.log).Warn(folderRestorationUnregistered,
			logger.Err(err),
			logger.Str("package", rel.Pkg.Name),
		)
	}
	r.mu.Lock()
	r.restorations[rel.Pkg.Name] = id
	r.mu.Unlock()
}

// FolderRestored marks every path the restoration of rel's folder registered
// written: its checkout and clean have run, so a later write there is not
// the restoration's.
func (r *relevantInputs) FolderRestored(_ context.Context, rel *plan.Release) {
	if r.coordinator == nil || rel == nil || rel.Pkg == nil {
		return
	}
	r.mu.Lock()
	id, isRegistered := r.restorations[rel.Pkg.Name]
	r.mu.Unlock()
	if isRegistered {
		r.coordinator.MarkFolderRegistrationWritten(id)
	}
}

// FolderRestorationEnded ends the registration of the restoration of rel's
// folder.
func (r *relevantInputs) FolderRestorationEnded(_ context.Context, rel *plan.Release) {
	if r.coordinator == nil || rel == nil || rel.Pkg == nil {
		return
	}
	r.mu.Lock()
	id, isRegistered := r.restorations[rel.Pkg.Name]
	delete(r.restorations, rel.Pkg.Name)
	r.mu.Unlock()
	if isRegistered {
		r.coordinator.CloseFolderRegistration(id)
	}
}

// NativeStepStarted opens the registration of the native step of rel's sign
// or version frame where another releasing member of rel's version group
// publishes into rel's repository, and reads rel's folder: nothing orders the
// frame before that member's build. Elsewhere every reader of the folder is
// ordered after the frame, and nothing is registered.
func (r *relevantInputs) NativeStepStarted(_ context.Context, rel *plan.Release,
	stage string) release.NativeWriteRegistrarx {
	if r.coordinator == nil || rel == nil || rel.Pkg == nil || !r.isReadByAGroupSibling(rel) {
		return nil
	}
	git, root := r.resolveOwner(rel)
	if git == nil {
		return nil
	}
	folder := relativeRepositoryPath(root, rel.Pkg.Dir)
	return &nativeStepRegistration{inputs: r, rel: rel, git: git, root: root, folder: folder,
		id: r.coordinator.OpenFolderRegistration(execution.FolderRegistrationRequest{Package: rel.Pkg.Name,
			Repository: rel.Pkg.Repository, Folder: folder, Writer: execution.FormatPreparationFrameWriter(stage)})}
}

// nativeStepRegistration is the registration of one native step's writes.
type nativeStepRegistration struct {
	inputs *relevantInputs
	rel    *plan.Release
	git    *gitx.LocalGitx
	root   string
	folder string
	id     execution.FolderRegistrationID
}

// RegisterNativeWrite registers one file of the step's own folder with the
// blob a capture will store for the bytes it will hold: the path's
// attributes apply, so a manifest checked out with CRLF line ends or through
// a clean filter is registered as `git add` stores it. Its mode is left to
// the repository: a capture records it the way the repository's settings
// make git record it.
func (n *nativeStepRegistration) RegisterNativeWrite(ctx context.Context, path string, data []byte, _ os.FileMode) {
	relative := relativeRepositoryPath(n.root, path)
	if !isUnderAnyFolder(relative, []string{n.folder}) {
		if log := appLogAt(n.inputs.app.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(nativeWriteOutsideFolderLogText,
				logger.Str("package", n.rel.Pkg.Name),
				logger.Str("path", relative),
			)
		}
		return
	}
	object, err := n.git.HashBlobAt(ctx, relative, data)
	if err != nil {
		logbridge.FromZerolog(n.inputs.app.log).Warn(nativeWriteUnregisteredLogText,
			logger.Err(err),
			logger.Str("package", n.rel.Pkg.Name),
			logger.Str("path", relative),
		)
		return
	}
	if err := n.inputs.coordinator.RegisterFolderContents(n.id, map[string]execution.FolderContent{
		relative: {Object: object}}); err != nil {
		logbridge.FromZerolog(n.inputs.app.log).Warn(nativeWriteUnregisteredLogText,
			logger.Err(err),
			logger.Str("package", n.rel.Pkg.Name),
			logger.Str("path", relative),
		)
	}
}

// NativeWriteDone marks one registered file of the step's own folder
// written.
func (n *nativeStepRegistration) NativeWriteDone(_ context.Context, path string) {
	relative := relativeRepositoryPath(n.root, path)
	if isUnderAnyFolder(relative, []string{n.folder}) {
		n.inputs.coordinator.MarkFolderContentWritten(n.id, relative)
	}
}

// EndNativeStep ends the registration.
func (n *nativeStepRegistration) EndNativeStep(context.Context) {
	n.inputs.coordinator.CloseFolderRegistration(n.id)
}

// isReadByAGroupSibling reports whether another releasing member of rel's
// version group publishes into rel's repository, so its check reads rel's
// folder (see resolveRelevantPackages).
func (r *relevantInputs) isReadByAGroupSibling(rel *plan.Release) bool {
	group := rel.Pkg.VersionGroupIdentity()
	if group == compiledRelevantNoIdentity {
		return false
	}
	for name, other := range r.plan.Releases {
		if name == rel.Pkg.Name || other == nil || other.Pkg == nil || !other.IsReleasing() {
			continue
		}
		if other.Pkg.VersionGroupIdentity() == group && other.Pkg.Repository == rel.Pkg.Repository {
			return true
		}
	}
	return false
}

// trustedFolderWriteCheck is one check of relevant inputs: what its reader
// read (Baseline, at ReadAt on the run's clock), the state it compares with
// (Current), the package folders it compares and the files of them it leaves
// out, and the paths that differ between the two states.
type trustedFolderWriteCheck struct {
	Git      *gitx.LocalGitx
	Release  *plan.Release
	Baseline string
	ReadAt   uint64
	Current  string
	Folders  []string
	Excluded []string
	Changed  []string
}

// folderWriters is the writers of a check's folders whose writes the
// check's reader did not read: the registrations that were open when it
// read, or opened afterwards, and the publication commands that had not
// ended by then.
type folderWriters struct {
	registrations []execution.FolderRegistration
	windows       []execution.PublicationWindow
}

// folderPathFacts is what one path held at each moment a check reads: what
// the reader read, what it holds now, and, by window, what each publication
// command's revalidation read there and what the command left.
type folderPathFacts struct {
	read    execution.FolderContent
	current execution.FolderContent
	checked map[int]execution.FolderContent
	left    map[int]execution.FolderContent
}

// filterTrustedFolderWrites answers the paths of check that are changes by
// something other than the run's own writers of the package folders, the
// changed ones and those a writer wrote after the reader read them.
func (r *relevantInputs) filterTrustedFolderWrites(ctx context.Context,
	check trustedFolderWriteCheck) ([]string, error) {
	if r.coordinator == nil {
		return check.Changed, nil
	}
	writers := resolveFolderWriters(r.coordinator.FolderWriteHistory(check.Release.Pkg.Repository), check)
	if len(writers.registrations) == compiledRelevantNoPaths && len(writers.windows) == compiledRelevantNoPaths {
		return check.Changed, nil
	}
	paths, err := r.resolveTrustedFolderCandidates(ctx, check, writers)
	if err != nil {
		return nil, err
	}
	facts, err := readFolderPathFacts(ctx, check, writers, paths)
	if err != nil {
		return nil, fmt.Errorf(trustedFolderWriteCompareFormat, check.Release.Pkg.Repository, err)
	}
	var foreign, admitted []string
	for _, path := range paths {
		readLive := func() (execution.FolderContent, error) {
			live, err := check.Git.WorktreePathContent(ctx, path)
			return execution.FolderContent{Mode: live.Mode, Object: live.Object}, err
		}
		if isForeignFolderChange(path, check.ReadAt, facts[path], writers, readLive) {
			foreign = append(foreign, path)
		} else if slices.Contains(check.Changed, path) {
			admitted = append(admitted, path)
		}
	}
	if len(admitted) != compiledRelevantNoPaths {
		if log := appLogAt(r.app.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(trustedFolderWriteAdmittedText,
				logger.Str("package", check.Release.Pkg.Name),
				logger.Strs(trustedFolderWriteWritersLogKey, formatFolderWriters(writers)),
				logger.Strs(trustedFolderWritePathsLogKey, admitted),
			)
		}
	}
	return foreign, nil
}

// resolveFolderWriters is the writers of history whose writes the reader of
// check did not read, in folders the check compares, but for the publication
// commands whose end was not captured.
func resolveFolderWriters(history execution.FolderWriteHistory, check trustedFolderWriteCheck) folderWriters {
	var writers folderWriters
	for _, registration := range history.Registrations {
		if registration.Closed != folderWriteNoClock && registration.Closed <= check.ReadAt {
			continue
		}
		if isUnderAnyFolder(registration.Folder, check.Folders) {
			writers.registrations = append(writers.registrations, registration)
		}
	}
	for _, window := range history.Windows {
		if window.Ended != folderWriteNoClock && window.Ended <= check.ReadAt {
			continue
		}
		// A command whose end was not captured takes nothing: its folder is
		// compared as anybody's, its own writes there included.
		if window.IsEndUncaptured() {
			continue
		}
		if isUnderAnyFolder(window.Folder, check.Folders) {
			writers.windows = append(writers.windows, window)
		}
	}
	return writers
}

// resolveTrustedFolderCandidates is every path the check has to judge, in
// order: the changed ones, every path a registration names, every path a
// publication command changed, and, for a command whose folder the reader
// read after its revalidation, every path where what it left differs from
// what the reader read.
func (r *relevantInputs) resolveTrustedFolderCandidates(ctx context.Context, check trustedFolderWriteCheck,
	writers folderWriters) ([]string, error) {
	candidates := make(map[string]bool, len(check.Changed))
	for _, path := range check.Changed {
		candidates[path] = true
	}
	add := func(path string) {
		if isUnderAnyFolder(path, check.Folders) && !slices.Contains(check.Excluded, path) {
			candidates[path] = true
		}
	}
	for _, registration := range writers.registrations {
		for path := range registration.Contents {
			add(path)
		}
	}
	for _, window := range writers.windows {
		if window.Ended == folderWriteNoClock {
			continue
		}
		// What the command changed, and, for a reader that read its folder
		// after its revalidation, what it left that differs from the read.
		differing, err := r.resolveWindowChanges(ctx, check, window)
		if err != nil {
			return nil, fmt.Errorf(trustedFolderWriteCompareFormat, check.Release.Pkg.Repository, err)
		}
		for _, path := range differing {
			add(path)
		}
	}
	paths := make([]string, compiledRelevantNoPaths, len(candidates))
	for path := range candidates {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths, nil
}

// resolveWindowChanges is the paths of an ended command's folder a check
// judges: where what the command left differs from what its revalidation
// read, which every check of the run shares and which is compared once, or,
// for a reader that read the folder after that revalidation, from what the
// reader read.
func (r *relevantInputs) resolveWindowChanges(ctx context.Context, check trustedFolderWriteCheck,
	window execution.PublicationWindow) ([]string, error) {
	folder := []string{trustedFolderWriteLiteralPath + window.Folder}
	for _, nested := range window.Nested {
		folder = append(folder, trustedFolderWriteExcludedPath+nested)
	}
	if window.CheckedAt < check.ReadAt {
		return check.Git.ChangedPathsBetween(ctx, check.Baseline, window.Left, folder)
	}
	key := window.Checked + trustedFolderWriteKeySeparator + window.Left + trustedFolderWriteKeySeparator + window.Folder
	r.mu.Lock()
	changed, isCompared := r.windowChanges[key]
	r.mu.Unlock()
	if isCompared {
		return changed, nil
	}
	changed, err := check.Git.ChangedPathsBetween(ctx, window.Checked, window.Left, folder)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	r.windowChanges[key] = changed
	r.mu.Unlock()
	return changed, nil
}

// readFolderPathFacts reads what each path held at each moment the check
// judges it by, one listing of each state.
func readFolderPathFacts(ctx context.Context, check trustedFolderWriteCheck, writers folderWriters,
	paths []string) (map[string]folderPathFacts, error) {
	read, err := readPathContents(ctx, check.Git, check.Baseline, paths)
	if err != nil {
		return nil, err
	}
	current, err := readPathContents(ctx, check.Git, check.Current, paths)
	if err != nil {
		return nil, err
	}
	facts := make(map[string]folderPathFacts, len(paths))
	for _, path := range paths {
		facts[path] = folderPathFacts{read: read[path], current: current[path],
			checked: map[int]execution.FolderContent{}, left: map[int]execution.FolderContent{}}
	}
	for index, window := range writers.windows {
		var held []string
		for _, path := range paths {
			if window.IsHolding(path) {
				held = append(held, path)
			}
		}
		if len(held) == compiledRelevantNoPaths {
			continue
		}
		checked, err := readPathContents(ctx, check.Git, window.Checked, held)
		if err != nil {
			return nil, err
		}
		left := map[string]execution.FolderContent{}
		if window.Ended != folderWriteNoClock {
			if left, err = readPathContents(ctx, check.Git, window.Left, held); err != nil {
				return nil, err
			}
		}
		for _, path := range held {
			facts[path].checked[index] = checked[path]
			facts[path].left[index] = left[path]
		}
	}
	return facts, nil
}

// readPathContents is what revision holds at each of paths.
func readPathContents(ctx context.Context, git *gitx.LocalGitx, revision string,
	paths []string) (map[string]execution.FolderContent, error) {
	listed, err := git.PathContents(ctx, revision, paths)
	if err != nil {
		return nil, err
	}
	contents := make(map[string]execution.FolderContent, len(listed))
	for path, content := range listed {
		contents[path] = execution.FolderContent{Mode: content.Mode, Object: content.Object}
	}
	return contents, nil
}

// isForeignFolderChange judges one path: whether what it holds now is a
// change by something other than the run's own writers of the folder it
// lies in, given what it held at each moment and the writers the reader,
// which read it at readAt, did not read. readLive reads what the path holds
// in the working tree now; it is asked only for a path in the folder of a
// running publication command that would otherwise be reported.
func isForeignFolderChange(path string, readAt uint64, facts folderPathFacts, writers folderWriters,
	readLive func() (execution.FolderContent, error)) bool {
	const (
		opened = iota
		closed
		ended
	)
	type event struct {
		at    uint64
		kind  int
		index int
	}
	expected := []execution.FolderContent{facts.read}
	var events []event
	for index, registration := range writers.registrations {
		if _, isRegistered := registration.Contents[path]; !isRegistered {
			continue
		}
		if registration.Opened <= readAt {
			expected = append(expected, registration.Contents[path])
		} else {
			events = append(events, event{at: registration.Opened, kind: opened, index: index})
		}
		if registration.Closed != folderWriteNoClock {
			events = append(events, event{at: registration.Closed, kind: closed, index: index})
		}
	}
	for index, window := range writers.windows {
		if window.Ended != folderWriteNoClock && window.IsHolding(path) {
			events = append(events, event{at: window.Ended, kind: ended, index: index})
		}
	}
	sort.Slice(events, func(i, j int) bool { return events[i].at < events[j].at })
	for _, e := range events {
		switch e.kind {
		case opened:
			expected = append(expected, writers.registrations[e.index].Contents[path])
		case closed:
			// A path the writer wrote after the read holds what it wrote. A
			// path it wrote before the read was read as it then was, so the
			// written content is no longer taken, unless that is what was
			// read: putting it back after the end is somebody else's write.
			registration := writers.registrations[e.index]
			registered := registration.Contents[path]
			if registration.Written[path] > readAt {
				expected = []execution.FolderContent{registered}
			} else if !isSameFolderContent(registered, facts.read) {
				expected = slices.DeleteFunc(expected, func(content execution.FolderContent) bool {
					return content == registered
				})
			}
		case ended:
			window := writers.windows[e.index]
			if window.CheckedAt < readAt || facts.left[e.index] != facts.checked[e.index] {
				expected = []execution.FolderContent{facts.left[e.index]}
			}
		}
	}
	if slices.ContainsFunc(expected, func(content execution.FolderContent) bool {
		return isSameFolderContent(content, facts.current)
	}) {
		return false
	}
	for index, window := range writers.windows {
		if window.Ended != folderWriteNoClock || !window.IsHolding(path) {
			continue
		}
		// A capture keeps a running command's folder as its check read it,
		// so what the path holds now in the working tree decides whether
		// the command took it; reading it fails only where the command is
		// changing it.
		if window.CheckedAt < readAt {
			return false
		}
		live, err := readLive()
		if err != nil || live != facts.checked[index] {
			return false
		}
	}
	return true
}

// isSameFolderContent reports whether a path holds what was expected there.
// An expectation with no mode, a native step's registered bytes, leaves the
// mode to the repository.
func isSameFolderContent(expected, held execution.FolderContent) bool {
	return expected.Object == held.Object && (expected.Mode == "" || expected.Mode == held.Mode)
}

// formatFolderWriters names the writers for the debug line.
func formatFolderWriters(writers folderWriters) []string {
	names := make([]string, compiledRelevantNoPaths,
		len(writers.registrations)+len(writers.windows))
	for _, registration := range writers.registrations {
		names = append(names, fmt.Sprintf(trustedFolderWriteFormat, registration.Writer, registration.Package))
	}
	for _, window := range writers.windows {
		names = append(names, fmt.Sprintf(trustedFolderWriteFormat,
			execution.FolderWriterPublicationCommand, window.Package))
	}
	return names
}
