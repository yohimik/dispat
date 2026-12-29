// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// Putting a verified output set where the package that consumes it expects it
// (CCME §28.5).
//
// Installation is atomic at the task-input boundary: a task cannot observe a
// partial output set. That is two things here. Every file is written into a
// staging folder of its own first, so a transfer that fails halfway has
// written nothing anybody can see; and each declared root then replaces its
// destination by a rename, so the folder a consumer's command opens is either
// entirely the old one or entirely the new one. Whether the roots of several
// providers are all in place before the first command runs is the caller's
// ordering, and it is why nothing here starts anything.
//
// Every byte is verified while it is written rather than afterwards. Reading a
// file back to check it would be a second pass over gigabytes and, worse,
// would check what is on disk a moment after the moment it mattered: a digest
// computed as the bytes go past is a digest of exactly what was written.
//
// Nothing here uses a platform-specific open flag or a mode beyond the two an
// entry may carry, because this code is compiled for TinyGo and for Windows as
// well as for the machines a CI job usually runs on.

import (
	"context"

	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/rs/zerolog"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/kit/pkg/logger"
)

// The two folder names an installation leaves in a checkout while it works.
// Both are swept at start-up as well as removed on every path here, because
// the one thing that can leave them behind is a process that was killed.
const (
	// stagingDirName is where a set is assembled before any of it is visible
	// under the name a consumer reads.
	stagingDirName = ".dispat-staging"
	// asidePrefix begins the name a replaced root is moved to, and the name a
	// rollback moves an installed one to. The rename is
	// what makes the replacement atomic, and the old folder is removed
	// afterwards rather than before, so a failed install can put it back.
	asidePrefix = ".dispat-old-"
	// stagingFolderMode keeps staged bytes private to this user, also in a
	// folder beside the checkout that others can read.
	stagingFolderMode os.FileMode = 0o700

	outputListingCancelledErrorFormat = "execution: the output set is not installed, the run was cancelled while its tree was listed: %w"
)

// InstallRequest is one output set being put in place: the store its bytes are
// in, the manifest that describes them, where the roots go, and where the
// assembly happens.
type InstallRequest struct {
	// Git is the object store holding the manifest's tree, which is the
	// mailbox's own store on either machine.
	Git *gitx.LocalGitx
	// Manifest is the set, already validated: nothing here re-checks a path,
	// because a path that reached this far has been held to every rule by the
	// one function both readers use.
	Manifest *OutputManifest
	// Objects is the object of each manifest entry, aligned with its Entries,
	// as ValidateOutputs read them off the manifest's tree. The sweep merge
	// gives none: it runs long after admission, so it reads the tree again and
	// refuses a set whose tree is gone by then.
	Objects []string
	// Dir is the folder the declared roots are installed into, absolute. It is
	// the consuming package's folder in a task checkout, or the orchestrator's
	// own checkout of the package that produced the set.
	Dir string
	// Staging is the folder the set is assembled in, absolute. It is created
	// here and removed on every path, and it is never inside Dir, so a build
	// that looks at its own folder never sees a half-written transfer.
	Staging string
	// turn is the turn at the checkout Dir is in, and nil where one task has
	// that checkout to itself.
	turn *installTurn
	// Log is the logger of whoever is installing.
	Log zerolog.Logger
	// rename replaces os.Rename in tests, which order two installs with it.
	rename func(from, to string) error
}

// move renames one path of the install.
func (r InstallRequest) move(from, to string) error {
	if r.rename != nil {
		return r.rename(from, to)
	}
	return os.Rename(from, to)
}

// InstallOutputs materializes one verified output set and replaces the
// declared roots of the destination with it.
//
// The set is assembled, then moved: a failure before the first rename leaves
// the destination exactly as it was, and a failure during replacement puts
// back every root already moved. That is as atomic as a file system gives
// without a transaction, and it is the boundary §28.5 asks for.
func InstallOutputs(ctx context.Context, request InstallRequest) error {
	if err := os.RemoveAll(request.Staging); err != nil {
		return fmt.Errorf("execution: clearing the staging folder %s: %w", request.Staging, err)
	}
	defer func() {
		if err := os.RemoveAll(request.Staging); err != nil {
			if outputLog := executionLogger(request.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
				outputLog.Warn("a staging folder was not removed",
					logger.Err(err),
					logger.Str("code", CodeTransportRetained),
					logger.Str("category", CategoryTransportCleanup))
			}
		}
	}()
	if err := stageOutputs(ctx, request); err != nil {
		return err
	}
	return replaceOutputRoots(ctx, request)
}

