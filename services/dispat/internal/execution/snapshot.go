// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// The prepared input state one dispatched task is built from (CCME §28.3).
//
// A worker never reads the orchestrator's working tree, and it never plans:
// what it receives is an exact object id, and the files it builds are the
// files that object holds. Preparing that object is this file's whole job, and
// it has one hard constraint: the repository being released must come out of
// it untouched. Its index, its HEAD, its branches and its working tree are
// what the rest of the run depends on, so the capture goes through a copy of
// the index and writes nothing else.
//
// The copy is a copy rather than an empty index because an index carries the
// stat information git uses to decide what it has to rehash. Starting from
// nothing would re-read every file of the repository on every dispatch;
// starting from the real index re-reads what actually changed.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/rs/zerolog"

	"github.com/yohimik/dispat/services/dispat/internal/fsx"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/kit/pkg/logger"
)

// Source is one repository a task's input closure needs: who it is in the run,
// where its checkout sits relative to the task folder, which working tree the
// state is captured from, and the planned head that state descends from.
//
// The planned head is carried rather than resolved here because it is the plan
// input the digest was taken over (§28.3): a snapshot parented on anything
// else would describe a run nobody computed.
type Source struct {
	// Name is the repository's stable identity in the run, empty for a single
	// history that has no other name for itself.
	Name string
	// Path is where this repository's checkout sits relative to the task
	// folder, "." for the root.
	Path string
	// Dir is the working tree the prepared state is captured from.
	Dir string
	// Head is the planned head the snapshot commit is parented on.
	Head string
}

// snapshots is the run's memory of what it has already captured.
//
// One entry per repository, keyed by the working tree it was captured from and
// holding the tree that came out and the commit it was wrapped in. A dispatch
// that finds the tree unchanged reuses the commit, which is what keeps a run
// of twenty packages from pushing twenty identical source commits.
type snapshots struct {
	mu       sync.Mutex
	captured map[string]capturedState
	// baselines is read and written under mu: the run's close removes it
	// while a claim on the return listener may still be capturing, and
	// areBaselinesClosed then refuses every later capture (closeBaselines).
	baselines          map[string]baselineIndex
	areBaselinesClosed bool
	cleanedRoots       map[string]bool
	preparedRoots      map[string]bool
	// consumed is the state one package's build was actually dispatched from,
	// by package name. It is remembered because a later step has to compare
	// against it: what a publication may be authorized against is what the
	// artefact was built from, and "the working tree as it was then" has no
	// other name once the tree has moved on.
	consumed map[string]string
	// clock orders every capture of this run against the registrations and
	// windows of the writers of package folders (see folder_writes.go), and
	// capturedAt is the reading of the first capture that produced each
	// commit.
	clock      uint64
	capturedAt map[string]uint64
	// indexPaths is where each repository keeps its index, by folder. Git is
	// asked once per repository because the answer does not move during a
	// run, and every capture runs under the exclusive guard, where one
	// process fewer is one wait fewer for every frame.
	indexPaths map[string]string
}

type baselineIndex struct {
	path  string
	tree  string
	close func()
	roots []string
	files map[string]sourceFileFingerprint
}

type sourceFileFingerprint struct {
	mode os.FileMode
	hash [32]byte
}

type packageRootState struct {
	name   string
	source Source
	roots  []string
	git    *gitx.LocalGitx
	log    zerolog.Logger
}

type baselineCapture struct {
	sources []Source
	roots   map[string][]string
	open    func(string) *gitx.LocalGitx
	log     zerolog.Logger
}

type stateTreeCapture struct {
	git          *gitx.LocalGitx
	index        string
	source       Source
	log          zerolog.Logger
	excluded     []string
	baselineTree string
	// kept are the paths whose entries come from earlier captures rather
	// than from the working tree; empty for an ordinary capture.
	kept []gitx.TreeKeep
}

