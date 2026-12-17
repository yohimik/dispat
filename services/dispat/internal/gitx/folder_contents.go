// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	// folderContentsBatch is how many paths one git invocation names, well
	// under every platform's argument limit.
	folderContentsBatch       = 512
	folderContentsLiteralPath = ":(top,literal)"
	folderContentsDirSuffix   = "/"
	folderContentsRecordSep   = "\x00"
	folderContentsFieldSep    = "\t"
	folderContentsStageFields = 3
	folderContentsStageZero   = "0"
	// folderContentsHashPathFlag hashes stdin as the file at the path that
	// follows, with that path's attributes and filters.
	folderContentsHashPathFlag = "--path"
)

// PathContent is what one path of a tree or of the index holds: its mode and
// object id. The zero value is a path that holds nothing.
type PathContent struct {
	Mode   string
	Object string
}

// PathContents reads, for each path, what revision holds there, as a
// repository-relative path. A path revision does not hold is absent from the
// answer.
func (c *LocalGitx) PathContents(ctx context.Context, revision string, paths []string) (map[string]PathContent, error) {
	contents := make(map[string]PathContent, len(paths))
	for start := 0; start < len(paths); start += folderContentsBatch {
		batch := paths[start:min(start+folderContentsBatch, len(paths))]
		args := []string{"ls-tree", "-z", "--full-tree", revision, "--"}
		args = append(args, batch...)
		out, err := c.run(ctx, args...)
		if err != nil {
			return nil, fmt.Errorf("gitx: reading %d paths of %s: %w", len(batch), revision, err)
		}
		for _, record := range strings.Split(out, folderContentsRecordSep) {
			if record == "" {
				continue
			}
			meta, path, isRecord := strings.Cut(record, folderContentsFieldSep)
			fields := strings.Fields(meta)
			if !isRecord || len(fields) != folderContentsStageFields {
				return nil, fmt.Errorf("gitx: malformed ls-tree record %q", record)
			}
			contents[path] = PathContent{Mode: fields[0], Object: fields[2]}
		}
	}
	return contents, nil
}

// RevertDirContents is what RevertDir would write in dir, read without
// writing anything: every tracked path whose working file differs from the
// index, with the index's content, which `git checkout` puts back, and every
// untracked file git does not ignore, with no content, which `git clean`
// removes. Paths are repository-relative. An untracked folder holding a
// repository of its own is left out, as `git clean -d` leaves it.
//
// The index's blob is what a capture stores for the file the checkout
// writes wherever the path's filters give the blob back. Where they do not,
// for a blob committed with CRLF line ends before a `text` attribute or
// ahead of a clean filter, what a capture stores depends on whether git
// trusts the file's cached stat: the blob where it does, the filtered bytes
// where it hashes the file again. No one registered content matches both, so
// a check may report such a path after a restoration. Git reports the path
// modified whenever it hashes it, which usually makes the release refuse the
// folder before anything runs (the release paths' local-changes check), and
// `git add --renormalize` once removes the case.
func (c *LocalGitx) RevertDirContents(ctx context.Context, dir string) (map[string]PathContent, error) {
	specs := c.withoutLinks([]string{c.pathspec(dir)})
	modified, err := c.run(ctx, append([]string{"diff", "--name-only", "-z", "--no-renames", "--"}, specs...)...)
	if err != nil {
		return nil, fmt.Errorf("gitx: listing the changes in %s: %w", dir, err)
	}
	contents := make(map[string]PathContent)
	var tracked []string
	for _, path := range strings.Split(modified, folderContentsRecordSep) {
		if path != "" {
			tracked = append(tracked, folderContentsLiteralPath+path)
		}
	}
	for start := 0; start < len(tracked); start += folderContentsBatch {
		batch := tracked[start:min(start+folderContentsBatch, len(tracked))]
		staged, err := c.run(ctx, append([]string{"ls-files", "-s", "-z", "--"}, batch...)...)
		if err != nil {
			return nil, fmt.Errorf("gitx: reading the index of %s: %w", dir, err)
		}
		for _, record := range strings.Split(staged, folderContentsRecordSep) {
			if record == "" {
				continue
			}
			meta, path, isRecord := strings.Cut(record, folderContentsFieldSep)
			fields := strings.Fields(meta)
			if !isRecord || len(fields) != folderContentsStageFields {
				return nil, fmt.Errorf("gitx: malformed ls-files record %q", record)
			}
			if fields[2] == folderContentsStageZero {
				contents[path] = PathContent{Mode: fields[0], Object: fields[1]}
			}
		}
	}
	untracked, err := c.run(ctx, append([]string{"ls-files", "--others", "--exclude-standard", "-z", "--"}, specs...)...)
	if err != nil {
		return nil, fmt.Errorf("gitx: listing the untracked files in %s: %w", dir, err)
	}
	for _, path := range strings.Split(untracked, folderContentsRecordSep) {
		if path != "" && !strings.HasSuffix(path, folderContentsDirSuffix) {
			contents[path] = PathContent{}
		}
	}
	return contents, nil
}