type selectedOutputEntry struct {
	entry ManifestEntry
	oid   string
	store *gitx.LocalGitx
}

// InstallOutputSets merges several admitted sets for one package into one
// staged replacement. A successor's complete-root snapshot supersedes its
// ancestor, including paths it deleted. Incomparable producers may share a
// path only when they produced identical entries.
func InstallOutputSets(ctx context.Context, requests []InstallRequest) error {
	if len(requests) == 0 {
		return nil
	}
	if requests[0].Manifest == nil {
		return fmt.Errorf("execution: missing stage output manifest")
	}
	if len(requests) == 1 {
		return InstallOutputs(ctx, requests[0])
	}
	chosen := make(map[string]selectedOutputEntry)
	first := requests[0]
	live := make([]bool, len(requests))
	byDigest := make(map[string]int, len(requests))
	for i, request := range requests {
		if request.Manifest == nil || request.Manifest.Package != first.Manifest.Package ||
			request.Dir != first.Dir || request.Staging != first.Staging ||
			!slices.Equal(request.Manifest.Roots, first.Manifest.Roots) ||
			len(request.Objects) != len(request.Manifest.Entries) {
			return fmt.Errorf("execution: incompatible output sets for one package")
		}
		live[i] = true
		if prior, exists := byDigest[request.Manifest.Digest]; exists && prior != i {
			return fmt.Errorf("execution: duplicate stage output identity: %w", refuseOutputs(ReasonOutputIdentity))
		}
		byDigest[request.Manifest.Digest] = i
	}
	for j, request := range requests {
		for _, input := range request.Manifest.Inputs {
			if i, exists := byDigest[input.Digest]; exists && i != j {
				live[i] = false
			}
		}
	}
	selected := -1
	for i, request := range requests {
		if !live[i] {
			continue
		}
		if selected < 0 {
			selected = i
		}
		for j, entry := range request.Manifest.Entries {
			current, exists := chosen[entry.Path]
			if !exists {
				chosen[entry.Path] = selectedOutputEntry{entry, request.Objects[j], request.Git}
				continue
			}
			if current.entry != entry {
				return fmt.Errorf("execution: incomparable stage output sets conflict at %s: %w",
					entry.Path, refuseOutputs(ReasonPathConflict))
			}
		}
	}
	if selected < 0 {
		return fmt.Errorf("execution: cyclic stage output provenance: %w", refuseOutputs(ReasonOutputIdentity))
	}
	retainedByLive := make(map[int]map[string]bool)
	consumers := make(map[string][]int)
	for j, request := range requests {
		if !live[j] {
			continue
		}
		retained := make(map[string]bool, len(request.Manifest.Entries))
		for _, entry := range request.Manifest.Entries {
			retained[entry.Path] = true
		}
		retainedByLive[j] = retained
		for _, input := range request.Manifest.Inputs {
			consumers[input.Digest] = append(consumers[input.Digest], j)
		}
	}
	for i, ancestor := range requests {
		if live[i] {
			continue
		}
		for _, j := range consumers[ancestor.Manifest.Digest] {
			retained := retainedByLive[j]
			for _, entry := range ancestor.Manifest.Entries {
				if !retained[entry.Path] {
					if _, exists := chosen[entry.Path]; exists {
						return fmt.Errorf("execution: a stage deletes an output another branch retains at %s: %w",
							entry.Path, refuseOutputs(ReasonPathConflict))
					}
				}
			}
		}
	}
	paths := make([]string, 0, len(chosen))
	for path := range chosen {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	first = requests[selected]
	merged := *first.Manifest
	merged.Entries = make([]ManifestEntry, 0, len(paths))
	orderedEntries := make([]selectedOutputEntry, 0, len(paths))
	merged.Bytes = 0
	for _, path := range paths {
		item := chosen[path]
		merged.Entries = append(merged.Entries, item.entry)
		orderedEntries = append(orderedEntries, item)
		merged.Bytes += item.entry.Size
	}
	merged.Files = len(merged.Entries)
	first.Manifest = &merged
	return installMergedOutputs(ctx, first, orderedEntries)
}

// installMergedOutputs stages one root set from objects that may live in
// different immutable Git stores. It reuses the single-set path checks and
// root replacement, but selects each blob from its admitted producer's store.
func installMergedOutputs(ctx context.Context, request InstallRequest, entries []selectedOutputEntry) error {
	if err := os.RemoveAll(request.Staging); err != nil {
		return fmt.Errorf("execution: clearing the staging folder %s: %w", request.Staging, err)
	}
	defer func() { _ = os.RemoveAll(request.Staging) }()
	if err := os.MkdirAll(request.Staging, stagingFolderMode); err != nil {
		return err
	}
	if err := stageDeclaredRoots(request); err != nil {
		return err
	}
	readers := make(map[*gitx.LocalGitx]*gitx.ObjectReader)
	defer func() {
		for _, reader := range readers {
			_ = reader.Close()
		}
	}()
	for _, item := range entries {
		if item.entry.Type == EntrySymlink {
			continue
		}
		reader := readers[item.store]
		if reader == nil {
			var err error
			reader, err = gitx.OpenObjectReader(ctx, item.store)
			if err != nil {
				return err
			}
			readers[item.store] = reader
		}
		if err := stageOneFile(request, reader, item.entry, item.oid); err != nil {
			return err
		}
	}
	for store, reader := range readers {
		if err := reader.Close(); err != nil {
			return fmt.Errorf("execution: closing output reader for %s: %w", store.Dir, err)
		}
		delete(readers, store)
	}
	if err := stageSymlinks(request); err != nil {
		return err
	}
	return replaceOutputRoots(ctx, request)
}

// stageOutputs assembles the set in its staging folder through an object
// reader of its own, which has to end cleanly.
func stageOutputs(ctx context.Context, request InstallRequest) error {
	objects, err := resolveOutputObjects(ctx, request)
	if err != nil {
		return err
	}
	reader, err := gitx.OpenObjectReader(ctx, request.Git)
	if err != nil {
		return fmt.Errorf("execution: reading the build outputs to install: %w", err)
	}
	defer func() { _ = reader.Close() }()
	request.Objects = objects
	if err := stageOutputsFrom(request, reader); err != nil {
		return err
	}
	if err := reader.Close(); err != nil {
		return fmt.Errorf("execution: reading the build outputs to install: %w", err)
	}
	return nil
}

// stageOutputsFrom writes every entry of the set, whose Objects are known,
// into the staging folder, files first and links last.
//
// Links last because a link is the one entry that can make a path mean
// something other than itself: creating them after every file exists means no
// file was ever written through one.
//
// The caller owns the reader and must see it end cleanly before anything
// staged from it is moved.
func stageOutputsFrom(request InstallRequest, reader *gitx.ObjectReader) error {
	if err := os.MkdirAll(request.Staging, stagingFolderMode); err != nil {
		return fmt.Errorf("execution: preparing the staging folder %s: %w", request.Staging, err)
	}
	if err := stageDeclaredRoots(request); err != nil {
		return err
	}
	for index, entry := range request.Manifest.Entries {
		if entry.Type == EntrySymlink {
			continue
		}
		if err := stageOneFile(request, reader, entry, request.Objects[index]); err != nil {
			return err
		}
	}
	return stageSymlinks(request)
}

// resolveOutputObjects is which object each entry of the set is, aligned with
// the manifest's entries and read off the tree rather than off the manifest.
//
// Off the tree on purpose. The tree is what validation compared the manifest
// against, so the bytes installed under a name are the bytes that name was
// checked for; a manifest naming its own object ids would be a manifest that
// decides what it is a description of. The ids validation read off that tree
// are those ids already, and the tree is immutable, so they are used as given.
func resolveOutputObjects(ctx context.Context, request InstallRequest) ([]string, error) {
	if request.Objects != nil && len(request.Objects) == len(request.Manifest.Entries) {
		return request.Objects, nil
	}
	return readOutputObjects(ctx, request)
}

// readOutputObjects lists the set's tree for the object of each entry. The
// listing streams and the map is bounded by the file ceiling the set has
// already been held to. A listing the run's cancellation ended says nothing
// about the set, so it is not refused as one with missing bytes.
func readOutputObjects(ctx context.Context, request InstallRequest) ([]string, error) {
	named := make(map[string]string, len(request.Manifest.Entries))
	plumbing := gitx.NewPlumbing(request.Git)
	plumbing.ListTree(ctx, request.Manifest.OutputTree, func(entry gitx.TreeEntry) error {
		named[entry.Name] = entry.OID
		return nil
	})
	if err := plumbing.Err(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf(outputListingCancelledErrorFormat, ctx.Err())
		}
		return nil, refuseOutputs(ReasonBytesMissing)
	}
	return alignOutputObjects(request.Manifest, named), nil
}