// stateRequest is one capture of a repository's current state: its
// repository, its source and log, and the paths kept from earlier captures.
type stateRequest struct {
	git    *gitx.LocalGitx
	source Source
	log    zerolog.Logger
	kept   []gitx.TreeKeep
}

// scanOutputRootFiles records the original bytes under declared roots. A
// later preparation may force-capture only new or changed files, leaving an
// old ignored build product outside every task's pinned source snapshot.
func scanOutputRootFiles(repo string, roots []string) (map[string]sourceFileFingerprint, error) {
	files := make(map[string]sourceFileFingerprint)
	for _, root := range roots {
		absolute := filepath.Join(repo, filepath.FromSlash(root))
		if _, err := os.Lstat(absolute); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return nil, err
		}
		err := filepath.WalkDir(absolute, func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				return nil
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			var fingerprint sourceFileFingerprint
			fingerprint.mode = info.Mode()
			if info.Mode()&os.ModeSymlink != 0 {
				target, err := os.Readlink(path)
				if err != nil {
					return err
				}
				fingerprint.hash = sha256.Sum256([]byte(target))
			} else if info.Mode().IsRegular() {
				file, err := os.Open(path)
				if err != nil {
					return err
				}
				hash := sha256.New()
				_, copyErr := io.Copy(hash, file)
				closeErr := file.Close()
				if copyErr != nil {
					return copyErr
				}
				if closeErr != nil {
					return closeErr
				}
				copy(fingerprint.hash[:], hash.Sum(nil))
			} else {
				return fmt.Errorf("execution: unsupported output-root entry %s", path)
			}
			relative, err := filepath.Rel(repo, path)
			if err != nil {
				return err
			}
			files[filepath.ToSlash(relative)] = fingerprint
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("execution: fingerprinting declared root %s: %w", root, err)
		}
	}
	return files, nil
}

// capturedState is one repository's last capture: what its working state
// hashed to, and the commit that state is offered to workers as.
type capturedState struct {
	tree   string
	commit string
}

// newSnapshots opens an empty memory of captures.
func newSnapshots() *snapshots {
	return &snapshots{captured: map[string]capturedState{}, consumed: map[string]string{}, capturedAt: map[string]uint64{},
		indexPaths: map[string]string{}, baselines: map[string]baselineIndex{},
		cleanedRoots: map[string]bool{}, preparedRoots: map[string]bool{}}
}

