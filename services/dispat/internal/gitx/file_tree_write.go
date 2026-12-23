// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

// A small set of regular files written as a tree without a git process. A
// task's output set is usually a handful of files, and staging it through a
// temporary index costs four processes (`rev-parse --show-prefix`,
// `hash-object`, `update-index`, `write-tree`) and a listing. The objects are
// the ones git writes for the same files: a blob is the file's bytes, a tree is
// formatTreeContent over its entries, and both are named by the same hash of
// header and content. Anything git judges by rules not repeated here is left
// to git: a name that is not plain, a file larger than the loose object
// writer writes, and every kind of entry but a regular file.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

const (
	// FileTreeWriteKind names the objects of a file set in the log of the
	// writer, as a message kind names a message's.
	FileTreeWriteKind = "files"

	fileTreePathSeparator = "/"

	fileTreeNameErrorFormat      = "%w: the path %q has a name git checks by rules of its own"
	fileTreeSizeErrorFormat      = "%w: the file %q is %d bytes, at most %d are written here"
	fileTreeDuplicateErrorFormat = "%w: the path %q is named twice or is both a file and a folder"
)

// ErrFileTreeLeftToGit is WriteFileTree declining a set before it wrote any of
// it: git writes the set instead.
var ErrFileTreeLeftToGit = errors.New("gitx: the file set is left to git")

// TreeFile is one regular file of a set written by WriteFileTree.
type TreeFile struct {
	// Path is the file's place below the tree's root, slash-separated.
	Path         string
	Content      []byte
	IsExecutable bool
}

// fileTreeFolder is one folder of the set while it is built.
type fileTreeFolder struct {
	files   map[string]TreeFile
	folders map[string]*fileTreeFolder
}

func newFileTreeFolder() *fileTreeFolder {
	return &fileTreeFolder{files: map[string]TreeFile{}, folders: map[string]*fileTreeFolder{}}
}

// fileTreeObjects collects the objects of the set and its file entries in the
// order `ls-tree -r` lists them.
type fileTreeObjects struct {
	format  string
	objects []transportObject
	written map[string]bool
	entries []TreeEntry
	listing []TreeEntry
}

func (o *fileTreeObjects) add(object transportObject) {
	if o.written[object.oid] {
		return
	}
	o.written[object.oid] = true
	o.objects = append(o.objects, object)
}

// WriteFileTree writes the blobs and trees of files into the store and answers
// the root tree and every file as `ls-tree -r -l` lists it, sizes included. A
// set it declines answers ErrFileTreeLeftToGit, with nothing written.
func (c *LocalGitx) WriteFileTree(ctx context.Context, files []TreeFile) (string, []TreeEntry, error) {
	root := newFileTreeFolder()
	for _, file := range files {
		if err := root.place(file); err != nil {
			return transportAbsentObjectText, nil, err
		}
	}
	writer := c.objectWriter(ctx)
	format, err := c.resolveObjectFormat(ctx)
	if err != nil {
		return transportAbsentObjectText, nil, err
	}
	objects := &fileTreeObjects{format: format, written: map[string]bool{}}
	tree, err := objects.describe(root, transportAbsentObjectText)
	if err != nil {
		return transportAbsentObjectText, nil, err
	}
	if err := writer.writeObjects(ctx, transportObjectWrite{kind: FileTreeWriteKind, format: format,
		objects: objects.objects, entries: objects.entries}); err != nil {
		return transportAbsentObjectText, nil, err
	}
	return tree, objects.listing, nil
}

// place puts one file into the folder it names, declining what git would
// judge by its own rules.
func (f *fileTreeFolder) place(file TreeFile) error {
	if len(file.Content) > looseObjectMaximumBytes {
		return fmt.Errorf(fileTreeSizeErrorFormat, ErrFileTreeLeftToGit, file.Path, len(file.Content), looseObjectMaximumBytes)
	}
	names := strings.Split(file.Path, fileTreePathSeparator)
	for _, name := range names {
		if !isPlainEntryName(name) {
			return fmt.Errorf(fileTreeNameErrorFormat, ErrFileTreeLeftToGit, file.Path)
		}
	}
	folder := f
	for _, name := range names[:len(names)-1] {
		if _, isFile := folder.files[name]; isFile {
			return fmt.Errorf(fileTreeDuplicateErrorFormat, ErrFileTreeLeftToGit, file.Path)
		}
		next, found := folder.folders[name]
		if !found {
			next = newFileTreeFolder()
			folder.folders[name] = next
		}
		folder = next
	}
	name := names[len(names)-1]
	if _, isFile := folder.files[name]; isFile {
		return fmt.Errorf(fileTreeDuplicateErrorFormat, ErrFileTreeLeftToGit, file.Path)
	}
	if _, isFolder := folder.folders[name]; isFolder {
		return fmt.Errorf(fileTreeDuplicateErrorFormat, ErrFileTreeLeftToGit, file.Path)
	}
	folder.files[name] = file
	return nil
}

// describe answers the id of one folder's tree after it described every
// object below it, listing the files in git's order as it goes. Every folder
// holds a file somewhere below it: folders come only from file paths.
func (o *fileTreeObjects) describe(folder *fileTreeFolder, prefix string) (string, error) {
	entries := make([]TreeEntry, 0, len(folder.files)+len(folder.folders))
	for name, file := range folder.files {
		mode := transportTreeRegularFileMode
		if file.IsExecutable {
			mode = transportTreeExecutableFileMode
		}
		blob := newTransportObject(o.format, transportBlobKind, file.Content)
		o.add(blob)
		entries = append(entries, TreeEntry{Mode: mode, Type: transportBlobKind, OID: blob.oid,
			Size: int64(len(file.Content)), Name: name})
	}
	for name := range folder.folders {
		entries = append(entries, TreeEntry{Mode: transportTreeDirectoryMode, Type: transportTreeKind, Name: name})
	}
	slices.SortFunc(entries, func(left, right TreeEntry) int {
		return strings.Compare(gitTreeOrderKey(left), gitTreeOrderKey(right))
	})
	kept := entries[:0]
	for _, entry := range entries {
		if entry.Type != transportTreeKind {
			o.listing = append(o.listing, TreeEntry{Mode: entry.Mode, Type: entry.Type, OID: entry.OID,
				Size: entry.Size, Name: prefix + entry.Name})
			kept = append(kept, entry)
			continue
		}
		oid, err := o.describe(folder.folders[entry.Name], prefix+entry.Name+fileTreePathSeparator)
		if err != nil {
			return transportAbsentObjectText, err
		}
		entry.OID = oid
		kept = append(kept, entry)
	}
	content, err := formatTreeContent(kept)
	if err != nil {
		return transportAbsentObjectText, err
	}
	tree := newTransportObject(o.format, transportTreeKind, content)
	o.add(tree)
	o.entries = append(o.entries, kept...)
	return tree.oid, nil
}

// gitTreeOrderKey is the name git sorts a tree entry by: a sub-tree as if its
// name ended in a slash.
func gitTreeOrderKey(entry TreeEntry) string {
	if canonicalizeTreeMode(entry.Mode) == transportTreeDirectoryMode {
		return entry.Name + fileTreePathSeparator
	}
	return entry.Name
}