// alignOutputObjects orders the objects of a tree as the manifest's entries
// are, with an empty one for an entry the tree does not hold.
func alignOutputObjects(manifest *OutputManifest, named map[string]string) []string {
	objects := make([]string, len(manifest.Entries))
	for index, entry := range manifest.Entries {
		objects[index] = named[entry.Path]
	}
	return objects
}

// stageDeclaredRoots creates the folder of every declared root the entries do
// not name themselves.
//
// A build that produced an empty `dist` has a root with no entry under it, and
// the transfer still has to replace whatever the consumer had there: without
// this, an empty output set would leave a stale folder in place and the
// consumer would build against the previous run's bytes.
func stageDeclaredRoots(request InstallRequest) error {
	named := findNamedRoots(request.Manifest)
	for _, root := range request.Manifest.Roots {
		if named[root] {
			continue
		}
		if err := os.MkdirAll(filepath.Join(request.Staging, filepath.FromSlash(root)), 0o755); err != nil {
			return fmt.Errorf("execution: preparing the staged root %s: %w", root, err)
		}
	}
	return nil
}

// findNamedRoots marks which declared roots an entry of the set names itself,
// keyed by root so that it costs the roots rather than the entries.
func findNamedRoots(manifest *OutputManifest) map[string]bool {
	named := make(map[string]bool, len(manifest.Roots))
	for _, root := range manifest.Roots {
		named[root] = false
	}
	for _, entry := range manifest.Entries {
		if _, isRoot := named[entry.Path]; isRoot {
			named[entry.Path] = true
		}
	}
	return named
}

