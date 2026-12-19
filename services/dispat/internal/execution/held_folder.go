// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"path"
	"slices"
	"strings"
)

const (
	// heldFolderRoot is the folder of a package at the repository root.
	heldFolderRoot = "."
	// heldFolderSeparator separates the segments of a repository path.
	heldFolderSeparator = "/"
)

// HeldFolder is the folder a package holds (CCME §28.6): its own folder,
// relative to its repository's root and "." for the root, less the folders
// of the packages nested in it, which those packages hold. Nested names the
// nearest of them only; a deeper one lies in a nearer one. One path is held
// by the package with the deepest folder holding it, and a check, a capture
// keeping a running command's folder, and the attribution of a path to that
// command all read who holds a path here.
type HeldFolder struct {
	Folder string
	Nested []string
}

// IsHolding reports whether a repository path lies in the held folder.
func (h HeldFolder) IsHolding(repositoryPath string) bool {
	if !isInHeldFolder(repositoryPath, h.Folder) {
		return false
	}
	for _, nested := range h.Nested {
		if isInHeldFolder(repositoryPath, nested) {
			return false
		}
	}
	return true
}

// ResolveHeldFolders is the held folder of each package of one repository,
// given each package's folder: the folders nested in a package's folder are
// left out of it. Packages that share one folder hold it together.
func ResolveHeldFolders(folders map[string]string) map[string]HeldFolder {
	isFolder := make(map[string]bool, len(folders))
	for _, folder := range folders {
		isFolder[folder] = true
	}
	nested := make(map[string][]string, len(isFolder))
	for folder := range isFolder {
		if holder, isHeld := resolveNearestHolder(folder, isFolder); isHeld {
			nested[holder] = append(nested[holder], folder)
		}
	}
	for _, folders := range nested {
		slices.Sort(folders)
	}
	held := make(map[string]HeldFolder, len(folders))
	for name, folder := range folders {
		held[name] = HeldFolder{Folder: folder, Nested: nested[folder]}
	}
	return held
}

// resolveNearestHolder is the deepest of isFolder's folders that folder lies
// in, other than folder itself.
func resolveNearestHolder(folder string, isFolder map[string]bool) (string, bool) {
	if folder == heldFolderRoot {
		return "", false
	}
	for parent := path.Dir(folder); parent != heldFolderRoot && parent != heldFolderSeparator; parent = path.Dir(parent) {
		if isFolder[parent] {
			return parent, true
		}
	}
	return heldFolderRoot, isFolder[heldFolderRoot]
}

// isInHeldFolder reports whether a repository path is folder or lies in it.
func isInHeldFolder(repositoryPath, folder string) bool {
	return folder == heldFolderRoot || repositoryPath == folder ||
		strings.HasPrefix(repositoryPath, folder+heldFolderSeparator)
}
