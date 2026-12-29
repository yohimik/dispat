// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// Capturing a small output set without a git process. Most tasks write a
// handful of files, and staging them through a temporary index, listing the
// tree and reading every blob back costs six git processes per task. A set of
// at most smallOutputMaximumFiles regular files, smallOutputMaximumBytes in
// all, every name plain, is read once from disk, written as the blobs and
// trees git writes for it (gitx.WriteFileTree), listed from what was written
// and digested from the same bytes. Anything else, a link, a nested
// repository, a name git judges by its own rules, a set that is too large or
// a folder whose place in its repository is not the package path, is staged
// through git exactly as before, from nothing.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	// smallOutputMaximumFiles and smallOutputMaximumBytes bound the sets read
	// into memory; a larger set streams through git.
	smallOutputMaximumFiles = 256
	smallOutputMaximumBytes = 8 << 20

	smallOutputRootPath           = "."
	smallOutputGitMetadataName    = ".git"
	smallOutputExecutableBits     = 0o111
	smallOutputCapturedMessage    = "outputs captured in process"
	smallOutputLeftToGitMessage   = "outputs are captured by git processes"
	smallOutputFilesLogField      = "files"
	smallOutputTreeLogField       = "outputTree"
	smallOutputNotPlainReason     = "an entry is not a regular file"
	smallOutputUnreadableReason   = "an entry could not be read: "
	smallOutputTooLargeReason     = "the set is larger than is read into memory"
	smallOutputPlaceReason        = "the package folder's place in its repository is not its package path"
	smallOutputNoPresentRootCount = 0
)

// errSmallOutputLeftToGit is a set the in-process capture does not take.
var errSmallOutputLeftToGit = errors.New("execution: the output set is captured by git")

// smallOutputSet is the files of a set read from disk, with their total size.
type smallOutputSet struct {
	files []gitx.TreeFile
	bytes int64
}

// captureSmallOutputs captures the set in process when it is small and
// plain, and reports false, with nothing written, when git has to.
func captureSmallOutputs(ctx context.Context, request CaptureRequest, roots declaredRoots) (
	string, []ManifestEntry, OutputTotals, bool, error) {
	if request.Store == nil || len(roots.present) == smallOutputNoPresentRootCount {
		return "", nil, OutputTotals{}, false, nil
	}
	set, reason := readSmallOutputSet(request, roots.present)
	if reason != "" {
		if outputLog := executionLogger(request.Git.Log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
			outputLog.Trace(smallOutputLeftToGitMessage,
				logger.Str(ChoreographyReasonLogField, reason))
		}
		return "", nil, OutputTotals{}, false, nil
	}
	tree, listing, err := request.Store.WriteFileTree(ctx, set.files)
	if errors.Is(err, gitx.ErrFileTreeLeftToGit) {
		if outputLog := executionLogger(request.Git.Log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
			outputLog.Trace(smallOutputLeftToGitMessage,
				logger.Err(err))
		}
		return "", nil, OutputTotals{}, false, nil
	}
	if err != nil {
		return "", nil, OutputTotals{}, false, err
	}
	collector := newCapturedEntryCollector(roots.declared, request.Limits)
	for _, entry := range listing {
		if err := collector.visit(entry); err != nil {
			return "", nil, OutputTotals{}, false, err
		}
	}
	digests := make(map[string]string, len(set.files))
	for _, file := range set.files {
		sum := sha256.Sum256(file.Content)
		digests[file.Path] = hex.EncodeToString(sum[:])
	}
	captured := collector.finish()
	entries := make([]ManifestEntry, 0, len(captured))
	for _, one := range captured {
		one.entry.SHA256 = digests[one.entry.Path]
		entries = append(entries, one.entry)
	}
	if outputLog := executionLogger(request.Git.Log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
		outputLog.Trace(smallOutputCapturedMessage,
			logger.Int(smallOutputFilesLogField, len(entries)),
			logger.Str(smallOutputTreeLogField, tree))
	}
	return tree, entries, collector.totals, true, nil
}

// readSmallOutputSet reads every file under the present roots, or answers why
// the set is left to git.
func readSmallOutputSet(request CaptureRequest, present []string) (smallOutputSet, string) {
	if !isPackageFolderAtItsPath(request) {
		return smallOutputSet{}, smallOutputPlaceReason
	}
	set := smallOutputSet{}
	for _, root := range present {
		if err := set.read(request.Dir, root); err != nil {
			switch {
			case errors.Is(err, errSmallOutputTooLarge):
				return smallOutputSet{}, smallOutputTooLargeReason
			case errors.Is(err, errSmallOutputLeftToGit):
				return smallOutputSet{}, smallOutputNotPlainReason
			}
			return smallOutputSet{}, smallOutputUnreadableReason + err.Error()
		}
	}
	return set, ""
}

var errSmallOutputTooLarge = errors.New("execution: the output set is too large to read into memory")

// read adds one entry and everything below it. name is slash-separated and
// relative to dir.
func (s *smallOutputSet) read(dir, name string) error {
	file := filepath.Join(dir, filepath.FromSlash(name))
	info, err := os.Lstat(file)
	if err != nil {
		return err
	}
	switch {
	case info.Mode().IsRegular():
		if len(s.files) >= smallOutputMaximumFiles || s.bytes+info.Size() > smallOutputMaximumBytes {
			return errSmallOutputTooLarge
		}
		content, err := readSmallOutputFile(file, smallOutputMaximumBytes-s.bytes)
		if err != nil {
			return err
		}
		s.bytes += int64(len(content))
		s.files = append(s.files, gitx.TreeFile{Path: name, Content: content,
			IsExecutable: info.Mode()&smallOutputExecutableBits != 0})
		return nil
	case info.IsDir():
		entries, err := os.ReadDir(file)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.Name() == smallOutputGitMetadataName {
				// A nested repository, which git records as a gitlink.
				return errSmallOutputLeftToGit
			}
		}
		for _, entry := range entries {
			if err := s.read(dir, path.Join(name, entry.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	return errSmallOutputLeftToGit
}

// readSmallOutputFile reads one file, refusing one that grew past what is
// left of the set's budget since it was looked at.
func readSmallOutputFile(file string, remaining int64) ([]byte, error) {
	handle, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer handle.Close()
	content, err := io.ReadAll(io.LimitReader(handle, remaining+1))
	if err != nil {
		return nil, err
	}
	if int64(len(content)) > remaining {
		return nil, errSmallOutputTooLarge
	}
	return content, nil
}

// isPackageFolderAtItsPath reports whether the package folder sits at the
// package path below the repository's working tree, links resolved, as the
// prefix git would answer for it. Only then is the tree of the folder's own
// files the sub-tree the git capture narrows the repository's tree to.
func isPackageFolderAtItsPath(request CaptureRequest) bool {
	if _, err := os.Lstat(filepath.Join(request.Git.Dir, smallOutputGitMetadataName)); err != nil {
		return false
	}
	top, err := filepath.EvalSymlinks(request.Git.Dir)
	if err != nil {
		return false
	}
	folder, err := filepath.EvalSymlinks(request.Dir)
	if err != nil {
		return false
	}
	relative, err := filepath.Rel(top, folder)
	if err != nil {
		return false
	}
	want := path.Clean(request.PackagePath)
	if request.PackagePath == "" {
		want = smallOutputRootPath
	}
	return filepath.ToSlash(relative) == want
}