// stageOneFile streams one blob onto disk, hashing as it goes, and refuses the
// whole set the moment what arrived is not what the manifest promised.
func stageOneFile(request InstallRequest, reader *gitx.ObjectReader, entry ManifestEntry, oid string) error {
	if oid == "" {
		return refuseOutputs(ReasonBytesMissing)
	}
	path, err := resolveStagedPath(request.Staging, entry.Path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("execution: preparing the folder of a staged build artifact: %w", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, resolveEntryMode(entry.Mode))
	if err != nil {
		return fmt.Errorf("execution: writing a staged build artifact: %w", err)
	}
	hash := sha256.New()
	_, readErr := reader.ReadBlob(oid, io.MultiWriter(file, hash), entry.Size)
	if err := file.Close(); err != nil {
		return fmt.Errorf("execution: closing a staged build artifact: %w", err)
	}
	if readErr != nil {
		return describeReadFailure(readErr)
	}
	if hex.EncodeToString(hash.Sum(nil)) != entry.SHA256 {
		return refuseOutputs(ReasonContentDigest)
	}
	return nil
}

// stageSymlinks creates the set's links, after every file of it exists.
func stageSymlinks(request InstallRequest) error {
	for _, entry := range request.Manifest.Entries {
		if entry.Type != EntrySymlink {
			continue
		}
		path, err := resolveStagedPath(request.Staging, entry.Path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return fmt.Errorf("execution: preparing the folder of a staged build artifact: %w", err)
		}
		if err := os.Symlink(filepath.FromSlash(entry.Target), path); err != nil {
			return fmt.Errorf("execution: writing a staged build artifact link: %w", err)
		}
	}
	return nil
}

// resolveStagedPath is where one manifest path lands inside the staging
// folder, proving on the way that nothing between the two is a link.
//
// The proof is the point. Every folder under the staging root is created by
// this file and every path was held to the rules before it got here, so the
// walk should find directories and nothing else; a component that is a link,
// or a file where a folder has to be, is a set that would write outside the
// folder it is being assembled in, and it is refused rather than followed.
func resolveStagedPath(staging, carried string) (string, error) {
	walked := staging
	components := strings.Split(carried, "/")
	for _, component := range components[:len(components)-1] {
		walked = filepath.Join(walked, component)
		info, err := os.Lstat(walked)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("execution: inspecting a staged folder: %w", err)
		}
		if !info.IsDir() {
			return "", refuseOutputs(ReasonStagedComponent)
		}
	}
	return filepath.Join(walked, components[len(components)-1]), nil
}