// cleanPackageRoots restores one package's declared roots from the source
// pinned before dispatch. Ignored products from an earlier run are absent from
// that source, so an idempotent preparation that creates the same bytes is a
// new file the later refresh can admit. The caller holds the snapshot guard's
// exclusive side before the first preparing frame of this package.
func (s *snapshots) cleanPackageRoots(ctx context.Context, request packageRootState) error {
	packageName, source, packageRoots, git, log := request.name, request.source, request.roots, request.git, request.log
	if s.cleanedRoots[packageName] || len(packageRoots) == 0 {
		return nil
	}
	baseline, seeded, err := s.lookupBaseline(source.Dir)
	if err != nil {
		return err
	}
	if !seeded {
		return fmt.Errorf("execution: source baseline of %s was not captured before stage dispatch", source.Dir)
	}
	// Git reads a missing index as an empty one, and the roots would then be
	// restored to nothing: refuse before anything is removed, as
	// copyIndexOnce does for a capture.
	if _, err := os.Stat(baseline.path); err != nil {
		return fmt.Errorf(snapshotBaselineIndexMissingErrorFormat, baseline.path, packageName, err)
	}
	staging, err := os.MkdirTemp(git.Dir, ".dispat-clean-roots-")
	if err != nil {
		return fmt.Errorf("execution: staging clean roots of %s: %w", packageName, err)
	}
	defer func() { _ = os.RemoveAll(staging) }()
	pathspecs := make([]string, 0, len(packageRoots))
	for _, root := range packageRoots {
		clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(root)))
		if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || filepath.IsAbs(clean) {
			return fmt.Errorf("execution: invalid declared output root %q of %s", root, packageName)
		}
		if err := os.MkdirAll(filepath.Join(staging, filepath.FromSlash(clean)), 0o755); err != nil {
			return fmt.Errorf("execution: staging declared root %s of %s: %w", clean, packageName, err)
		}
		pathspecs = append(pathspecs, ":(literal)"+clean)
	}
	indexEnv := append(os.Environ(), "GIT_INDEX_FILE="+baseline.path)
	listed := exec.CommandContext(ctx, "git", append([]string{"-C", git.Dir, "ls-files", "--cached", "-z", "--"}, pathspecs...)...)
	listed.Env = indexEnv
	paths, err := listed.CombinedOutput()
	if err != nil {
		return fmt.Errorf("execution: listing pinned files of %s: %w: %s", packageName, err, paths)
	}
	if len(paths) > 0 {
		checked := exec.CommandContext(ctx, "git", "-C", git.Dir, "checkout-index", "--force",
			"--prefix="+staging+string(filepath.Separator), "-z", "--stdin")
		checked.Env = indexEnv
		checked.Stdin = bytes.NewReader(paths)
		if output, err := checked.CombinedOutput(); err != nil {
			return fmt.Errorf("execution: restoring pinned roots of %s: %w: %s", packageName, err, output)
		}
	}
	cleanFiles, err := scanOutputRootFiles(staging, packageRoots)
	if err != nil {
		return fmt.Errorf("execution: inspecting pinned roots of %s: %w", packageName, err)
	}
	// No turn: the caller holds the guard's exclusive side, and every install
	// that takes a turn at this checkout holds the shared one.
	install := InstallRequest{Git: git, Manifest: &OutputManifest{Package: packageName, Roots: packageRoots},
		Dir: git.Dir, Staging: staging, Log: log}
	if err := replaceOutputRoots(ctx, install); err != nil {
		return fmt.Errorf("execution: restoring declared roots of %s: %w", packageName, err)
	}
	for path := range baseline.files {
		for _, root := range packageRoots {
			clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(root)))
			if path == clean || strings.HasPrefix(path, clean+"/") {
				delete(baseline.files, path)
				break
			}
		}
	}
	for path, fingerprint := range cleanFiles {
		baseline.files[path] = fingerprint
	}
	if err := s.storeBaseline(source.Dir, baseline); err != nil {
		return err
	}
	s.cleanedRoots[packageName] = true
	return nil
}

