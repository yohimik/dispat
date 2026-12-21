//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
)

// gitInitProbeTarget is the target of the link a first `git init` makes, named t followed by six characters, to
// learn whether the file system has symbolic links; Git removes it at once (seen with git 2.34.1 on Linux).
const (
	gitInitProbeTarget  = "testing"
	gitInitProbePattern = `^t.{6}$`
)

var gitInitProbeName = regexp.MustCompile(gitInitProbePattern)

// gitInitFolders are the slot folders the host's own `git init` runs in: the mailbox of an assignment, a
// re-execution and a miner's rerun (git.go newMailbox, miner.go pick and rerun, juror.go reexecute). The task's
// container mounts only <slot>/source and <slot>/rerun/source (script/docker.go container), so a workload cannot
// write a link there.
var gitInitFolders = []string{".git", filepath.Join("rerun", ".git")}

// openScannedDirectory opens a folder to list during a scan; a test replaces it to remove a folder mid-walk.
var openScannedDirectory = func(root *os.Root, name string) (*os.File, error) { return root.Open(name) }

// isGitInitProbe reports the one link a scan passes over: Git's own core.symlinks probe, directly in a folder
// where the host runs `git init`, pointing at gitInitProbeTarget. Every other link fails the scan.
func isGitInitProbe(root *os.Root, path string, info fs.FileInfo) bool {
	if info.Mode()&fs.ModeSymlink == 0 || !gitInitProbeName.MatchString(info.Name()) || !slices.Contains(gitInitFolders, filepath.Dir(path)) {
		return false
	}
	target, err := root.Readlink(path)
	if errors.Is(err, fs.ErrNotExist) {
		// Removed since Lstat, as Git does at once: gone like a vanished file.
		return true
	}
	return err == nil && target == gitInitProbeTarget
}

func remainingStorage(ctx context.Context, dir string, limit int64) (int64, error) {
	entry, err := os.Lstat(dir)
	if err != nil {
		return 0, err
	}
	if !entry.IsDir() {
		return 0, errStoragePath
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	return scanStorage(ctx, root, ".", limit, 0)
}

// Stream directory entries in bounded batches. Charge at least one block per
// entry to bound empty files, and charge sparse files by their logical length.
func scanStorage(ctx context.Context, root *os.Root, path string, remaining int64, depth int) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if depth > maxPathDepth {
		return 0, errStoragePath
	}
	info, err := root.Lstat(path)
	// Git lock files may vanish between listing and inspecting their names.
	if errors.Is(err, os.ErrNotExist) && depth > 0 {
		return remaining, nil
	}
	if err != nil {
		return 0, err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		if isGitInitProbe(root, path, info) {
			return remaining, nil
		}
		return 0, errStoragePath
	}
	blocks := max(int64(1), 1+(info.Size()-1)/storageBlockBytes)
	if remaining/storageBlockBytes < blocks {
		return 0, errStorageLimit
	}
	remaining -= blocks * storageBlockBytes
	if !info.IsDir() {
		return remaining, nil
	}
	// Require directory traversal even if the entry changes after Lstat.
	// Opening a replacement FIFO as an ordinary file could block shutdown.
	dir, err := openScannedDirectory(root, path+string(filepath.Separator)+".")
	// A directory removed between Lstat and Open is gone like a vanished file; the slot folder itself is not.
	if errors.Is(err, os.ErrNotExist) && depth > 0 {
		return remaining, nil
	}
	if err != nil {
		return 0, err
	}
	defer dir.Close()
	for {
		entries, err := dir.ReadDir(storageBatchEntries)
		if errors.Is(err, io.EOF) {
			return remaining, nil
		}
		if err != nil {
			return 0, err
		}
		for _, entry := range entries {
			remaining, err = scanStorage(ctx, root, filepath.Join(path, entry.Name()), remaining, depth+1)
			if err != nil {
				return 0, err
			}
		}
	}
}