// resolveEntryMode is the file mode one entry is written with. The manifest
// carries the two modes an output may have and nothing else, so the executable
// bit is the whole decision.
func resolveEntryMode(mode string) os.FileMode {
	if mode == EntryModeExecutable {
		return 0o755
	}
	return 0o644
}

// describeReadFailure turns a failed object read into the refusal it is: bytes
// that are not there, or a length that is not what was promised. Both fail the
// prerequisite rather than the process.
func describeReadFailure(err error) error {
	if errors.Is(err, gitx.ErrObjectMissing) {
		return refuseOutputs(ReasonBytesMissing)
	}
	if errors.Is(err, gitx.ErrTransportLimit) {
		return refuseOutputs(ReasonTreeSize)
	}
	return fmt.Errorf("execution: reading a build output to install: %w", err)
}

// replaceOutputRoots moves each staged root into place, putting back what was
// there if the move fails.
//
// The old folder is renamed aside rather than deleted first, because deleting
// it first would leave a consumer with nothing at all should the second rename
// fail; and it is removed after the new one is in place rather than left, so
// the checkout a build sees holds one copy of its inputs.
//
// The moves and their rollback are one turn at the checkout. Removing what
// they set aside is not part of it: the names are this install's alone, and a
// root can hold gigabytes another install would wait for.
func replaceOutputRoots(ctx context.Context, request InstallRequest) error {
	var asides []string
	err := request.turn.run(ctx, request, func() error {
		var err error
		asides, err = moveOutputRoots(request)
		return err
	})
	removeAsides(request, asides)
	if err != nil {
		return err
	}
	if outputLog := executionLogger(request.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug("outputs installed",
			logger.Str("package", request.Manifest.Package),
			logger.Int("files", request.Manifest.Files),
			logger.Int64("bytes", request.Manifest.Bytes),
			logger.Int("roots", len(request.Manifest.Roots)))
	}
	return nil
}

// removeAsides removes what an install moved aside, after its turn: the
// output it replaced, or its own output that a rollback took back.
func removeAsides(request InstallRequest, asides []string) {
	for _, aside := range asides {
		if err := os.RemoveAll(aside); err != nil {
			if outputLog := executionLogger(request.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
				outputLog.Warn("an output moved aside by an install was not removed",
					logger.Err(err),
					logger.Str("code", CodeTransportRetained),
					logger.Str("category", CategoryTransportCleanup))
			}
		}
	}
}

// moveOutputRoots replaces every declared root, or none of them, and answers
// what it left aside for the caller to remove, after a failure as well.
func moveOutputRoots(request InstallRequest) ([]string, error) {
	replaced := make([]replacedOutput, 0, len(request.Manifest.Roots))
	for _, root := range request.Manifest.Roots {
		moved, err := replaceOneRoot(request, root)
		if err != nil {
			return restoreReplacedOutputs(request, replaced), err
		}
		replaced = append(replaced, moved)
	}
	return collectAsides(replaced), nil
}

// replacedOutput is one root or merged file an install has put in place:
// where it went, and where what it replaced was set aside, empty when the
// path held nothing.
type replacedOutput struct {
	destination string
	aside       string
}

func collectAsides(replaced []replacedOutput) []string {
	asides := make([]string, 0, len(replaced))
	for _, moved := range replaced {
		if moved.aside != "" {
			asides = append(asides, moved.aside)
		}
	}
	return asides
}