// refreshPackageRoots admits preparation writes beneath this package's roots
// exactly once, before any of its output-producing stages can start. Roots of
// other packages stay at their original baseline even if their outputs are
// already installed in the shared checkout.
func (s *snapshots) refreshPackageRoots(ctx context.Context, request packageRootState) error {
	packageName, source, packageRoots, git, log := request.name, request.source, request.roots, request.git, request.log
	if s.preparedRoots[packageName] || len(packageRoots) == 0 {
		return nil
	}
	baseline, seeded, err := s.lookupBaseline(source.Dir)
	if err != nil {
		return err
	}
	if !seeded {
		return fmt.Errorf("execution: source baseline of %s was not captured before stage dispatch", source.Dir)
	}
	own := make(map[string]bool, len(packageRoots))
	for _, root := range packageRoots {
		own[root] = true
	}
	var other []string
	for _, root := range baseline.roots {
		if !own[root] {
			other = append(other, root)
		}
	}
	index, closeIndex, err := copyRepositoryIndex(git, baseline.path)
	if err != nil {
		return err
	}
	defer closeIndex()
	var tree string
	err = withSnapshotWrite(ctx, git, func() error {
		var captureErr error
		tree, captureErr = writeStateTree(ctx, stateTreeCapture{git: git, index: index, source: source,
			log: log, excluded: other, baselineTree: baseline.tree})
		if captureErr != nil {
			return captureErr
		}
		current, scanErr := scanOutputRootFiles(git.Dir, packageRoots)
		if scanErr != nil {
			return scanErr
		}
		var changed []string
		for path, fingerprint := range current {
			if baseline.files[path] != fingerprint {
				changed = append(changed, path)
			}
		}
		sort.Strings(changed)
		if len(changed) > 0 {
			plumbing := gitx.NewPlumbing(git)
			tree = plumbing.WriteTreeFromPaths(ctx, git.Dir, index, changed, true)
			if err := plumbing.Err(); err != nil {
				return fmt.Errorf("execution: capturing prepared declared roots of %s: %w", packageName, err)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	updated, err := os.Open(index)
	if err != nil {
		return fmt.Errorf("execution: reading prepared source index: %w", err)
	}
	defer func() { _ = updated.Close() }()
	stored, err := os.OpenFile(baseline.path, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return fmt.Errorf("execution: updating source baseline index: %w", err)
	}
	if _, err = io.Copy(stored, updated); err != nil {
		_ = stored.Close()
		return fmt.Errorf("execution: updating source baseline index: %w", err)
	}
	if err = stored.Close(); err != nil {
		return fmt.Errorf("execution: closing source baseline index: %w", err)
	}
	baseline.tree = tree
	if err := s.storeBaseline(source.Dir, baseline); err != nil {
		return err
	}
	s.preparedRoots[packageName] = true
	return nil
}

// captureBaselines freezes each repository's source state before any stage
// can admit output bytes into the shared checkout. Later captures stage native
// source and release-file changes around these original output-root entries.
func (s *snapshots) captureBaselines(ctx context.Context, request baselineCapture) error {
	sources, roots, open, log := request.sources, request.roots, request.open, request.log
	for _, source := range sources {
		_, known, err := s.lookupBaseline(source.Dir)
		if err != nil {
			return err
		}
		if known {
			continue
		}
		git := open(source.Dir)
		real, err := s.resolveIndexPath(ctx, git)
		if err != nil {
			return err
		}
		index, closeIndex, err := copyRepositoryIndex(git, real)
		if err != nil {
			return err
		}
		var tree string
		var files map[string]sourceFileFingerprint
		err = withSnapshotWrite(ctx, git, func() error {
			var captureErr error
			tree, captureErr = writeStateTree(ctx, stateTreeCapture{git: git, index: index, source: source, log: log})
			if captureErr != nil {
				return captureErr
			}
			files, captureErr = scanOutputRootFiles(source.Dir, roots[source.Dir])
			return captureErr
		})
		if err != nil {
			closeIndex()
			return err
		}
		if err := s.storeBaseline(source.Dir, baselineIndex{path: index, tree: tree,
			close: closeIndex, roots: roots[source.Dir], files: files}); err != nil {
			closeIndex()
			return err
		}
	}
	return nil
}

// lookupBaseline is one repository's baseline, and an error once the run's
// baselines are closed.
func (s *snapshots) lookupBaseline(dir string) (baselineIndex, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.areBaselinesClosed {
		return baselineIndex{}, false, fmt.Errorf(snapshotBaselinesClosedErrorFormat, dir)
	}
	baseline, found := s.baselines[dir]
	return baseline, found, nil
}

// storeBaseline records one repository's baseline, unless the run's
// baselines are closed: a capture that ends after the close records nothing.
func (s *snapshots) storeBaseline(dir string, baseline baselineIndex) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.areBaselinesClosed {
		return fmt.Errorf(snapshotBaselinesClosedErrorFormat, dir)
	}
	s.baselines[dir] = baseline
	return nil
}

// closeBaselines removes the run's baseline indexes and refuses every later
// capture. A capture still running when it is called completes correctly
// on the index copy it already took; one that has not copied its index yet
// is refused, by its lookup or by the index being gone. The indexes are
// removed outside the lock, since each removal touches the file system.
func (s *snapshots) closeBaselines() {
	s.mu.Lock()
	closed := s.baselines
	s.baselines = map[string]baselineIndex{}
	s.areBaselinesClosed = true
	s.mu.Unlock()
	for _, baseline := range closed {
		baseline.close()
	}
}

// PreparedSnapshot is the input state one package's build consumed, and the
// empty string for a package this run built nowhere: a build the run placed on
// this machine read the working tree itself, and a package with no build task
// at all consumed nothing.
//
// It is exported because the comparison it is for is not this package's to
// make. What counts as a relevant change to a package's inputs is the
// workspace's question (which folders, which providers, which records are
// excluded), and answering it here would put a second description of the
// release graph inside the transport.
func (c *Coordinator) PreparedSnapshot(packageName string) string {
	if c.snapshots == nil {
		return ""
	}
	c.snapshots.mu.Lock()
	defer c.snapshots.mu.Unlock()
	return c.snapshots.consumed[packageName]
}

// capture prepares one repository's current working state as a commit whose
// parent is the planned head, and answers its object id.
//
// Everything it writes is an object; nothing it writes is a ref, and nothing
// it touches belongs to the repository. The temporary index is removed on
// every path, including the ones that fail, because an index left behind in a
// temporary folder is a copy of somebody's working state.
func (s *snapshots) capture(ctx context.Context, git *gitx.LocalGitx, source Source, log zerolog.Logger) (string, error) {
	return s.captureState(ctx, stateRequest{git: git, source: source, log: log})
}

// captureState is capture for one request: it hashes the repository's
// current working state, with the paths of request.kept taken from earlier
// captures, reuses the commit of an unchanged one, and reads the run's clock
// for the capture.
func (s *snapshots) captureState(ctx context.Context, request stateRequest) (string, error) {
	git, source, log := request.git, request.source, request.log
	baseline, isSeeded, err := s.lookupBaseline(source.Dir)
	if err != nil {
		return "", err
	}
	indexSource := baseline.path
	if !isSeeded {
		var err error
		indexSource, err = s.resolveIndexPath(ctx, git)
		if err != nil {
			return "", err
		}
	}
	index, done, err := copyRepositoryIndex(git, indexSource)
	if err != nil {
		return "", err
	}
	defer done()
	var tree string
	err = withSnapshotWrite(ctx, git, func() error {
		var captureErr error
		tree, captureErr = writeStateTree(ctx, stateTreeCapture{git: git, index: index, source: source,
			log: log, excluded: baseline.roots, baselineTree: baseline.tree, kept: request.kept})
		return captureErr
	})
	if err != nil {
		return "", err
	}
	plumbing := gitx.NewPlumbing(git)
	if commit, isUnchanged := s.reuse(source.Dir, tree); isUnchanged {
		s.observeCapture(commit)
		if outputLog := executionLogger(log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(snapshotStateReusedMessage,
				logger.Str(snapshotRepositoryLogField, source.Name),
				logger.Str(snapshotTreeLogField, tree),
				logger.Str(snapshotCommitLogField, commit))
		}
		return commit, nil
	}
	commit := plumbing.CommitTree(ctx, tree, []string{source.Head}, KindSnapshot)
	if err := plumbing.Err(); err != nil {
		return "", fmt.Errorf("execution: writing the input state of %s: %w", source.Dir, err)
	}
	s.remember(source.Dir, tree, commit)
	s.observeCapture(commit)
	if outputLog := executionLogger(log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(snapshotStatePreparedMessage,
			logger.Str(snapshotRepositoryLogField, source.Name),
			logger.Str(snapshotTreeLogField, tree),
			logger.Str(snapshotCommitLogField, commit),
			logger.Str(snapshotHeadLogField, source.Head))
	}
	return commit, nil
}

// priorCommit is a commit an earlier capture made of one repository, and the
// tree it holds. The zero value is no earlier capture.
type priorCommit struct {
	commit string
	tree   string
}

// baselineCommit is one repository whose baseline was just captured, and the
// commit an earlier capture made of it, if any.
type baselineCommit struct {
	git    *gitx.LocalGitx
	source Source
	prior  priorCommit
	log    zerolog.Logger
}

// commitBaseline answers the commit of one repository's baseline state and
// the tree it holds.
//
// The baseline's tree is the repository's working state hashed under the
// snapshot guard an instant ago, so it is a capture of its own: hashing the
// working state again would capture a later instant at the cost of two more
// processes. A baseline whose tree is the prior capture's keeps the prior
// commit instead of writing a second commit of the same tree.
func (s *snapshots) commitBaseline(ctx context.Context, request baselineCommit) (string, string, error) {
	git, source, prior, log := request.git, request.source, request.prior, request.log
	baseline, isCaptured, err := s.lookupBaseline(source.Dir)
	if err != nil {
		return snapshotNoCommit, snapshotNoCommit, err
	}
	if !isCaptured {
		return snapshotNoCommit, snapshotNoCommit, fmt.Errorf(snapshotBaselineMissingErrorFormat, source.Dir)
	}
	commit := prior.commit
	if commit == snapshotNoCommit || prior.tree != baseline.tree {
		plumbing := gitx.NewPlumbing(git)
		commit = plumbing.CommitTree(ctx, baseline.tree, []string{source.Head}, KindSnapshot)
		if err := plumbing.Err(); err != nil {
			return snapshotNoCommit, snapshotNoCommit, fmt.Errorf(snapshotStateWriteErrorFormat, source.Dir, err)
		}
		if outputLog := executionLogger(log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(snapshotStatePreparedMessage,
				logger.Str(snapshotRepositoryLogField, source.Name),
				logger.Str(snapshotTreeLogField, baseline.tree),
				logger.Str(snapshotCommitLogField, commit),
				logger.Str(snapshotHeadLogField, source.Head))
		}
	} else {
		if outputLog := executionLogger(log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(snapshotPriorStateKeptMessage,
				logger.Str(snapshotRepositoryLogField, source.Name),
				logger.Str(snapshotTreeLogField, baseline.tree),
				logger.Str(snapshotCommitLogField, commit))
		}
	}
	s.remember(source.Dir, baseline.tree, commit)
	s.observeCapture(commit)
	return commit, baseline.tree, nil
}

// adoptIndexPaths takes the index locations an earlier capture of the same
// repositories asked Git for: they do not move during a run.
func (s *snapshots) adoptIndexPaths(earlier *snapshots) {
	earlier.mu.Lock()
	paths := maps.Clone(earlier.indexPaths)
	earlier.mu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.Copy(s.indexPaths, paths)
}

const (
	snapshotBaselineMissingErrorFormat      = "execution: %s has no captured baseline"
	snapshotBaselineIndexMissingErrorFormat = "execution: the source baseline index %s of %s cannot be read, so its declared roots are left as they are: %w"
	snapshotBaselinesClosedErrorFormat      = "execution: the run's source baselines are closed, so %s cannot be captured"
	snapshotPriorStateKeptMessage           = "the input state is the one planning read: its commit is kept"
	snapshotStatePreparedMessage            = "input state prepared"
	snapshotStateReusedMessage              = "the prepared input state is unchanged and is reused"
	snapshotStateWriteErrorFormat           = "execution: writing the input state of %s: %w"
	snapshotRepositoryLogField              = "repository"
	snapshotTreeLogField                    = "tree"
	snapshotCommitLogField                  = "commit"
	snapshotHeadLogField                    = "head"
	snapshotNoCommit                        = ""
)

func withSnapshotWrite(ctx context.Context, git *gitx.LocalGitx, capture func() error) error {
	release, err := git.AcquireSnapshotWrite(ctx)
	if err != nil {
		return err
	}
	return errors.Join(capture(), release())
}

// writeStateTree hashes one repository's whole working state into a tree, and
// tries a second time when the first attempt raced somebody writing a file.
//
// Git can fail if a file disappears between its directory walk and read.
// Callers hold the per-worktree snapshot/write lock against dispat's atomic
// changelog temp files. The snapshot guard excludes native version and lock
// writes, but an uncoordinated build command can still move its own files.
//
// One retry, because the second attempt walks a tree from which the file is
// either present or absent rather than becoming one or the other. A capture
// that fails twice is reported: two instants in a row is a repository being
// written to continuously, which is a condition a person has to look at.
func writeStateTree(ctx context.Context, request stateTreeCapture) (string, error) {
	git, index, source := request.git, request.index, request.source
	log, excluded, baselineTree := request.log, request.excluded, request.baselineTree
	for attempt := 1; ; attempt++ {
		// The whole repository, from its root: tracked modifications, untracked
		// files git does not ignore, and the removals of files that are gone.
		// The pathspec is literal so a folder whose name holds a glob character
		// is the folder it is named, and nothing is forced, because what a
		// build output is has not been declared yet at this point in the run.
		plumbing := gitx.NewPlumbing(git)
		var tree string
		if len(request.kept) > 0 {
			tree = plumbing.WriteTreeKeepingPaths(ctx, git.Dir, index, resolveTreeKeeps(request))
		} else if len(excluded) > 0 {
			tree = plumbing.WriteTreeExceptPaths(ctx, git.Dir, index, baselineTree, excluded)
		} else {
			tree = plumbing.WriteTreeFromPaths(ctx, git.Dir, index, []string{"."}, false)
		}
		err := plumbing.Err()
		if err == nil {
			return tree, nil
		}
		if attempt > 1 || ctx.Err() != nil {
			return "", fmt.Errorf("execution: capturing the input state of %s: %w", source.Dir, err)
		}
		if outputLog := executionLogger(log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug("the input state could not be hashed and is captured again",
				logger.Err(err),
				logger.Str("repository", source.Name))
		}
	}
}

// resolveTreeKeeps is what a capture with kept paths takes from elsewhere:
// the declared output roots from the baseline, as an ordinary capture does,
// and then the kept paths, which win where they overlap a root.
func resolveTreeKeeps(request stateTreeCapture) []gitx.TreeKeep {
	keeps := make([]gitx.TreeKeep, 0, len(request.kept)+1)
	if len(request.excluded) > 0 {
		keeps = append(keeps, gitx.TreeKeep{Tree: request.baselineTree, Paths: request.excluded, IsWalked: true})
	}
	return append(keeps, request.kept...)
}

// reuse answers the commit a repository's unchanged state was last captured
// as.
func (s *snapshots) reuse(dir, tree string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, isCaptured := s.captured[dir]
	if !isCaptured || state.tree != tree {
		return "", false
	}
	return state.commit, true
}

// tick reads the run's clock once.
func (s *snapshots) tick() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clock++
	return s.clock
}

// observeCapture reads the clock for one capture that produced commit, and
// keeps the reading of the first such capture.
func (s *snapshots) observeCapture(commit string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clock++
	if s.capturedAt == nil {
		s.capturedAt = make(map[string]uint64)
	}
	if _, isKnown := s.capturedAt[commit]; !isKnown {
		s.capturedAt[commit] = s.clock
	}
}

// capturedSequence is the clock reading of the first capture that produced
// commit, and zero for one this run never produced.
func (s *snapshots) capturedSequence(commit string) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.capturedAt[commit]
}

// remember records what a repository's state was last captured as.
func (s *snapshots) remember(dir, tree, commit string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.captured[dir] = capturedState{tree: tree, commit: commit}
}

// resolveIndexPath is where one repository keeps its real index.
func (s *snapshots) resolveIndexPath(ctx context.Context, git *gitx.LocalGitx) (string, error) {
	s.mu.Lock()
	path, isKnown := s.indexPaths[git.Dir]
	s.mu.Unlock()
	if isKnown {
		return path, nil
	}
	path, err := git.IndexPath(ctx)
	if err != nil {
		return "", fmt.Errorf("execution: locating the index of %s: %w", git.Dir, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.indexPaths[git.Dir] = path
	return path, nil
}

// copyRepositoryIndex copies a repository's real index to a temporary file and
// answers its path together with the removal of it.
//
// A missing index is refused. Git treats a missing GIT_INDEX_FILE as empty,
// and the repository has a planned head, so it has committed files: a
// snapshot staged from no index would silently omit tracked files that are
// now ignored. Planning refuses a repository with no commits before any
// snapshot is taken. The removal is answered rather than deferred here so the
// caller holds it exactly as long as it uses the copy.
//
// The copy keeps the index's modification time. Git trusts an entry's cached
// stat only where the entry is older than the index file holding it; an entry
// as recent as the index is "racily clean" and its file is hashed again. A
// copy stamped with the time it was made would make every such entry look
// older than its index, so a file rewritten with the same size in the same
// timestamp as the index was written, such as a version edit from 1.0.0 to
// 1.0.1 right after the index was, would be captured with its old blob.
//
// The time is the one the copied bytes were written at: it is read from the
// open index before its bytes are, and read again after them. Git replaces
// its index by renaming a new file over it, which leaves an open one as it
// was, so the pair is the old index's whole; a writer that rewrites the file
// in place between the two readings changes its time, and the copy is taken
// again.
func copyRepositoryIndex(git *gitx.LocalGitx, real string) (string, func(), error) {
	folder, err := os.MkdirTemp("", "dispat-snapshot-index-")
	if err != nil {
		return "", nil, fmt.Errorf("execution: preparing a temporary index: %w", err)
	}
	path := filepath.Join(folder, "index")
	done := func() {
		if err := os.RemoveAll(folder); err != nil {
			// A copy of somebody's working state left in a temporary folder is
			// worth a line, and it is never worth failing a release over.
			if outputLog := executionLogger(git.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
				outputLog.Warn("a temporary index was not removed",
					logger.Err(err),
					logger.Str("code", CodeTransportRetained),
					logger.Str("category", CategoryTransportCleanup))
			}
		}
	}
	for attempt := 1; ; attempt++ {
		isChanged, err := copyIndexOnce(real, path, nil)
		if err != nil {
			done()
			return "", nil, err
		}
		if !isChanged {
			return path, done, nil
		}
		if attempt == indexCopyAttempts {
			done()
			return "", nil, fmt.Errorf("execution: the index %s changed while it was copied, %d times", real,
				indexCopyAttempts)
		}
	}
}

// indexCopyAttempts is how many times an index rewritten in place while it
// is copied is copied before the capture fails.
const indexCopyAttempts = 3

// copyIndexOnce streams the repository's index into the copy at path and
// gives the copy the index's time, read before the bytes, and reports the
// index changed where the time or size read after the bytes differs; the
// copy then holds no index's whole. between runs between the first reading
// and the bytes; it is nil but in tests. The index of a large repository is
// megabytes of packed entries, so it is copied rather than read into memory.
func copyIndexOnce(real, path string, between func()) (bool, error) {
	source, err := os.Open(real)
	if os.IsNotExist(err) {
		return false, fmt.Errorf("execution: the repository has a missing index %s: %w", real, os.ErrNotExist)
	}
	if err != nil {
		return false, fmt.Errorf("execution: reading the index %s: %w", real, err)
	}
	defer func() { _ = source.Close() }()
	before, err := source.Stat()
	if err != nil {
		return false, fmt.Errorf("execution: reading the index %s: %w", real, err)
	}
	if between != nil {
		between()
	}
	copied, err := os.Create(path)
	if err != nil {
		return false, fmt.Errorf("execution: preparing a temporary index: %w", err)
	}
	_, err = io.Copy(copied, source)
	if closeErr := copied.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return false, fmt.Errorf("execution: copying the index %s: %w", real, err)
	}
	after, err := source.Stat()
	if err != nil {
		return false, fmt.Errorf("execution: reading the index %s: %w", real, err)
	}
	if !after.ModTime().Equal(before.ModTime()) || after.Size() != before.Size() {
		return true, nil
	}
	if err := fsx.SetModificationTime(path, before.ModTime()); err != nil {
		return false, fmt.Errorf("execution: keeping the time of the index %s on its copy: %w", real, err)
	}
	return false, nil
}