// HashBlob answers the object id data would have as a blob of this
// repository, without writing it, as it is: no path's attributes or filters
// apply, which is right for the target of a symbolic link.
func (c *LocalGitx) HashBlob(ctx context.Context, data []byte) (string, error) {
	out, err := c.runStream(ctx, gitStream{stdin: bytes.NewReader(data)}, "hash-object", "--stdin")
	if err != nil {
		return "", fmt.Errorf("gitx: hashing a blob: %w", err)
	}
	return strings.TrimSpace(out), nil
}

// HashBlobAt answers the object id of the blob `git add` would store for a
// file at path, a path from the repository root, holding data: the path's
// attributes apply, its end-of-line conversion and its clean filter
// included, as they do to every capture of the working tree. Nothing is
// written.
func (c *LocalGitx) HashBlobAt(ctx context.Context, path string, data []byte) (string, error) {
	out, err := c.runStream(ctx, gitStream{stdin: bytes.NewReader(data)},
		"hash-object", "--stdin", folderContentsHashPathFlag, path)
	if err != nil {
		return "", fmt.Errorf("gitx: hashing a blob for %s: %w", path, err)
	}
	return strings.TrimSpace(out), nil
}

const (
	worktreeContentRegularMode    = "100644"
	worktreeContentExecutableMode = "100755"
	worktreeContentSymlinkMode    = "120000"
	worktreeContentExecutableBits = 0o111
)

// WorktreePathContent reads what one repository-relative path of the working
// tree holds now, as a capture would record it: absent where nothing is
// there, a symbolic link as its target, and a regular file as git hashes it
// under the path's attributes. It reads that one path and walks nothing, so
// files created and removed beside it cannot fail it. A path it cannot read
// as either, a folder or a file that vanished while it was read, answers an
// error.
func (c *LocalGitx) WorktreePathContent(ctx context.Context, path string) (PathContent, error) {
	full := filepath.Join(c.Dir, filepath.FromSlash(path))
	info, err := os.Lstat(full)
	if errors.Is(err, fs.ErrNotExist) {
		return PathContent{}, nil
	}
	if err != nil {
		return PathContent{}, err
	}
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		target, err := os.Readlink(full)
		if err != nil {
			return PathContent{}, err
		}
		object, err := c.HashBlob(ctx, []byte(target))
		return PathContent{Mode: worktreeContentSymlinkMode, Object: object}, err
	case info.Mode().IsRegular():
		out, err := c.run(ctx, "hash-object", "--", path)
		if err != nil {
			return PathContent{}, fmt.Errorf("gitx: hashing %s: %w", path, err)
		}
		mode := worktreeContentRegularMode
		if info.Mode().Perm()&worktreeContentExecutableBits != 0 {
			mode = worktreeContentExecutableMode
		}
		return PathContent{Mode: mode, Object: strings.TrimSpace(out)}, nil
	}
	return PathContent{}, fmt.Errorf("gitx: %s is neither a file nor a link", path)
}