// replaceOneRoot puts one staged root where the consuming package reads it.
func replaceOneRoot(request InstallRequest, root string) (replacedOutput, error) {
	staged := filepath.Join(request.Staging, filepath.FromSlash(root))
	destination, err := resolveInstallDestination(request.Dir, root)
	if err != nil {
		return replacedOutput{}, err
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return replacedOutput{}, fmt.Errorf("execution: preparing the folder of the build output root %s: %w", root, err)
	}
	aside, err := moveRootAside(request, destination)
	if err != nil {
		return replacedOutput{}, err
	}
	if err := request.move(staged, destination); err != nil {
		restoreRootAside(request, destination, aside)
		return replacedOutput{}, &stagedRenameError{
			err: fmt.Errorf("execution: installing the build artifact root %s: %w", root, err)}
	}
	return replacedOutput{destination: destination, aside: aside}, nil
}

// resolveInstallDestination refuses parent links and files before MkdirAll can
// follow them outside the package checkout. The root itself may be replaced.
func resolveInstallDestination(dir, root string) (string, error) {
	walked := dir
	components := strings.Split(root, "/")
	for _, component := range components[:len(components)-1] {
		walked = filepath.Join(walked, component)
		info, err := os.Lstat(walked)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("execution: inspecting the folder of the build output root %s: %w", root, err)
		}
		if !info.IsDir() {
			return "", refuseOutputs(ReasonDestinationComponent)
		}
	}
	return filepath.Join(walked, components[len(components)-1]), nil
}

// restoreReplacedOutputs undoes an install that could not finish, newest
// first, and answers where it moved what the install had put in place. It
// renames and removes nothing, because it runs inside the install's turn.
func restoreReplacedOutputs(request InstallRequest, replaced []replacedOutput) []string {
	takenBack := make([]string, 0, len(replaced))
	for index := len(replaced) - 1; index >= 0; index-- {
		moved := replaced[index]
		installed := formatAsidePath(moved.destination)
		if err := request.move(moved.destination, installed); err != nil {
			if outputLog := executionLogger(request.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
				outputLog.Warn("an installed output was not taken back",
					logger.Err(err),
					logger.Str("code", CodeTransportRetained),
					logger.Str("category", CategoryTransportCleanup))
			}
			continue
		}
		takenBack = append(takenBack, installed)
		restoreRootAside(request, moved.destination, moved.aside)
	}
	return takenBack
}

// formatAsidePath is a name beside destination that no other install uses.
func formatAsidePath(destination string) string {
	return destination + asidePrefix + formatRandomHex(8)
}

// moveRootAside renames whatever is at the destination out of the way and
// answers where it went, or the empty string when there was nothing there.
func moveRootAside(request InstallRequest, destination string) (string, error) {
	if _, err := os.Lstat(destination); os.IsNotExist(err) {
		return "", nil
	} else if err != nil {
		return "", fmt.Errorf("execution: inspecting the build output root %s: %w", destination, err)
	}
	aside := formatAsidePath(destination)
	if err := request.move(destination, aside); err != nil {
		return "", fmt.Errorf("execution: moving the previous build artifact root aside: %w", err)
	}
	return aside, nil
}

// restoreRootAside puts back the folder that was moved out of the way, so that
// a failed install leaves the destination as it found it.
func restoreRootAside(request InstallRequest, destination, aside string) {
	if aside == "" {
		return
	}
	if err := request.move(aside, destination); err != nil {
		if outputLog := executionLogger(request.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
			outputLog.Warn("the previous build output root was not put back",
				logger.Err(err),
				logger.Str("code", CodeTransportRetained),
				logger.Str("category", CategoryTransportCleanup))
		}
	}
}

// MergeInstallOutputs materializes one verified output set and merges it into
// the destination file by file (CCME §28.10).
//
// It is a sweep's installation, beside the replacing one a build output
// travels through, and the difference is the whole point: every task of one
// sweep writes into the same root, ten packages' profiles into one
// `coverage/`, so a set replaces the files of its own paths and leaves every
// other file of the root as it was. The set is still installed all or
// nothing. Every file is staged and verified first, exactly as InstallOutputs
// stages them, so a set that fails verification has written nothing anybody
// can see; then each file is moved into place with the file it replaces set
// aside, and a move that fails puts every file already moved back.
func MergeInstallOutputs(ctx context.Context, request InstallRequest) error {
	if err := os.RemoveAll(request.Staging); err != nil {
		return fmt.Errorf("execution: clearing the staging folder %s: %w", request.Staging, err)
	}
	defer func() {
		if err := os.RemoveAll(request.Staging); err != nil {
			if outputLog := executionLogger(request.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
				outputLog.Warn("a staging folder was not removed",
					logger.Err(err),
					logger.Str("code", CodeTransportRetained),
					logger.Str("category", CategoryTransportCleanup))
			}
		}
	}()
	if err := stageOutputs(ctx, request); err != nil {
		return err
	}
	return mergeStagedEntries(ctx, request)
}

// mergeStagedEntries moves every staged entry to its destination, and puts
// everything back when one of them cannot be moved.
func mergeStagedEntries(ctx context.Context, request InstallRequest) error {
	var asides []string
	err := request.turn.run(ctx, request, func() error {
		var err error
		asides, err = moveStagedEntries(request)
		return err
	})
	removeAsides(request, asides)
	if err != nil {
		return err
	}
	if outputLog := executionLogger(request.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug("artifacts merged",
			logger.Str("package", request.Manifest.Package),
			logger.Int("files", request.Manifest.Files),
			logger.Int64("bytes", request.Manifest.Bytes))
	}
	return nil
}

// moveStagedEntries moves every staged entry into place, or none of them, and
// answers what it left aside, as moveOutputRoots does.
func moveStagedEntries(request InstallRequest) ([]string, error) {
	merged := make([]replacedOutput, 0, len(request.Manifest.Entries))
	for _, entry := range request.Manifest.Entries {
		moved, err := mergeOneEntry(request, entry)
		if err != nil {
			return restoreReplacedOutputs(request, merged), err
		}
		merged = append(merged, moved)
	}
	return collectAsides(merged), nil
}

// mergeOneEntry puts one staged file where the manifest says it belongs,
// setting aside the file it replaces.
func mergeOneEntry(request InstallRequest, entry ManifestEntry) (replacedOutput, error) {
	destination, err := resolveMergeDestination(request.Dir, entry.Path)
	if err != nil {
		return replacedOutput{}, err
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return replacedOutput{}, fmt.Errorf("execution: preparing the folder of a merged output: %w", err)
	}
	aside, err := moveRootAside(request, destination)
	if err != nil {
		return replacedOutput{}, err
	}
	staged := filepath.Join(request.Staging, filepath.FromSlash(entry.Path))
	if err := request.move(staged, destination); err != nil {
		restoreRootAside(request, destination, aside)
		return replacedOutput{}, &stagedRenameError{
			err: fmt.Errorf("execution: moving a merged output into place: %w", err)}
	}
	return replacedOutput{destination: destination, aside: aside}, nil
}

// resolveMergeDestination is where one manifest path lands in the checkout a
// set is merged into, proving on the way that writing it there writes that
// path and nothing else.
//
// A merge writes into folders somebody else owns, which the replacing install
// never does: it renames a whole root and never looks inside the one it
// replaces. So every folder on the way that already exists has to be a real
// folder, because writing through a link would write wherever the link
// points; and the path itself must not be a folder, because a file cannot
// replace one without deleting what it holds.
func resolveMergeDestination(dir, carried string) (string, error) {
	walked := dir
	components := strings.Split(carried, "/")
	for _, component := range components[:len(components)-1] {
		walked = filepath.Join(walked, component)
		info, err := os.Lstat(walked)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("execution: inspecting the folder of a merged output: %w", err)
		}
		if !info.IsDir() {
			return "", refuseOutputs(ReasonDestinationComponent)
		}
	}
	destination := filepath.Join(walked, components[len(components)-1])
	info, err := os.Lstat(destination)
	if err == nil && info.IsDir() {
		return "", refuseOutputs(ReasonDestinationComponent)
	}
	if err != nil && !os.IsNotExist(err) {
		return "", fmt.Errorf("execution: inspecting a merged output: %w", err)
	}
	return destination, nil
}
